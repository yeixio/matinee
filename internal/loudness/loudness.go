// Package loudness measures how loud each video's sound is, in the
// background, so Volume boost's Auto can bring quiet films and shows up
// toward a common level and leave loud ones alone.
//
// Reading a whole film over a network share only to listen to it would
// cost far more than the measurement is worth, so a long video is measured
// in a few stretches spread through it (skipping the very start and the end
// credits) and those are put together as EBU R128 would: by their energy,
// not by averaging the numbers.
package loudness

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yeixio/matinee/internal/probe"
	"github.com/yeixio/matinee/internal/store"
)

// Version goes up when the meter changes enough that videos it measured
// should be measured again.
const Version = 1

const (
	// Target is the level Auto brings quiet videos up to, in LUFS: about
	// what TV and phone listening is mastered for.
	Target = -16.0
	// MaxAutoGain is the most Auto adds, in dB, so a nearly silent file
	// doesn't turn into hiss.
	MaxAutoGain = 12.0
	// FallbackGain is what Auto adds to a video not measured yet.
	FallbackGain = 6.0
	// MaxGain is the most any boost adds, in dB.
	MaxGain = 12.0
)

var (
	// A long video is measured in this many stretches of this length.
	windows   = 8
	windowLen = 45 * time.Second
	// Between these shares of its length: past the opening logos, before
	// the end credits.
	from, to    = 0.05, 0.9
	runTimeout  = 2 * time.Minute
	retryFailed = time.Hour
	batch       = 200
	// Quieter than this is silence (R128's absolute gate).
	silence = -70.0
)

// AutoGain is how much Auto adds to a video measured at lufs, in dB: up to
// Target, never more than MaxAutoGain, and nothing for a video that is
// already loud enough.
func AutoGain(lufs float64) float64 {
	g := Target - lufs
	if g < 0.5 {
		return 0
	}
	return math.Round(min(g, MaxAutoGain)*10) / 10
}

// Meter measures videos and stores what it finds (see store.SetLoudness).
type Meter struct {
	Store  *store.Store
	FFmpeg string
	Log    *slog.Logger
	// LowPriority is called with each FFmpeg's process id.
	LowPriority func(pid int)

	mu         sync.Mutex
	retryAfter map[int64]time.Time
}

// Pass measures every video not measured as its file is now. Before each
// one it calls next with the video, which returns false to stop the pass
// (paused, or shutting down). It returns how many videos it measured.
func (m *Meter) Pass(ctx context.Context, next func(store.LoudnessFile) bool) (int, error) {
	n := 0
	var after int64
	for {
		files, err := m.Store.LoudnessFiles(ctx, after, batch)
		if err != nil || len(files) == 0 {
			return n, err
		}
		for _, f := range files {
			after = f.ID
			key := store.MediaKey(Version, f.Size, f.Mtime)
			if f.Key == key || m.retryLater(f.ID) {
				continue
			}
			// The media analysis says which track to listen to; until it has
			// looked at the file, the file waits.
			audio, ok := defaultAudio(f.MediaInfo)
			if f.MediaInfo == "" {
				continue
			}
			if !next(f) || ctx.Err() != nil {
				return n, ctx.Err()
			}
			var lufs float64
			err := errNoSound
			if ok {
				lufs, err = m.Measure(ctx, f.Path, audio, time.Duration(f.DurationMs)*time.Millisecond)
			}
			switch {
			case ctx.Err() != nil:
				return n, ctx.Err()
			case errors.Is(err, errNoSound):
				if err := m.Store.SetLoudness(ctx, f.ID, nil, key); err != nil {
					return n, err
				}
			case err != nil:
				m.Log.Debug("loudness: couldn't measure", "item", f.ID, "err", err)
				m.later(f.ID)
				continue
			default:
				if err := m.Store.SetLoudness(ctx, f.ID, &lufs, key); err != nil {
					return n, err
				}
			}
			n++
		}
	}
}

// defaultAudio is the sound track a video plays unless someone picks
// another: the one marked default, else the first. ok is false when the
// video has no sound.
func defaultAudio(mediaInfo string) (index int, ok bool) {
	var mi probe.MediaInfo
	if mediaInfo == "" || json.Unmarshal([]byte(mediaInfo), &mi) != nil {
		return 0, false
	}
	for _, a := range mi.Audio {
		if a.Default {
			return a.Index, true
		}
	}
	if len(mi.Audio) == 0 {
		return 0, false
	}
	return mi.Audio[0].Index, true
}

var errNoSound = errors.New("no sound to measure")

// Measure is how loud a video's audio stream (its index among the audio
// streams) is, integrated over the whole, in LUFS. A video longer than its
// stretches together is measured in stretches (see the package comment).
func (m *Meter) Measure(ctx context.Context, path string, audio int, length time.Duration) (float64, error) {
	type part struct{ start, length time.Duration }
	var parts []part
	if length <= time.Duration(float64(windows)*float64(windowLen)*1.5) {
		parts = []part{{0, 0}}
	} else {
		span := time.Duration(float64(length) * (to - from))
		for i := range windows {
			at := time.Duration(float64(length)*from) + span*time.Duration(i)/time.Duration(windows)
			parts = append(parts, part{at, windowLen})
		}
	}
	var energy, weight float64
	for _, p := range parts {
		l, err := m.run(ctx, path, audio, p.start, p.length)
		if err != nil {
			return 0, err
		}
		if l <= silence {
			continue
		}
		w := 1.0
		if p.length > 0 {
			w = p.length.Seconds()
		}
		energy += w * math.Pow(10, l/10)
		weight += w
	}
	if weight == 0 {
		return 0, errNoSound
	}
	return math.Round(10*math.Log10(energy/weight)*10) / 10, nil
}

var integratedRe = regexp.MustCompile(`Integrated loudness:\s*\n\s*I:\s*(-?[\d.]+|-inf|nan) LUFS`)

// run measures one stretch, or the whole file when length is 0.
func (m *Meter) run(ctx context.Context, path string, audio int, start, length time.Duration) (float64, error) {
	ctx, cancel := context.WithTimeout(ctx, runTimeout)
	defer cancel()
	args := []string{"-hide_banner", "-nostdin", "-nostats"}
	if start > 0 {
		args = append(args, "-ss", strconv.FormatFloat(start.Seconds(), 'f', 3, 64))
	}
	args = append(args, "-i", path)
	if length > 0 {
		args = append(args, "-t", strconv.FormatFloat(length.Seconds(), 'f', 3, 64))
	}
	args = append(args, "-map", "0:a:"+strconv.Itoa(audio), "-vn", "-sn", "-dn",
		"-af", "ebur128=framelog=verbose", "-f", "null", "-")
	cmd := exec.CommandContext(ctx, m.FFmpeg, args...)
	var out strings.Builder
	cmd.Stderr = &out
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	if m.LowPriority != nil {
		m.LowPriority(cmd.Process.Pid)
	}
	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		return 0, fmt.Errorf("ffmpeg %s: %w", path, err)
	}
	return parseIntegrated(out.String())
}

func parseIntegrated(out string) (float64, error) {
	match := integratedRe.FindAllStringSubmatch(out, -1)
	if match == nil {
		return 0, errors.New("no loudness in ffmpeg's output")
	}
	v := match[len(match)-1][1]
	if v == "-inf" || v == "nan" {
		return silence - 1, nil
	}
	return strconv.ParseFloat(v, 64)
}

func (m *Meter) retryLater(id int64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.retryAfter[id]
	if ok && time.Now().After(t) {
		delete(m.retryAfter, id)
		return false
	}
	return ok
}

func (m *Meter) later(id int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.retryAfter == nil {
		m.retryAfter = map[int64]time.Time{}
	}
	m.retryAfter[id] = time.Now().Add(retryFailed)
}
