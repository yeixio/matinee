package stream

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A player asking again and again for a stream that's gone is logged once,
// so the log says why it stopped without filling up.
func TestRefusedStreamIsLoggedOnce(t *testing.T) {
	var buf bytes.Buffer
	tr := NewTranscoder("ffmpeg", t.TempDir(), nil, slog.New(slog.NewTextHandler(&buf, nil)))
	defer tr.Close()
	for range 5 {
		w := httptest.NewRecorder()
		tr.ServeFile(w, httptest.NewRequest("GET", "/api/v1/hls/gone/seg00042.ts", nil), 7, "gone", "seg00042.ts")
		if w.Code != http.StatusNotFound {
			t.Fatalf("status %d, want 404", w.Code)
		}
	}
	if n := strings.Count(buf.String(), "stream request refused"); n != 1 {
		t.Fatalf("logged %d times, want once:\n%s", n, buf.String())
	}
	if !strings.Contains(buf.String(), "status=404") || !strings.Contains(buf.String(), "seg00042.ts") {
		t.Fatalf("log doesn't say what was refused:\n%s", buf.String())
	}
}
