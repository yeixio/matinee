package stream

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/yeixio/matinee/internal/store"
)

// A player that goes quiet for a few minutes (paused, or its network
// dropped) comes back to the same stream: FFmpeg waits paused rather than
// being stopped, goes on when asked, and is stopped only after idleTimeout.
func TestQuietPlayerComesBackToItsStream(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "clip.mkv")
	gen := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc=size=320x180:rate=24:duration=60",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=60", "-c:v", "mpeg4", "-c:a", "mp3", src)
	if out, err := gen.CombinedOutput(); err != nil {
		t.Fatalf("make clip: %v\n%s", err, out)
	}
	tr := NewTranscoder(ffmpeg, filepath.Join(dir, "cache"), nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	defer tr.Close()
	const user = 7
	id, err := tr.StartFor(context.Background(), user, store.Item{ID: 1, Path: src, VideoCodec: "mpeg4", AudioCodec: "mp3"}, 0, Request{BurnSub: -1})
	if err != nil {
		t.Fatal(err)
	}
	ago := func(d time.Duration) {
		tr.mu.Lock()
		tr.sessions[id].lastSeen = time.Now().Add(-d)
		tr.mu.Unlock()
	}
	state := func() (ok, quiet bool) {
		tr.mu.Lock()
		defer tr.mu.Unlock()
		s, ok := tr.sessions[id]
		return ok, ok && s.quiet
	}

	// Playing from its buffer, a player can go minutes without asking.
	ago(quietAfter - 10*time.Second)
	tr.reapIdle(time.Now())
	if ok, quiet := state(); !ok || quiet {
		t.Fatalf("after %v: kept %v, paused %v; want kept and still going", quietAfter-10*time.Second, ok, quiet)
	}

	ago(quietAfter + 30*time.Second)
	tr.reapIdle(time.Now())
	if ok, quiet := state(); !ok || !quiet {
		t.Fatalf("after %v quiet: kept %v, paused %v; want kept and paused", quietAfter, ok, quiet)
	}

	rec := httptest.NewRecorder()
	tr.ServeFile(rec, httptest.NewRequest(http.MethodGet, "/", nil), user, id, "seg00001.ts")
	if rec.Code != http.StatusOK {
		t.Fatalf("piece after coming back: %d, want 200", rec.Code)
	}
	if ok, quiet := state(); !ok || quiet {
		t.Fatalf("after coming back: kept %v, paused %v; want kept and going", ok, quiet)
	}

	ago(idleTimeout + time.Second)
	tr.reapIdle(time.Now())
	if ok, _ := state(); ok {
		t.Fatalf("still kept after %v with nobody asking", idleTimeout)
	}
}

// Live TV can't wait paused (its pieces move on), so it stops after liveIdle.
func TestQuietLiveStreamStops(t *testing.T) {
	tr := NewTranscoder("ffmpeg", filepath.Join(t.TempDir(), "cache"), nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	defer tr.Close()
	s := &session{id: "live", userID: 7, live: true, cmd: &exec.Cmd{}, done: make(chan struct{}), lastSeen: time.Now().Add(-liveIdle - time.Second), started: time.Now()}
	close(s.done)
	tr.mu.Lock()
	tr.sessions[s.id] = s
	tr.mu.Unlock()
	tr.reapIdle(time.Now())
	tr.mu.Lock()
	_, kept := tr.sessions[s.id]
	tr.mu.Unlock()
	if kept {
		t.Fatal("a quiet live stream was kept")
	}
}
