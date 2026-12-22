package loudness

import (
	"context"
	"io"
	"log/slog"
	"math"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
	"time"

	"github.com/yeixio/matinee/internal/store"
	"github.com/yeixio/matinee/internal/stream"
)

func TestAutoGain(t *testing.T) {
	for _, c := range []struct{ lufs, want float64 }{
		{-35, MaxAutoGain}, // nearly silent: capped
		{-24, 8},
		{-16.3, 0}, // close enough already
		{-10, 0},   // loud titles aren't made louder
	} {
		if got := AutoGain(c.lufs); got != c.want {
			t.Errorf("AutoGain(%v) = %v, want %v", c.lufs, got, c.want)
		}
	}
}

func TestParseIntegrated(t *testing.T) {
	out := "[Parsed_ebur128_0 @ 0x1] Summary:\n\n  Integrated loudness:\n    I:         -23.4 LUFS\n    Threshold: -33.4 LUFS\n"
	if v, err := parseIntegrated(out); err != nil || v != -23.4 {
		t.Errorf("got %v, %v", v, err)
	}
	if _, err := parseIntegrated("nothing"); err == nil {
		t.Error("no summary should be an error")
	}
}

func clip(t *testing.T, ffmpeg, path, audio string, secs int) {
	t.Helper()
	d := strconv.Itoa(secs)
	out, err := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc2=size=160x90:rate=6:duration="+d,
		"-f", "lavfi", "-i", audio+":d="+d+":r=48000", "-ac", "2",
		"-c:v", "libx264", "-preset", "ultrafast", "-c:a", "flac", path).CombinedOutput()
	if err != nil {
		t.Skipf("can't make a clip here: %v\n%s", err, out)
	}
}

// A quiet video (about -28 LUFS) is measured, and Auto brings it within 2 LU of the target
// without going over -1 dBTP.
func TestMeasureAndAuto(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "quiet.mkv")
	clip(t, ffmpeg, src, "anoisesrc=c=pink:a=0.2", 6)
	m := &Meter{FFmpeg: ffmpeg}
	lufs, err := m.Measure(context.Background(), src, 0, 6*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if lufs > -25 || lufs < -31 {
		t.Fatalf("measured %.1f LUFS, want about -28", lufs)
	}

	tr := stream.NewTranscoder(ffmpeg, filepath.Join(dir, "cache"), nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	defer tr.Close()
	w := 160
	it := store.Item{ID: 1, Path: src, VideoCodec: "h264", AudioCodec: "flac", Width: &w}
	gain := AutoGain(lufs)
	id, err := tr.StartFor(context.Background(), 1, it, 0, stream.Request{BurnSub: -1, BoostDb: gain})
	if err != nil {
		t.Fatal(err)
	}
	out, _ := exec.Command(ffmpeg, "-hide_banner", "-nostats", "-i", filepath.Join(dir, "cache", id, "seg00000.ts"),
		"-af", "ebur128=peak=true:framelog=verbose", "-f", "null", "-").CombinedOutput()
	i := regexp.MustCompile(`I:\s+(-?[\d.]+) LUFS`).FindAllSubmatch(out, -1)
	p := regexp.MustCompile(`Peak:\s+(-?[\d.]+) dBFS`).FindAllSubmatch(out, -1)
	if i == nil || p == nil {
		t.Fatalf("no loudness in:\n%s", out)
	}
	got, _ := strconv.ParseFloat(string(i[len(i)-1][1]), 64)
	peak, _ := strconv.ParseFloat(string(p[len(p)-1][1]), 64)
	if math.Abs(got-Target) > 2 {
		t.Errorf("Auto added %.1f dB to %.1f LUFS and made %.1f LUFS, want within 2 LU of %.1f", gain, lufs, got, Target)
	}
	if peak > -1 {
		t.Errorf("boosted stream peaks at %.1f dBTP", peak)
	}
}

// A long video is measured in stretches, which come to about what the
// whole measures.
func TestMeasureInStretches(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	old := windowLen
	windowLen = time.Second
	defer func() { windowLen = old }()
	src := filepath.Join(t.TempDir(), "long.mkv")
	clip(t, ffmpeg, src, "anoisesrc=c=pink:a=0.05", 30)
	m := &Meter{FFmpeg: ffmpeg}
	whole, err := m.run(context.Background(), src, 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	parts, err := m.Measure(context.Background(), src, 0, 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(whole-parts) > 1.5 {
		t.Errorf("stretches measure %.1f LUFS, the whole %.1f", parts, whole)
	}
}
