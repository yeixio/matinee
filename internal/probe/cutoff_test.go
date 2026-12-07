package probe

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

// A download whose end was never written keeps its header and index, so it
// says it runs its full length, but its data stops partway: the analysis
// finds where, and leaves a whole file alone. Also for an MKV.
func TestCutOffFiles(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("ffprobe not installed")
	}
	for _, ext := range []string{"mp4", "mkv"} {
		t.Run(ext, func(t *testing.T) {
			dir := t.TempDir()
			whole := filepath.Join(dir, "whole."+ext)
			args := []string{"-loglevel", "error", "-f", "lavfi", "-i", "testsrc=s=320x180:r=24:d=300",
				"-f", "lavfi", "-i", "sine=d=300", "-c:v", "libx264", "-preset", "ultrafast", "-g", "48", "-c:a", "aac"}
			if ext == "mp4" {
				// The index up front, as most downloads have it, so a cut
				// copy still has it all.
				args = append(args, "-movflags", "+faststart")
			}
			if out, err := exec.Command(ffmpeg, append(args, whole)...).CombinedOutput(); err != nil {
				t.Fatalf("make file: %v\n%s", err, out)
			}
			p := Prober{Path: ffprobe}
			mi, err := p.Analyze(context.Background(), whole)
			if err != nil {
				t.Fatal(err)
			}
			if mi.CutOffMs != 0 || slices.Contains(mi.Tags(), "damaged") {
				t.Fatalf("whole file: cut off at %d ms, tags %v", mi.CutOffMs, mi.Tags())
			}

			data, err := os.ReadFile(whole)
			if err != nil {
				t.Fatal(err)
			}
			cut := filepath.Join(dir, "cut."+ext)
			if err := os.WriteFile(cut, data[:len(data)*4/10], 0o644); err != nil {
				t.Fatal(err)
			}
			mi, err = p.Analyze(context.Background(), cut)
			if err != nil {
				if ext == "mkv" {
					t.Skipf("ffprobe can't read a cut MKV here: %v", err)
				}
				t.Fatal(err)
			}
			if ext == "mkv" && mi.DurationMs < 200*1000 {
				// Without its index at the end, FFmpeg works out a cut MKV's
				// length from what's there: nothing to find.
				t.Skipf("cut MKV reads as %d ms long", mi.DurationMs)
			}
			// About 40% of 300 s, give or take a keyframe and the header.
			if mi.CutOffMs < 100*1000 || mi.CutOffMs > 130*1000 {
				t.Fatalf("cut file: cut off at %d ms of %d, want about 120000", mi.CutOffMs, mi.DurationMs)
			}
			if !slices.Contains(mi.Tags(), "damaged") {
				t.Errorf("cut file tags %v, want damaged", mi.Tags())
			}
		})
	}
}
