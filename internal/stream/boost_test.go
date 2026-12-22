package stream

import (
	"context"
	"io"
	"log/slog"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/yeixio/matinee/internal/store"
)

func TestBoostFilter(t *testing.T) {
	if got := BoostFilter(0); got != "" {
		t.Errorf("none: %q", got)
	}
	if got := BoostFilter(30); !strings.HasPrefix(got, "volume=12.0dB,alimiter=") {
		t.Errorf("capped: %q", got)
	}
	if got := audioFilters(100, true, 6); !strings.HasPrefix(got, "adelay=delays=100:all=1,aformat=") || !strings.HasSuffix(got, ",volume=6.0dB,alimiter=limit=0.71:attack=5:release=50:level=disabled") {
		t.Errorf("chain: %q", got)
	}
}

// measure is a file's integrated loudness and true peak, from FFmpeg's ebur128.
func measure(t *testing.T, ffmpeg, path string) (lufs, peak float64) {
	t.Helper()
	out, _ := exec.Command(ffmpeg, "-hide_banner", "-nostats", "-i", path, "-map", "0:a:0", "-af", "ebur128=peak=true:framelog=verbose", "-f", "null", "-").CombinedOutput()
	i := regexp.MustCompile(`I:\s+(-?[\d.]+) LUFS`).FindAllSubmatch(out, -1)
	p := regexp.MustCompile(`Peak:\s+(-?[\d.]+) dBFS`).FindAllSubmatch(out, -1)
	if i == nil || p == nil {
		t.Fatalf("no loudness in:\n%s", out)
	}
	lufs, _ = strconv.ParseFloat(string(i[len(i)-1][1]), 64)
	peak, _ = strconv.ParseFloat(string(p[len(p)-1][1]), 64)
	return lufs, peak
}

// A boosted stream is that much louder, and one that already peaks near
// full scale is limited below it, not clipped.
func TestStartBoost(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	dir := t.TempDir()
	clip := func(name, source string) string {
		src := filepath.Join(dir, name)
		gen := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error",
			"-f", "lavfi", "-i", "testsrc2=size=320x180:rate=12:duration=4",
			"-f", "lavfi", "-i", source, "-ac", "2",
			"-c:v", "libx264", "-preset", "ultrafast", "-c:a", "flac", src)
		if out, err := gen.CombinedOutput(); err != nil {
			t.Skipf("can't make a clip here: %v\n%s", err, out)
		}
		return src
	}
	quiet := clip("quiet.mkv", "anoisesrc=c=pink:a=0.03:d=4:r=48000:seed=42")
	// Already peaking at full scale, like a loud action film.
	loud := clip("loud.mkv", "anoisesrc=c=pink:a=0.9:d=4:r=48000:seed=42")
	tr := NewTranscoder(ffmpeg, filepath.Join(dir, "cache"), nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	defer tr.Close()
	play := func(user int64, path string, boost float64) string {
		t.Helper()
		it := store.Item{ID: user, Path: path, VideoCodec: "h264", AudioCodec: "flac", Width: intp(320)}
		id, err := tr.StartFor(context.Background(), user, it, 0, Request{BurnSub: -1, BoostDb: boost})
		if err != nil {
			t.Fatal(err)
		}
		return filepath.Join(dir, "cache", id, "seg00000.ts")
	}
	before, _ := measure(t, ffmpeg, play(1, quiet, 0))
	after, peak := measure(t, ffmpeg, play(2, quiet, 10))
	if d := after - before; d < 9 || d > 11 {
		t.Errorf("+10 dB made it %.1f LU louder (%.1f → %.1f LUFS)", d, before, after)
	}
	if peak > -1 {
		t.Errorf("quiet clip boosted peaks at %.1f dBTP", peak)
	}
	_, lp := measure(t, ffmpeg, play(3, loud, 10))
	t.Logf("loud clip +10 dB peaks at %.1f dBTP", lp)
	if peak := lp; peak > -1 {
		t.Errorf("loud clip boosted by 10 dB peaks at %.1f dBTP; want limited below -1", peak)
	}
}
