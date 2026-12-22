// Package stream serves media files directly or through on-the-fly HLS transcodes.
package stream

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yeixio/matinee/internal/hwaccel"
	"github.com/yeixio/matinee/internal/store"
)

const (
	segmentSeconds = 4
	maxWidth       = 1920
	// quietAfter is how long a stream goes without its player asking for
	// anything before its FFmpeg is paused where it is, so it costs no CPU;
	// idleTimeout how long before it's stopped for good. A player that
	// comes back in between carries on with the same stream instead of
	// finding it gone. Players stop asking for minutes at a time while they
	// play from what they've buffered (an Apple TV went 2.5 minutes), not
	// only when paused, so FFmpeg keeps going well past that.
	quietAfter  = 5 * time.Minute
	idleTimeout = 30 * time.Minute
	// liveIdle is how long a live TV stream is kept with nobody asking:
	// players reload its playlist every few seconds while they play.
	liveIdle = 2 * time.Minute
	// claimKeep is how long a start's claim (see claim) is kept: a start
	// takes a minute at most (startup waits, GPU retries).
	claimKeep     = 2 * time.Minute
	startupWait   = 20 * time.Second
	hwStartupWait = 10 * time.Second
)

// ErrSuperseded means a newer Start for the same viewer and item replaced this
// one before it was ready, as happens while dragging the seek bar.
var ErrSuperseded = errors.New("replaced by a newer transcode")

var hlsFileRe = regexp.MustCompile(`^(index\.m3u8|seg\d{5}\.(ts|m4s)|init\.mp4|master\.m3u8|index_\d\.m3u8|seg_\d_\d{5}\.ts)$`)

// Transcoder runs one FFmpeg process per playback session and serves its HLS output.
type Transcoder struct {
	FFmpeg string
	Dir    string
	Log    *slog.Logger
	// HW picks the hardware accelerator, if any; nil transcodes on the CPU.
	HW Accelerator

	mu       sync.Mutex
	sessions map[string]*session
	// failed remembers items whose transcodes failed on the GPU, so their
	// next ones go straight to a mode that works.
	failed map[int64]failure
	// cpuTops is the widest step CPU conversions of files of each
	// heaviness start with, learned from how fast earlier ones ran (see
	// budget.go); missing means no limit.
	cpuTops map[heaviness]int
	stop    chan struct{}
	// claims holds the newest start asked for each viewer's stream (see
	// claim), so a start that lost a race with a newer seek stops itself.
	claims map[sessionKey]claimed
	seq    uint64
	// refusals is when a refused request (see refused) was last logged for
	// each stream and answer, under mu, so a player retrying doesn't flood
	// the log.
	refusals map[string]time.Time

	// For admin alerts and metrics: transcodes started since the server
	// started, and those that failed to start or broke off partway.
	started, failures atomic.Int64
	// superseded counts starts a newer seek replaced; procs is FFmpeg
	// processes running now, including stopped ones still exiting.
	superseded, procs atomic.Int64
	// How long players wait for a stream to start, and for its pieces.
	StartTimes, SegmentWaits *Histogram

	// Limit caps the room transcodes have below their disk's free space
	// (see space.go). OnNoSpace, if set, hears when a transcode couldn't
	// start or stopped for lack of room, at most hourly, to alert admins.
	Limit     SpaceLimit
	OnNoSpace func(detail string)
	// OnShort, if set, hears (at most daily) when transcodes start saving
	// space because the folder is short of room, with how much is free.
	OnShort func(free string)
	// freeSpace replaces the disk's free space in tests.
	freeSpace func() (int64, bool)
	space     spaceState
}

// sessionKey is what a viewer has one stream of: an item, or a group such as
// an album played gapless or a live channel.
type sessionKey struct {
	user, item int64
	group      string
}

type claimed struct {
	n  uint64
	at time.Time
}

// claim stops the viewer's stream for k, if any, and marks a newer start
// for it. The start registers with the number returned (see register).
func (t *Transcoder) claim(k sessionKey) uint64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.seq++
	t.claims[k] = claimed{t.seq, time.Now()}
	for id, s := range t.sessions {
		if s.key() == k {
			s.superseded = true
			t.superseded.Add(1)
			// Said, so a stream that stops because the same person started
			// the title again (another device, or the player starting over)
			// shows in the log.
			if s.ready {
				t.Log.Info("transcode replaced by a newer start", "session", id, "item", s.itemID,
					"ranFor", time.Since(s.started).Round(time.Second).String(), "lastSegment", s.lastSeg)
			}
			t.killLocked(id)
		}
	}
	return t.seq
}

// register adds a started session, unless a newer start for the same
// stream came in while its FFmpeg was starting (overlapping seeks); then it
// stops it and reports false.
func (t *Transcoder) register(s *session, claim uint64) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.sessions[s.id] = s
	if c, ok := t.claims[s.key()]; ok && c.n != claim {
		s.superseded = true
		t.superseded.Add(1)
		t.killLocked(s.id)
		return false
	}
	return true
}

func (s *session) key() sessionKey {
	if s.group != "" {
		return sessionKey{user: s.userID, group: s.group}
	}
	return sessionKey{user: s.userID, item: s.itemID}
}

// command is FFmpeg with args, set to stop with the server (see procAttr).
func (t *Transcoder) command(args []string, env []string) *exec.Cmd {
	cmd := exec.Command(t.FFmpeg, args...)
	if env != nil {
		// What FFmpeg needs to reach a decoder chip (hwaccel.Accel.Env).
		cmd.Env = append(os.Environ(), env...)
	}
	cmd.SysProcAttr = procAttr()
	return cmd
}

// wait waits for a session's FFmpeg to exit, counts a failure, and closes
// s.done; it's run as a goroutine once FFmpeg has started.
func (t *Transcoder) wait(s *session, after func(err error, killed, ready bool)) {
	err := s.cmd.Wait()
	t.procs.Add(-1)
	t.mu.Lock()
	killed, ready := s.killed, s.ready
	t.mu.Unlock()
	if err != nil && !killed && ready {
		t.failures.Add(1)
	}
	if after != nil {
		after(err, killed, ready)
	}
	close(s.done)
}

// Stats is the transcoder's numbers for metrics: starts a newer seek
// replaced, and FFmpeg processes running now.
func (t *Transcoder) Stats() (superseded, processes int64) {
	return t.superseded.Load(), t.procs.Load()
}

// Counts is how many transcodes have started since the server started, and
// how many of them failed: those that never got going (after any retries
// on the CPU) and those whose FFmpeg broke off partway through.
func (t *Transcoder) Counts() (started, failed int64) {
	return t.started.Load(), t.failures.Load()
}

// Accelerator says which hardware accelerator new transcodes use (see
// hwaccel.Manager); nil means the CPU.
type Accelerator interface {
	Active() *hwaccel.Accel
}

type failure struct {
	kind hwaccel.Kind
	mode hwaccel.Mode
}

type session struct {
	id     string
	userID int64
	itemID int64
	// group is set for gapless streams (see StartGapless): the album.
	group    string
	dir      string
	cmd      *exec.Cmd
	done     chan struct{}
	lastSeen time.Time
	// superseded is set (under Transcoder.mu) when a newer session replaces this one.
	superseded bool
	// killed is set (under Transcoder.mu) when Matinee stops FFmpeg itself.
	killed bool
	// ready is set (under Transcoder.mu) once the player has its first segment.
	ready bool
	// For the admin dashboard (see Sessions).
	started   time.Time
	startSec  float64
	accel     *hwaccel.Accel // nil on the CPU
	mode      hwaccel.Mode
	quality   []string
	copyVideo bool
	// why says why the picture is converted rather than copied (see videoPlan).
	why string
	// toneMapped: an HDR picture is converted to SDR (see ToneMap).
	toneMapped bool
	audioOnly  bool
	burnSub    bool
	// live is a live TV channel (see StartLive): players start near its
	// newest piece, and old pieces are gone.
	live bool
	// heavy and topWidth say what kind of file a CPU conversion is of and
	// the widest step it makes; judged once its speed has been looked at
	// (see budget.go).
	heavy    heaviness
	topWidth int
	judged   bool

	// Room (see space.go), under Transcoder.mu. rate is about how many
	// bytes a second FFmpeg writes (0 for streams not checked); saving says
	// it keeps only the minutes around its player. segFmt names its (first
	// stream's) pieces by number; lastSeg is the piece a player last asked
	// for, and keptFrom the first one still on disk. paused says FFmpeg is
	// stopped where it is, since pausedAt, after pausedFor in earlier
	// pauses; noSpace that FFmpeg found the disk full.
	rate      float64
	saving    bool
	segFmt    string
	lastSeg   int
	keptFrom  int
	paused    bool
	pausedAt  time.Time
	pausedFor time.Duration
	noSpace   bool
	// quiet says FFmpeg is paused because no player has asked for anything
	// in quietAfter (see reapIdle); the next request starts it again.
	quiet bool
}

func NewTranscoder(ffmpeg, dir string, hw Accelerator, log *slog.Logger) *Transcoder {
	// Leftovers from a previous run are never valid.
	os.RemoveAll(dir)
	os.MkdirAll(dir, 0o755)
	t := &Transcoder{FFmpeg: ffmpeg, Dir: dir, Log: log, HW: hw, sessions: map[string]*session{}, failed: map[int64]failure{}, cpuTops: map[heaviness]int{},
		claims: map[sessionKey]claimed{}, stop: make(chan struct{}),
		StartTimes: NewHistogram(0.25, 0.5, 1, 2, 4, 8, 15, 30), SegmentWaits: NewHistogram(0.05, 0.25, 1, 2, 5, 10, 15)}
	go t.reap()
	go t.watchSpace()
	return t
}

// Start begins a transcode of item from startSec and returns the session id
// once the first segment is ready. A user watching an item has at most one
// session for it, so seeking far ahead replaces the old one. burnSub is an
// embedded subtitle stream to draw into the video, or -1 for none. audio is
// which of the file's audio streams to play (FFmpeg's 0:a:N), 0 for the first.
//
// steps picks the picture quality. None keeps the original as far as it
// can (video that's already H.264 is copied, anything else re-encoded at
// up to 1080p). One makes that quality. Several make an adaptive stream
// of the ones that suit the file (see Ladder), with a master playlist;
// Playlist says which playlist the session starts from.
//
// With a hardware accelerator, a transcode that fails to start on the GPU
// starts again with less of it on the GPU, and finally on the CPU alone.
func (t *Transcoder) Start(ctx context.Context, userID int64, it store.Item, startSec float64, burnSub, audio int, steps ...Step) (string, error) {
	return t.StartFor(ctx, userID, it, startSec, Request{BurnSub: burnSub, Audio: audio}, steps...)
}

// Request is what a player asks of a transcode besides where to start and
// the quality.
type Request struct {
	// BurnSub is an embedded subtitle stream to draw into the video, or -1
	// for none, and Audio which audio stream to play (see Start).
	BurnSub, Audio int
	// Plays is what the player takes as it is: video it decodes is copied
	// rather than converted (see videoPlan). Picture is what's known about
	// the file's HDR.
	Plays   Plays
	Picture Picture
	// ToneMap is how an HDR picture that's converted is made SDR: one of
	// ToneMapAlgorithms, or ToneMapOff.
	ToneMap string
	// AudioDelayMs moves the sound against the picture, for lip sync: later
	// when positive, earlier when negative (see AudioDelayFilter).
	AudioDelayMs int
	// ClearVoice makes dialogue easier to hear (see ClearVoiceFilter).
	ClearVoice bool
	// BoostDb makes the sound louder by this many dB, for quiet films and
	// shows (see BoostFilter); 0 for none.
	BoostDb float64
	// BurnFile, when set, is a picture subtitle file next to the video
	// (VobSub .idx, Blu-ray .sup) to draw in, instead of an embedded stream.
	BurnFile string
	// Styled draws ASS/SSA subtitles with their styling into the video,
	// for players that can't draw them: the track's file (the video itself
	// for an embedded one) and its subtitle stream there.
	Styled *StyledSub
}

// StyledSub is an ASS/SSA track to draw with libass.
type StyledSub struct {
	Path   string
	Stream int
}

// MaxAudioDelayMs is how far the sound can be moved either way.
const MaxAudioDelayMs = 2000

// AudioDelayFilter is the audio filter that moves the sound by ms against
// the picture, or "" for none. Later pads the start with silence; earlier
// drops that much of the start, so the rest arrives sooner.
func AudioDelayFilter(ms int) string {
	ms = max(-MaxAudioDelayMs, min(MaxAudioDelayMs, ms))
	switch {
	case ms > 0:
		return "adelay=delays=" + strconv.Itoa(ms) + ":all=1"
	case ms < 0:
		return "atrim=start=" + strconv.FormatFloat(float64(-ms)/1000, 'f', 3, 64) + ",asetpts=PTS-STARTPTS"
	}
	return ""
}

// ClearVoiceFilter mixes the sound down to stereo with the centre channel,
// where films put the dialogue, brought forward and the low-frequency
// channel left out, then evens out loud and quiet moments so explosions
// don't drown out what's said. Any layout is made 5.1 first, so mono and
// stereo work too (mono lands in the centre).
const ClearVoiceFilter = "aformat=channel_layouts=5.1,pan=stereo|FL=0.6*FL+FC+0.4*BL|FR=0.6*FR+FC+0.4*BR," +
	"acompressor=threshold=0.063:ratio=4:attack=5:release=150:makeup=4,alimiter=limit=0.95:level=disabled"

// MaxBoostDb is the most Volume boost adds.
const MaxBoostDb = 12.0

// BoostFilter makes the sound db louder, "" for none. A limiter ends it so
// peaks pushed past full scale are held below it instead of clipping: at
// -2.5 dBFS, which leaves room for the AAC encoder's overshoot so what plays
// stays under -1 dBTP. Its lookahead is a few milliseconds, so playback
// starts as fast as without it.
func BoostFilter(db float64) string {
	db = min(db, MaxBoostDb)
	if db < 0.1 {
		return ""
	}
	return "volume=" + strconv.FormatFloat(db, 'f', 1, 64) + "dB,alimiter=limit=0.75:attack=5:release=50:level=disabled"
}

// audioFilters is the -af chain for a delay, Clear voice and a boost, ""
// for none. The boost comes last, so its limiter has the final say.
func audioFilters(delayMs int, clearVoice bool, boostDb float64) string {
	var f []string
	if d := AudioDelayFilter(delayMs); d != "" {
		f = append(f, d)
	}
	if clearVoice {
		f = append(f, ClearVoiceFilter)
	}
	if b := BoostFilter(boostDb); b != "" {
		f = append(f, b)
	}
	return strings.Join(f, ",")
}

// StartFor is Start for a player that says what it plays: a picture it
// decodes (HEVC or AV1 at 4K in HDR, say) is repackaged as it is, and
// only what it can't take, usually the sound, is converted.
func (t *Transcoder) StartFor(ctx context.Context, userID int64, it store.Item, startSec float64, req Request, steps ...Step) (string, error) {
	burnSub, audio := req.BurnSub, req.Audio
	begin := time.Now()
	claim := t.claim(sessionKey{user: userID, item: it.ID})

	var accel *hwaccel.Accel
	if t.HW != nil {
		accel = t.HW.Active()
	}
	video := hwaccel.Video{Codec: it.VideoCodec, BurnSub: burnSub, MaxWidth: maxWidth, KeyframeSeconds: segmentSeconds}
	if req.BurnFile != "" && it.VideoCodec != "" {
		video.BurnSub, video.BurnInput, burnSub = 0, 1, 0
	}
	drawn := burnSub
	if req.Styled != nil && it.VideoCodec != "" {
		video.BurnSub, drawn = -1, max(burnSub, 0)
		video.Styled = StyledFilter(req.Styled.Path, req.Styled.Stream, startSec)
	}
	copyVideo, why := videoPlan(it, req.Picture, drawn, steps, req.Plays)
	if !copyVideo && it.VideoCodec != "" && req.Picture.HDR != "" {
		video.ToneMap, video.ToneMapInput = ToneMap(req.Picture, req.ToneMap, t.ToneTools())
	}
	var copyOutput []string
	if copyVideo {
		copyOutput = copyArgs(it.VideoCodec, req.Picture, req.Plays, req.Picture.HDR == "dolby-vision" && t.canStripDV())
	}
	modes := t.plan(accel, it.ID, video, copyVideo)
	for i, mode := range modes {
		id, err := t.start(ctx, claim, userID, it, startSec, accel, mode, video, audio, audioFilters(req.AudioDelayMs, req.ClearVoice, req.BoostDb), req.BurnFile, copyVideo, why, steps, copyOutput)
		if err == nil || i == len(modes)-1 || errors.Is(err, ErrSuperseded) || errors.Is(err, ErrNoSpace) || ctx.Err() != nil {
			switch {
			case err == nil:
				t.started.Add(1)
				t.StartTimes.Observe(time.Since(begin).Seconds())
				t.roomAgain(sessionKey{user: userID, item: it.ID})
			case errors.Is(err, ErrNoSpace):
				// Not the file's fault, nor FFmpeg's: its own alert says so.
				t.ranOut(sessionKey{user: userID, item: it.ID}, strings.TrimPrefix(err.Error(), ErrNoSpace.Error()+": "))
			case !errors.Is(err, ErrSuperseded) && ctx.Err() == nil:
				t.started.Add(1)
				t.failures.Add(1)
			}
			return id, err
		}
		t.Log.Warn("transcode failed on the GPU; trying again with less on it",
			"item", it.ID, "accel", accel.Kind, "mode", mode, "next", modes[i+1], "err", err)
		t.hwFailed(it.ID, accel.Kind, mode)
	}
	panic("unreachable")
}

// plan lists the modes to try, leaving out the ones that already failed for
// this item on this accelerator (so seeking doesn't retry them each time).
func (t *Transcoder) plan(accel *hwaccel.Accel, itemID int64, video hwaccel.Video, copyVideo bool) []hwaccel.Mode {
	if accel == nil || video.Codec == "" || copyVideo {
		// No GPU, or audio or video that's copied: nothing to put on one.
		return []hwaccel.Mode{hwaccel.CPU}
	}
	modes := hwaccel.Plan(accel, video)
	t.mu.Lock()
	f, ok := t.failed[itemID]
	t.mu.Unlock()
	if ok && f.kind == accel.Kind {
		modes = slices.DeleteFunc(modes, func(m hwaccel.Mode) bool { return m >= f.mode })
	}
	return modes
}

// hwFailed remembers that item failed in mode on the accelerator kind.
func (t *Transcoder) hwFailed(itemID int64, kind hwaccel.Kind, mode hwaccel.Mode) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if f, ok := t.failed[itemID]; !ok || f.kind != kind || mode < f.mode {
		t.failed[itemID] = failure{kind, mode}
	}
}

func (t *Transcoder) start(ctx context.Context, claim uint64, userID int64, it store.Item, startSec float64, accel *hwaccel.Accel, mode hwaccel.Mode, video hwaccel.Video, audio int, audioFilter string, burnFile string, copyVideo bool, why string, steps []Step, copyOutput []string) (string, error) {
	// A player that already gave up (a seek it moved on from) needs no FFmpeg.
	if err := ctx.Err(); err != nil {
		return "", err
	}
	id := newSessionID()
	dir := filepath.Join(t.Dir, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}

	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin"}
	if audio < 0 {
		audio = 0
	}
	audioMap := "0:a:" + strconv.Itoa(audio)
	// The audio's bitrate follows the picture's: lighter steps get lighter sound.
	audioRate := func(i int) string {
		if i < len(steps) {
			return strconv.Itoa(steps[i].AudioBPS)
		}
		return "192k"
	}
	adaptive := len(steps) > 1 && it.VideoCodec != ""
	if adaptive {
		if mode.SoftwareEncode() && !copyVideo {
			// With a chip decoding, the CPU has the time 4K HDR at 1080p
			// takes; the speed check below still steps it down if not.
			if video.ToneMap != "" && mode == hwaccel.CPU {
				steps = cpuToneMapSteps(it, steps, runtime.NumCPU())
			}
			steps = t.withinCPUTop(heavinessOf(it, video.ToneMap != "", mode), steps)
		}
		steps = Ladder(it, steps, mode.SoftwareEncode())
		video.Renditions = renditions(steps)
	} else if len(steps) == 1 {
		video.MaxWidth = steps[0].Width
		video.Renditions = renditions(steps)
	}
	// Room for it: as it is, saving space, or none (see space.go).
	rate := streamRate(it, copyVideo, steps)
	saving, err := t.fit(it, startSec, rate)
	if err != nil {
		os.RemoveAll(dir)
		return "", err
	}
	var output []string
	switch {
	case it.VideoCodec == "":
		output = []string{"-vn", "-map", audioMap, "-c:a", "aac", "-b:a", "256k"}
	case copyVideo:
		// Video the player decodes: repackage instead of re-encoding. Far
		// cheaper, and 4K and HDR stay as they are.
		output = copyOutput
	default:
		var input []string
		input, output = hwaccel.Args(accel, mode, video)
		args = append(args, input...)
	}
	// An adaptive stream has an audio stream per step (see -var_stream_map),
	// so it only maps audio the file is known to have.
	withAudio := !adaptive || it.AudioCodec != ""
	switch {
	case adaptive && withAudio:
		for i := range steps {
			output = append(output, "-map", audioMap, "-b:a:"+strconv.Itoa(i), audioRate(i))
		}
		output = append(output, "-sn", "-c:a", "aac", "-ac", "2")
	case it.VideoCodec != "":
		output = append(output, "-map", audioMap+"?", "-sn", "-c:a", "aac", "-ac", "2", "-b:a", audioRate(0))
	}
	// A copied picture can only start on a keyframe, up to a few seconds
	// before startSec. Cut at startSec, the sound would start that much after
	// the picture, and in fMP4 pieces its first frame is stretched over the
	// gap (there's no other way to say it starts later). Apple's players play
	// the rest of the sound right after that one frame, so all of it came as
	// much as the gap ahead of the picture. So the sound starts from the same
	// keyframe (-noaccurate_seek), with a moment of silence in front so it
	// never starts after the picture. That also covers the picture's
	// reordered frames, which put it a few frames after the sound even from
	// the start, and sound formats that can't start on any packet.
	resumeCopy := copyVideo && startSec > 0
	if copyVideo && fragmented(it.VideoCodec, copyVideo) {
		if audioFilter != "" {
			audioFilter += ","
		}
		audioFilter += "adelay=250:all=1,asetpts=PTS-0.25/TB"
	}
	if audioFilter != "" && withAudio && it.VideoCodec != "" {
		output = append(output, "-af", audioFilter)
	}
	if startSec > 0 {
		if resumeCopy {
			args = append(args, "-noaccurate_seek")
		}
		args = append(args, "-ss", strconv.FormatFloat(startSec, 'f', 3, 64))
	}
	args = append(args, Input(it)...)
	if burnFile != "" && video.BurnInput == 1 {
		// The subtitle file is read from its start and moved to the video's
		// moment, so a line already showing then still shows.
		if off := subtitleFileStart(burnFile) - startSec; off != 0 {
			args = append(args, "-itsoffset", strconv.FormatFloat(off, 'f', 3, 64))
		}
		args = append(args, "-i", t.paddedSubtitles(burnFile))
	}
	args = append(args, output...)
	args = append(args, "-f", "hls", "-hls_time", strconv.Itoa(segmentSeconds), "-hls_list_size", "0", "-hls_playlist_type", "event")
	// HEVC and AV1 go in fMP4 pieces, which is how HLS carries them.
	ext := ".ts"
	if fragmented(it.VideoCodec, copyVideo) {
		ext = ".m4s"
		// No edit lists: FFmpeg otherwise lines the sound up with the picture
		// only in the init piece's edit lists (the sound's encoder delay, the
		// picture's reordered frames, and after a seek the time between the
		// keyframe the copied picture starts on and the sound). Apple's
		// players don't follow those in HLS the way FFmpeg means them, and
		// the sound came a little ahead of the picture on iPhones and Apple
		// TVs. Without them, the pieces' own times say when each sample plays.
		args = append(args, "-hls_segment_type", "fmp4", "-hls_fmp4_init_filename", "init.mp4", "-hls_segment_options", "use_editlist=0")
	}
	firstSegments := []string{filepath.Join(dir, "seg00000"+ext)}
	if adaptive {
		// One playlist and set of segments per step. The master playlist
		// naming them is written here rather than by FFmpeg, which can
		// only guess each one's bitrate once it has encoded some.
		var streams []string
		firstSegments = nil
		for i := range steps {
			s := "v:" + strconv.Itoa(i)
			if withAudio {
				s += ",a:" + strconv.Itoa(i)
			}
			streams = append(streams, s)
			firstSegments = append(firstSegments, filepath.Join(dir, fmt.Sprintf("seg_%d_00000.ts", i)))
		}
		if err := os.WriteFile(filepath.Join(dir, "master.m3u8"), masterPlaylist(it, steps, withAudio), 0o644); err != nil {
			os.RemoveAll(dir)
			return "", err
		}
		args = append(args, "-var_stream_map", strings.Join(streams, " "),
			"-hls_segment_filename", filepath.Join(dir, "seg_%v_%05d.ts"), filepath.Join(dir, "index_%v.m3u8"))
	} else {
		args = append(args, "-hls_segment_filename", filepath.Join(dir, "seg%05d"+ext), filepath.Join(dir, "index.m3u8"))
	}

	t.Log.Debug("ffmpeg command", "session", id, "args", args)
	var env []string
	if accel != nil && mode != hwaccel.CPU {
		env = accel.Env
	}
	cmd := t.command(args, env)
	// Set once the session is: FFmpeg can't fill the disk before it starts.
	var started atomic.Pointer[session]
	cmd.Stderr = &logWriter{log: t.Log, session: id, full: func() {
		if s := started.Load(); s != nil {
			t.diskFull(s)
		}
	}}
	if err := cmd.Start(); err != nil {
		os.RemoveAll(dir)
		return "", fmt.Errorf("start ffmpeg: %w", err)
	}
	t.procs.Add(1)
	var quality []string
	for _, s := range steps {
		quality = append(quality, s.ID)
	}
	segFmt := filepath.Join(dir, "seg%05d"+ext)
	if adaptive {
		segFmt = filepath.Join(dir, "seg_0_%05d.ts")
	}
	s := &session{id: id, userID: userID, itemID: it.ID, dir: dir, cmd: cmd, done: make(chan struct{}), lastSeen: time.Now(),
		started: time.Now(), startSec: startSec, mode: mode, quality: quality, copyVideo: copyVideo, why: why, toneMapped: video.ToneMap != "", audioOnly: it.VideoCodec == "", burnSub: video.BurnSub >= 0 || video.Styled != "",
		rate: rate, saving: saving, segFmt: segFmt, heavy: heavinessOf(it, video.ToneMap != "", mode)}
	if adaptive && mode.SoftwareEncode() && !copyVideo && len(steps) > 0 {
		s.topWidth = steps[0].Width
	}
	if saving {
		t.mu.Lock()
		t.shortLocked()
		t.mu.Unlock()
		t.Log.Info("transcode saves space: the whole video won't fit in the transcode folder, so it keeps only the minutes around where it plays",
			"session", id, "item", it.ID)
	}
	started.Store(s)
	var kind hwaccel.Kind
	if mode != hwaccel.CPU {
		kind = accel.Kind
		s.accel = accel
	}
	go t.wait(s, func(err error, killed, ready bool) {
		// A GPU that fails partway through (rather than at the start) leaves
		// the player stuck; when it starts again, this item skips that mode.
		if err != nil && !killed && kind != "" {
			// One that never made a segment is retried, and logged, by the caller.
			if ready {
				t.Log.Warn("transcode failed on the GPU partway through", "session", id, "item", it.ID, "accel", kind, "mode", mode, "err", err)
			}
			t.hwFailed(it.ID, kind, mode)
		}
	})
	if !t.register(s, claim) {
		return "", ErrSuperseded
	}
	t.Log.Info("transcode started", "session", id, "item", it.ID, "start", startSec,
		"videoCopy", copyVideo, "convertWhy", why, "burnSub", video.BurnSub, "audio", audio, "accel", kind, "mode", mode, "quality", quality)

	// Wait for the first segment so the player can start right away. A GPU
	// that hasn't made one in a while is stuck, and the CPU gets a turn.
	wait := startupWait
	if kind != "" {
		wait = hwStartupWait
	}
	for _, seg := range firstSegments {
		if err := waitFor(ctx, s, seg, wait); err != nil {
			t.mu.Lock()
			superseded := s.superseded
			t.killLocked(id)
			t.mu.Unlock()
			if superseded {
				return "", ErrSuperseded
			}
			return "", err
		}
	}
	// A CPU that's only just fast enough for files like this one gets a
	// head start: the player waits a few seconds more at the start rather
	// than stopping to buffer every so often (see budget.go).
	if mode.SoftwareEncode() && !copyVideo && it.VideoCodec != "" && t.needsHeadStart(s.heavy) {
		first := firstSegments[0]
		head := filepath.Join(filepath.Dir(first), strings.Replace(filepath.Base(first), "00000", fmt.Sprintf("%05d", headStartPieces-1), 1))
		if err := waitFor(ctx, s, head, headStartWait); err != nil {
			// Out of time, or a short video that ended: play what there is,
			// unless the player moved on.
			t.mu.Lock()
			superseded := s.superseded
			gone := superseded || ctx.Err() != nil
			if gone {
				t.killLocked(id)
			}
			t.mu.Unlock()
			if superseded {
				return "", ErrSuperseded
			}
			if gone {
				return "", ctx.Err()
			}
		}
	}
	t.mu.Lock()
	s.ready = true
	t.mu.Unlock()
	return id, nil
}

// ServeFile serves a playlist or segment, waiting briefly for segments FFmpeg
// hasn't written yet.
func (t *Transcoder) ServeFile(w http.ResponseWriter, r *http.Request, userID int64, sessionID, name string) {
	if !hlsFileRe.MatchString(name) {
		http.NotFound(w, r)
		return
	}
	t.mu.Lock()
	s, ok := t.sessions[sessionID]
	if ok && s.userID == userID {
		if s.quiet {
			t.Log.Info("player came back, transcode going on", "session", sessionID, "item", s.itemID,
				"quietFor", time.Since(s.lastSeen).Round(time.Second).String(), "lastSegment", s.lastSeg)
			s.quiet = false
			if !isDone(s) {
				t.resumeLocked(s)
			}
		}
		s.lastSeen = time.Now()
	}
	t.mu.Unlock()
	if !ok || s.userID != userID {
		t.refused(sessionID, name, http.StatusNotFound, "no such stream (stopped, replaced or from before a restart)")
		http.NotFound(w, r)
		return
	}
	allowAnyOrigin(w)
	path := filepath.Join(s.dir, name)
	if !strings.HasSuffix(name, ".m3u8") {
		if n, ok := segmentNumber(name); ok {
			t.mu.Lock()
			s.lastSeg = n
			gone := n < s.keptFrom
			t.mu.Unlock()
			if gone {
				// Cleared to save space (see space.go): the player starts
				// a new transcode from here.
				t.refused(sessionID, name, http.StatusGone, "piece cleared to save space")
				http.Error(w, "this part of the video was cleared to make room", http.StatusGone)
				return
			}
			// A player that caught up with a paused FFmpeg gets it going.
			t.throttle(s)
		}
		began := time.Now()
		err := waitFor(r.Context(), s, path, 15*time.Second)
		if r.Context().Err() == nil {
			t.SegmentWaits.Observe(time.Since(began).Seconds())
		}
		if err != nil {
			t.mu.Lock()
			full := s.noSpace
			t.mu.Unlock()
			if full {
				t.refused(sessionID, name, http.StatusInsufficientStorage, "out of room")
				http.Error(w, "the server is out of room to convert this video", http.StatusInsufficientStorage)
				return
			}
			if r.Context().Err() == nil {
				t.refused(sessionID, name, http.StatusServiceUnavailable, "piece not ready in time")
			}
			http.Error(w, "segment not ready", http.StatusServiceUnavailable)
			return
		}
		switch filepath.Ext(name) {
		case ".m4s":
			w.Header().Set("Content-Type", "video/iso.segment")
		case ".mp4":
			w.Header().Set("Content-Type", "video/mp4")
		default:
			w.Header().Set("Content-Type", "video/mp2t")
		}
		w.Header().Set("Cache-Control", "private, max-age=3600")
	} else {
		b, err := os.ReadFile(path)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		if !s.live {
			b = startAtBeginning(b)
		}
		// A player given the playlist with ?token= (an app's native player, or
		// a cast device) fetches segments without its headers or cookies, so
		// the segment links carry the token too.
		if token := r.URL.Query().Get("token"); token != "" {
			b = signPlaylist(b, token)
		}
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		w.Header().Set("Cache-Control", "no-cache")
		w.Write(b)
		return
	}
	http.ServeFile(w, r, path)
}

// startAtBeginning tells players to start a playlist that is still growing
// from its first segment, rather than from its newest as for live TV.
func startAtBeginning(playlist []byte) []byte {
	const head = "#EXTM3U\n"
	if !bytes.HasPrefix(playlist, []byte(head)) || bytes.Contains(playlist, []byte("#EXT-X-START:")) {
		return playlist
	}
	return append([]byte(head+"#EXT-X-START:TIME-OFFSET=0,PRECISE=YES\n"), playlist[len(head):]...)
}

// signPlaylist adds ?token= to each segment in an HLS playlist, and to the
// fMP4 init piece its #EXT-X-MAP names.
func signPlaylist(playlist []byte, token string) []byte {
	lines := strings.Split(string(playlist), "\n")
	q := "?token=" + url.QueryEscape(token)
	for i, l := range lines {
		switch {
		case l != "" && !strings.HasPrefix(l, "#"):
			lines[i] = l + q
		case strings.HasPrefix(l, "#EXT-X-MAP:"):
			lines[i] = mapURIRe.ReplaceAllString(l, `URI="${1}`+strings.ReplaceAll(q, "$", "$$")+`"`)
		}
	}
	return []byte(strings.Join(lines, "\n"))
}

// waitFor returns once file exists and FFmpeg has moved past it (or exited).
func waitFor(ctx context.Context, s *session, file string, limit time.Duration) error {
	deadline := time.Now().Add(limit)
	next := nextSegment(file)
	for {
		if _, err := os.Stat(file); err == nil {
			// A segment is complete once the next one exists or FFmpeg is finished.
			if next == "" || fileExists(next) || isDone(s) {
				return nil
			}
		} else if isDone(s) {
			return errors.New("transcode ended before the segment was written")
		}
		if time.Now().After(deadline) {
			return errors.New("timed out waiting for transcode")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

var (
	segmentRe = regexp.MustCompile(`^(seg(?:_\d_)?)(\d{5})(\.ts|\.m4s)$`)
	mapURIRe  = regexp.MustCompile(`URI="([^"?]*)[^"]*"`)
)

func nextSegment(file string) string {
	m := segmentRe.FindStringSubmatch(filepath.Base(file))
	if m == nil {
		return ""
	}
	n, _ := strconv.Atoi(m[2])
	return filepath.Join(filepath.Dir(file), fmt.Sprintf("%s%05d%s", m[1], n+1, m[3]))
}

// segmentNumber is a piece's number from its name.
func segmentNumber(name string) (int, bool) {
	m := segmentRe.FindStringSubmatch(name)
	if m == nil {
		return 0, false
	}
	n, err := strconv.Atoi(m[2])
	return n, err == nil
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

func isDone(s *session) bool {
	select {
	case <-s.done:
		return true
	default:
		return false
	}
}

// Kill stops a session and deletes its files.
func (t *Transcoder) Kill(id string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.killLocked(id)
}

func (t *Transcoder) killLocked(id string) {
	s, ok := t.sessions[id]
	if !ok {
		return
	}
	delete(t.sessions, id)
	s.killed = true
	if s.cmd.Process != nil {
		s.cmd.Process.Kill()
	}
	go func() {
		<-s.done
		os.RemoveAll(s.dir)
	}()
}

// refusalLogEvery is how often a refused piece is logged for one stream
// and answer.
const refusalLogEvery = time.Minute

// refused logs that a player was turned away from a stream's playlist or
// piece, at most once a minute for each stream and answer. A player that
// stops partway through a video was often turned away just before.
func (t *Transcoder) refused(sessionID, name string, status int, why string) {
	key := sessionID + " " + strconv.Itoa(status)
	t.mu.Lock()
	last, seen := t.refusals[key]
	if seen && time.Since(last) < refusalLogEvery {
		t.mu.Unlock()
		return
	}
	if t.refusals == nil {
		t.refusals = map[string]time.Time{}
	}
	t.refusals[key] = time.Now()
	t.mu.Unlock()
	t.Log.Warn("stream request refused", "session", sessionID, "file", name, "status", status, "why", why)
}

func (t *Transcoder) reap() {
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-t.stop:
			return
		case <-tick.C:
			t.reapIdle(time.Now())
		}
	}
}

// reapIdle pauses the FFmpeg of streams no player has asked anything of in
// quietAfter, and stops those quiet for idleTimeout. Live TV, whose pieces
// move on, stops after liveIdle; streams the system can't pause stop after
// quietAfter.
func (t *Transcoder) reapIdle(now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for id, s := range t.sessions {
		idle := now.Sub(s.lastSeen)
		if idle <= quietAfter && !(s.live && idle > liveIdle) {
			continue
		}
		if idle <= idleTimeout && (s.quiet || t.quietLocked(s)) {
			continue
		}
		t.Log.Info("transcode idle, stopping", "session", id, "item", s.itemID,
			"ranFor", now.Sub(s.started).Round(time.Second).String(), "lastSegment", s.lastSeg,
			"lastAsked", s.lastSeen.UTC().Format(time.RFC3339))
		t.killLocked(id)
	}
	for k, c := range t.claims {
		if now.Sub(c.at) > claimKeep {
			delete(t.claims, k)
		}
	}
	for k, at := range t.refusals {
		if now.Sub(at) > refusalLogEvery {
			delete(t.refusals, k)
		}
	}
}

// quietLocked pauses s's FFmpeg because its player has gone quiet, and
// reports whether it's kept for the player to come back to. t.mu is held.
func (t *Transcoder) quietLocked(s *session) bool {
	if s.live || s.killed {
		return false
	}
	switch {
	case isDone(s):
		// Finished converting: only its files are left to keep.
	case s.paused:
		// Already paused, far enough ahead (see throttle).
	case s.cmd == nil || s.cmd.Process == nil || !pauseProcess(s.cmd.Process):
		return false
	default:
		s.paused, s.pausedAt = true, time.Now()
	}
	s.quiet = true
	t.Log.Info("no player asking, transcode paused", "session", s.id, "item", s.itemID, "lastSegment", s.lastSeg,
		"lastAsked", s.lastSeen.UTC().Format(time.RFC3339), "keptFor", idleTimeout.String())
	return true
}

// Close stops every session and waits a few seconds for their FFmpegs
// to exit and their files to go.
func (t *Transcoder) Close() {
	close(t.stop)
	t.mu.Lock()
	var stopped []*session
	for id, s := range t.sessions {
		stopped = append(stopped, s)
		t.killLocked(id)
	}
	t.mu.Unlock()
	deadline := time.After(5 * time.Second)
	for _, s := range stopped {
		select {
		case <-s.done:
		case <-deadline:
			return
		}
	}
	// killLocked removes each one's files once it has exited.
	for _, s := range stopped {
		for range 50 {
			if _, err := os.Stat(s.dir); err != nil {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
}

func newSessionID() string {
	b := make([]byte, 12)
	rand.Read(b)
	return hex.EncodeToString(b)
}

type logWriter struct {
	log     *slog.Logger
	session string
	// full, if set, is called once when FFmpeg says the disk is full.
	full     func()
	fullOnce sync.Once
	// quirks counts harmless decoder complaints already noted.
	quirks atomic.Int64
}

// harmless are FFmpeg complaints about how a file was encoded that it
// works around without a visible problem. They come many times a file, so
// each conversion notes them once, in plain words, instead of as warnings.
var harmless = []string{
	"PPS changed between slices",
	"Could not find ref with POC",
	"Error constructing the frame RPS",
	"Skipping invalid undecodable NALU",
	"Two slices reporting being the first in the same frame",
	"deprecated pixel format used",
	"Last message repeated",
}

func isHarmless(msg string) bool {
	for _, h := range harmless {
		if strings.Contains(msg, h) {
			return true
		}
	}
	return false
}

func (l *logWriter) Write(p []byte) (int, error) {
	msg := string(p)
	if l.full != nil && strings.Contains(msg, "No space left on device") {
		l.fullOnce.Do(l.full)
	}
	// Some errors list every pixel format FFmpeg knows, kilobytes of them.
	if len(msg) > maxLogLine {
		msg = strings.ToValidUTF8(msg[:maxLogLine], "") + "…"
	}
	if isHarmless(msg) {
		if l.quirks.Add(1) == 1 {
			l.log.Info("ffmpeg works around small encoding glitches in this file; playback isn't affected", "session", l.session, "first", strings.TrimSpace(msg))
		}
		return len(p), nil
	}
	l.log.Warn("ffmpeg", "session", l.session, "msg", msg)
	return len(p), nil
}

const maxLogLine = 500
