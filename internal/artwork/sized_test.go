package artwork

import (
	"image"
	"image/jpeg"
	"image/png"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestWidth(t *testing.T) {
	for q, want := range map[string]int{"": 0, "w=abc": 0, "w=-3": 0, "w=100": 120, "w=216": 240, "w=480": 480, "w=9999": 3840} {
		if got := Width(httptest.NewRequest("GET", "/x?"+q, nil)); got != want {
			t.Errorf("%s: %d, want %d", q, got, want)
		}
	}
}

func TestTMDBWidth(t *testing.T) {
	for _, c := range []struct {
		src   string
		width int
		want  string
	}{
		{"https://image.tmdb.org/t/p/w500/abc.jpg", 240, "https://image.tmdb.org/t/p/w300/abc.jpg"},
		{"https://image.tmdb.org/t/p/w1280/abc.jpg", 1920, "https://image.tmdb.org/t/p/original/abc.jpg"},
		{"https://image.tmdb.org/t/p/h632/abc.jpg", 160, "https://image.tmdb.org/t/p/w185/abc.jpg"},
		{"/media/Movies/Film/poster.jpg", 240, "/media/Movies/Film/poster.jpg"},
	} {
		if got := TMDBWidth(c.src, c.width); got != c.want {
			t.Errorf("TMDBWidth(%q, %d) = %q, want %q", c.src, c.width, got, c.want)
		}
	}
}

func picture(t *testing.T, path string, w, h int, alpha uint8) {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = 200
		if i%4 == 3 {
			img.Pix[i] = alpha
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if filepath.Ext(path) == ".png" {
		err = png.Encode(f, img)
	} else {
		err = jpeg.Encode(f, img, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func size(t *testing.T, path string) (int, int, string) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	cfg, format, err := image.DecodeConfig(f)
	if err != nil {
		t.Fatal(err)
	}
	return cfg.Width, cfg.Height, format
}

// A big cover in a library folder is made as small as the screen asks,
// once, and a small one is served as it is.
func TestServeSized(t *testing.T) {
	dir := t.TempDir()
	c := NewCache(filepath.Join(dir, "cache"), "ffmpeg")
	big := filepath.Join(dir, "cover.jpg")
	picture(t, big, 3000, 3000, 255)
	small := filepath.Join(dir, "small.jpg")
	picture(t, small, 200, 300, 255)
	logo := filepath.Join(dir, "box.png")
	picture(t, logo, 1000, 500, 128)

	for range 2 {
		rec := httptest.NewRecorder()
		c.Serve(rec, httptest.NewRequest("GET", "/i?w=300", nil), big)
		if rec.Code != 200 {
			t.Fatalf("status %d", rec.Code)
		}
		cfg, format, err := image.DecodeConfig(rec.Body)
		if err != nil || cfg.Width != 320 || cfg.Height != 320 || format != "jpeg" {
			t.Fatalf("got %dx%d %s %v, want 320x320 jpeg", cfg.Width, cfg.Height, format, err)
		}
	}
	if p := c.sized(big, 320); p == big {
		t.Fatal("not cached")
	} else if w, _, _ := size(t, p); w != 320 {
		t.Fatalf("cached %d wide", w)
	}
	if p := c.sized(small, 320); p != small {
		t.Fatalf("small picture made again: %s", p)
	}
	p := c.sized(logo, 240)
	if w, h, format := size(t, p); w != 240 || h != 120 || format != "png" {
		t.Fatalf("see-through picture: %dx%d %s", w, h, format)
	}

	// Without a width, the picture as it is.
	rec := httptest.NewRecorder()
	c.Serve(rec, httptest.NewRequest("GET", "/i", nil), big)
	if cfg, _, _ := image.DecodeConfig(rec.Body); cfg.Width != 3000 {
		t.Fatalf("no width asked, got %d wide", cfg.Width)
	}
}
