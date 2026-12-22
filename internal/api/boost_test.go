package api

import (
	"context"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/yeixio/matinee/internal/loudness"
	"github.com/yeixio/matinee/internal/store"
)

// Volume boost: a person's default, a pick kept for the title, how loud
// the title measured, and a boosted stream that is louder.
func TestVolumeBoost(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	c, tmp, db := newTestServerStore(t)
	var login struct{ Token string }
	c.do("POST", "/api/v1/setup", credentials{"admin", "correct horse"}, &login)
	c.token = login.Token

	dir := filepath.Join(tmp, "movies", "Quiet (2020)")
	makeMedia(t, filepath.Join(dir, "Quiet (2020).mkv"),
		"-f", "lavfi", "-i", "color=c=black:duration=6:size=320x240:rate=24",
		"-f", "lavfi", "-i", "anoisesrc=c=pink:a=0.05:d=6:r=48000", "-ac", "2",
		"-t", "6", "-c:v", "libx264", "-preset", "ultrafast", "-c:a", "aac")
	var lib store.Library
	c.do("POST", "/api/v1/libraries", map[string]any{"name": "Movies", "kind": "movies", "paths": []string{filepath.Join(tmp, "movies")}}, &lib)
	waitForScan(t, c)
	var items []store.Item
	c.do("GET", "/api/v1/libraries/"+itoa(lib.ID)+"/items", nil, &items)
	if len(items) != 1 {
		t.Fatalf("items: %+v", items)
	}
	it := items[0]
	base := "/api/v1/items/" + itoa(it.ID)

	type view struct {
		TrackPick *trackPickView
		Loudness  *loudnessView
	}
	item := func() view {
		t.Helper()
		var v view
		if code := c.do("GET", base, nil, &v); code != 200 || v.TrackPick == nil {
			t.Fatalf("get item: %d %+v", code, v)
		}
		return v
	}
	if v := item(); v.TrackPick.Boost != "off" || v.Loudness != nil {
		t.Fatalf("before anything: %+v %+v", v.TrackPick, v.Loudness)
	}

	// Measured at -30 LUFS: Auto adds the most it may.
	full, err := db.Item(context.Background(), 0, it.ID)
	if err != nil {
		t.Fatal(err)
	}
	lufs := -30.0
	if err := db.SetLoudness(context.Background(), it.ID, &lufs, store.MediaKey(loudness.Version, full.Size, full.Mtime)); err != nil {
		t.Fatal(err)
	}
	if v := item(); v.Loudness == nil || v.Loudness.LUFS != -30 || v.Loudness.AutoBoostDb != loudness.MaxAutoGain {
		t.Fatalf("loudness: %+v", v.Loudness)
	}

	if code := c.do("PUT", "/api/v1/me/playback", map[string]any{"volumeBoost": "auto"}, nil); code != 200 {
		t.Fatalf("set default: %d", code)
	}
	if v := item(); v.TrackPick.Boost != "auto" || v.TrackPick.BoostRemembered {
		t.Fatalf("default auto: %+v", v.TrackPick)
	}
	if code := c.do("PUT", base+"/tracks", map[string]any{"boost": "6"}, nil); code != http.StatusNoContent {
		t.Fatalf("pick +6: %d", code)
	}
	if v := item(); v.TrackPick.Boost != "6" || !v.TrackPick.BoostRemembered {
		t.Fatalf("picked +6: %+v", v.TrackPick)
	}
	for _, bad := range []string{"13", "loud", ""} {
		if code := c.do("PUT", base+"/tracks", map[string]any{"boost": bad}, nil); code != http.StatusBadRequest {
			t.Errorf("pick %q: %d", bad, code)
		}
		if bad != "" {
			if code := c.do("PUT", "/api/v1/me/playback", map[string]any{"volumeBoost": bad}, nil); code != http.StatusBadRequest {
				t.Errorf("default %q: %d", bad, code)
			}
		}
	}

	level := func(query string) float64 {
		t.Helper()
		var hls struct{ URL string }
		if code := c.do("POST", base+"/hls"+query, nil, &hls); code != 200 {
			t.Fatalf("start hls%s: %d", query, code)
		}
		seg := filepath.Join(t.TempDir(), "seg.ts")
		os.WriteFile(seg, []byte(get(t, c, strings.Replace(hls.URL, "index.m3u8", "seg00000.ts", 1))), 0o644)
		out, _ := exec.Command("ffmpeg", "-hide_banner", "-i", seg, "-af", "volumedetect", "-vn", "-f", "null", "-").CombinedOutput()
		m := regexp.MustCompile(`mean_volume: (-?[\d.]+) dB`).FindSubmatch(out)
		if m == nil {
			t.Fatalf("no volume for hls%s:\n%s", query, out)
		}
		v, _ := strconv.ParseFloat(string(m[1]), 64)
		return v
	}
	plain, auto := level("?quality=original"), level("?quality=original&boost=auto")
	if d := auto - plain; d < 10 || d > 14 {
		t.Errorf("boost=auto (+12 dB) made it %.1f dB louder", d)
	}
	if code := c.do("POST", base+"/hls?boost=99", nil, nil); code != http.StatusBadRequest {
		t.Errorf("boost=99: %d", code)
	}
}
