package credits

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yeixio/matinee/internal/probe"
	"github.com/yeixio/matinee/internal/store"
)

// font finds a TrueType font for FFmpeg's drawtext, or skips the test.
func font(t *testing.T) string {
	t.Helper()
	for _, f := range []string{
		"/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf",
		"/usr/share/fonts/TTF/DejaVuSans.ttf",
		"/System/Library/Fonts/Supplemental/Arial.ttf",
		"/Library/Fonts/Arial.ttf",
	} {
		if _, err := os.Stat(f); err == nil {
			return f
		}
	}
	t.Skip("no font for drawtext")
	return ""
}

// creditsSample makes a 720p video: a lit scene for scene, then a dense
// roll of names in three columns for roll, then a studio card (a little
// writing on black) for card.
func creditsSample(t *testing.T, scene, roll, card time.Duration) string {
	t.Helper()
	if testing.Short() {
		t.Skip("makes a two-minute video")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	f := font(t)
	dir := t.TempDir()
	var jobs, names []string
	for i := range 300 {
		jobs = append(jobs, []string{"Gaffer", "Best Boy Electric", "Key Grip", "Second Unit Director", "Visual Effects Supervisor", "Location Manager"}[i%6])
		names = append(names, []string{"Alex Hernandez", "Jordan Okafor", "Sam Lindqvist", "Taylor Nakamura", "Morgan Delacroix", "Casey Whitfield"}[(i*7)%6])
	}
	write := func(name string, lines []string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	left, right := write("left.txt", jobs), write("right.txt", names)
	text := func(file string, x int) string {
		return fmt.Sprintf("drawtext=fontfile=%s:textfile=%s:fontsize=27:fontcolor=white:line_spacing=7:x=%d:y=h-t*40", f, file, x)
	}
	secs := func(d time.Duration) string { return fmt.Sprintf("%.0f", d.Seconds()) }
	out := filepath.Join(dir, "movie.mp4")
	args := []string{"-v", "error", "-y",
		"-f", "lavfi", "-i", "testsrc2=s=1280x720:r=12:d=" + secs(scene),
		"-f", "lavfi", "-i", "color=black:s=1280x720:r=12:d=" + secs(roll),
		"-f", "lavfi", "-i", "color=black:s=1280x720:r=12:d=" + secs(card),
		"-filter_complex", "[1:v]" + text(left, 130) + "," + text(right, 510) + "," + text(left, 880) + "[roll];" +
			fmt.Sprintf("[2:v]drawtext=fontfile=%s:text='A Studio Picture':fontsize=36:fontcolor=white:x=(w-tw)/2:y=(h-th)/2[card];", f) +
			"[0:v][roll][card]concat=n=3:v=1[v]",
		"-map", "[v]", "-c:v", "libx264", "-preset", "ultrafast", "-g", "24", "-pix_fmt", "yuv420p", out}
	if b, err := exec.Command("ffmpeg", args...).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v\n%s", err, b)
	}
	return out
}

// A dense credits roll counts as dark from its start, not just the sparse
// card at its end (Skip credits used to come up as the credits finished).
func TestDarknessDenseCreditsRoll(t *testing.T) {
	scene, roll, card := 40*time.Second, 70*time.Second, 25*time.Second
	file := creditsSample(t, scene, roll, card)
	end := scene + roll + card
	frames, err := Darkness(t.Context(), "ffmpeg", file, 0, end, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range frames {
		if f.At > scene+5*time.Second && f.At < scene+roll-5*time.Second && f.Black < darkBlack {
			t.Errorf("roll at %v is %d%% black, under %d%%", f.At, f.Black, darkBlack)
		}
	}
	start, stop, ok := FindDark(frames, end)
	if !ok || stop != 0 || start < scene-time.Second || start > scene+3*time.Second {
		t.Fatalf("credits at %v–%v (ok %v), want from about %v to the end", start, stop, ok, scene)
	}
}

func TestEarlier(t *testing.T) {
	const m = time.Minute
	dur := 20 * m
	music := found{start: 19 * m, source: FromAudio}
	cases := []struct {
		name               string
		darkStart, darkEnd time.Duration
		want               time.Duration
	}{
		{"dark credits run into the music", 17 * m, 0, 17 * m},
		{"dark credits stop just before the music", 17 * m, 19*m - 5*time.Second, 17 * m},
		{"a dark scene well before", 15 * m, 16 * m, 19 * m},
		{"dark only inside the music", 19*m + 10*time.Second, 0, 19 * m},
	}
	for _, c := range cases {
		if got := earlier(music, c.darkStart, c.darkEnd, dur); got.start != c.want || got.source != FromAudio {
			t.Errorf("%s: %v %s, want %v", c.name, got.start, got.source, c.want)
		}
	}
}

func TestChaptersStart(t *testing.T) {
	mi := func(m probe.MediaInfo) store.CreditsVideo {
		b, _ := json.Marshal(m)
		return store.CreditsVideo{MediaInfo: string(b)}
	}
	// Analyzed before credits scenes were skipped: the stored start was the
	// post-credits scene; the chapter list says better.
	v := mi(probe.MediaInfo{DurationMs: 6_000_000, CreditsMs: 5_900_000, ChapterList: []probe.Chapter{
		{Title: "Chapter 1", StartMs: 0}, {Title: "End Credits", StartMs: 5_400_000}, {Title: "Post-Credits Scene", StartMs: 5_900_000},
	}})
	if got := chaptersStart(v); got != 5_400_000 {
		t.Errorf("got %d", got)
	}
	if got := chaptersStart(mi(probe.MediaInfo{DurationMs: 6_000_000, CreditsMs: 5_000_000})); got != 5_000_000 {
		t.Errorf("no chapter list: got %d", got)
	}
	if got := chaptersStart(store.CreditsVideo{}); got != 0 {
		t.Errorf("no media info: got %d", got)
	}
}
