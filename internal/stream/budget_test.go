package stream

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yeixio/matinee/internal/hwaccel"
	"github.com/yeixio/matinee/internal/store"
)

// A CPU conversion that runs too slowly makes the next ones of files like
// it start a step lower; one with room to spare brings a step back.
func TestCPUBudgetLearns(t *testing.T) {
	tr := &Transcoder{Log: slog.New(slog.DiscardHandler), sessions: map[string]*session{}}
	heavy4K := heavinessOf(store.Item{Width: intp(3840)}, true, hwaccel.CPU)
	light := heavinessOf(store.Item{Width: intp(1920)}, false, hwaccel.CPU)
	now := time.Now()
	// run adds a CPU conversion of h, top step width wide, that has made
	// pieces seconds of video in elapsed.
	run := func(id string, h heaviness, width, pieces int, elapsed time.Duration) *session {
		dir := t.TempDir()
		for i := range pieces {
			os.WriteFile(filepath.Join(dir, fmt.Sprintf("seg_0_%05d.ts", i)), nil, 0o644)
		}
		s := &session{id: id, dir: dir, started: now.Add(-elapsed), done: make(chan struct{}), mode: hwaccel.CPU, heavy: h, topWidth: width}
		tr.sessions[id] = s
		return s
	}

	// 10 pieces of 4 s in 40 s: too soon to judge.
	early := run("early", heavy4K, 1920, 10, 40*time.Second)
	tr.judgeSpeeds(now)
	if early.judged || tr.cpuTop(heavy4K) != 0 {
		t.Fatal("judged too soon")
	}
	// 12 pieces (48 s) in 46 s: about real time, too slow.
	delete(tr.sessions, "early")
	run("slow", heavy4K, 1920, 12, 46*time.Second)
	tr.judgeSpeeds(now)
	if got := tr.cpuTop(heavy4K); got != 1280 {
		t.Fatalf("after a slow 1080p: top %d, want 1280", got)
	}
	if got := ids(tr.withinCPUTop(heavy4K, Steps)); got != "720p,480p,360p" {
		t.Fatalf("next steps %s", got)
	}
	if tr.cpuTop(light) != 0 {
		t.Fatal("lighter files are limited too")
	}
	// Judged once only.
	tr.judgeSpeeds(now)
	if got := tr.cpuTop(heavy4K); got != 1280 {
		t.Fatalf("judged twice: %d", got)
	}
	// Plenty of room at 720p (60 pieces = 240 s in 50 s): back to no limit.
	run("fast", heavy4K, 1280, 60, 50*time.Second)
	tr.judgeSpeeds(now)
	if got := tr.cpuTop(heavy4K); got != 0 {
		t.Fatalf("after a fast 720p: top %d, want none", got)
	}
	// Slower than real time (8 pieces = 32 s in 46 s) drops two steps.
	tr.cpuTops = map[heaviness]int{}
	run("crawl", heavy4K, 1920, 8, 46*time.Second)
	tr.judgeSpeeds(now)
	if got := tr.cpuTop(heavy4K); got != 854 {
		t.Fatalf("after a crawl at 1080p: top %d, want 854", got)
	}
	// Never below 360p.
	tr.cpuTops[heavy4K] = 640
	run("slowest", heavy4K, 640, 12, 46*time.Second)
	tr.judgeSpeeds(now)
	if got := ids(tr.withinCPUTop(heavy4K, Steps)); got != "360p" {
		t.Fatalf("lowest: %s", got)
	}
}

// 4K HDR on the CPU, and files the CPU has been too slow for, wait for a
// head start; everything else starts as soon as the first piece is ready.
func TestHeadStart(t *testing.T) {
	tr := &Transcoder{cpuTops: map[heaviness]int{}}
	heavy4K := heavinessOf(store.Item{Width: intp(3840)}, true, hwaccel.CPU)
	plain4K := heavinessOf(store.Item{Width: intp(3840)}, false, hwaccel.CPU)
	hd := heavinessOf(store.Item{Width: intp(1920)}, false, hwaccel.CPU)
	if !tr.needsHeadStart(heavy4K) {
		t.Error("4K HDR gets no head start")
	}
	if tr.needsHeadStart(plain4K) || tr.needsHeadStart(hd) {
		t.Error("head start for a file the CPU has kept up with")
	}
	tr.cpuTops[hd] = 1280
	if !tr.needsHeadStart(hd) {
		t.Error("no head start once the CPU was too slow")
	}
}

// Decoder complaints FFmpeg works around are noted once per conversion,
// not as a warning per line.
func TestHarmlessFFmpegNotes(t *testing.T) {
	var buf strings.Builder
	l := &logWriter{log: slog.New(slog.NewTextHandler(&buf, nil)), session: "s"}
	for range 5 {
		l.Write([]byte("[hevc @ 0x5581] PPS changed between slices.\n"))
	}
	l.Write([]byte("[aac @ 0x55] Invalid data found\n"))
	out := buf.String()
	if n := strings.Count(out, "glitches"); n != 1 {
		t.Errorf("noted %d times, want once:\n%s", n, out)
	}
	if strings.Count(out, "level=WARN") != 1 {
		t.Errorf("want one warning, for the real problem:\n%s", out)
	}
}
