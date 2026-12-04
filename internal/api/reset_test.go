package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/yeixio/matinee/internal/tz"
)

func TestResetSettings(t *testing.T) {
	c, _ := newTestServer(t)
	var login struct{ Token string }
	c.do("POST", "/api/setup", credentials{"admin", "correct horse"}, &login)
	c.token = login.Token

	var fresh, changed, reset serverSettings
	c.do("GET", "/api/settings", nil, &fresh)
	change := map[string]any{
		"adaptiveQuality": false, "qualitySteps": []string{"720p"}, "remoteQualityCap": "480p",
		"phoneQualityCap": "360p", "mobileDataQualityCap": "none", "toneMapping": "mobius",
		"remoteTrailers": false, "holidayRows": false, "onlineLyrics": true, "subtitleSync": false,
		"boxOfficeAsksNeedApproval": true, "boxOfficeReplaceDamaged": true,
		// Kept: who may ask, and sign-in at home.
		"requests": "auto", "requireSignInAtHome": true,
	}
	if code := c.do("PUT", "/api/settings", change, &changed); code != http.StatusOK {
		t.Fatalf("save: %d", code)
	}
	if changed.AdaptiveQuality || changed.PhoneQualityCap != "360p" || changed.MobileDataQualityCap != "none" {
		t.Fatalf("not saved: %+v", changed)
	}
	if code := c.do("POST", "/api/settings/reset", nil, &reset); code != http.StatusOK {
		t.Fatalf("reset: %d", code)
	}
	// Everything but what's kept matches a new server.
	want := fresh
	want.Requests, want.RequireSignInAtHome = "auto", true
	got, _ := json.Marshal(reset)
	wantJSON, _ := json.Marshal(want)
	if string(got) != string(wantJSON) {
		t.Errorf("after reset\n got %s\nwant %s", got, wantJSON)
	}
	if !reset.AdaptiveQuality || reset.PhoneQualityCap != "1080p" || reset.MobileDataQualityCap != "720p" {
		t.Errorf("defaults: %+v", reset)
	}

	// A person's own settings.
	c.do("PUT", "/api/me/playback", map[string]any{"autoPlay": false, "binge": true}, nil)
	if code := c.do("POST", "/api/me/settings/reset", nil, nil); code != http.StatusNoContent {
		t.Fatalf("reset mine: %d", code)
	}
	var mine playbackPrefs
	c.do("GET", "/api/me/playback", nil, &mine)
	if mine != defaultPlayback {
		t.Errorf("playback after reset: %+v", mine)
	}
}

// TestResetCoversEverySetting makes each setting PUT /settings saves either
// reset or kept on purpose, so a new one isn't forgotten.
func TestResetCoversEverySetting(t *testing.T) {
	src, err := os.ReadFile(filepath.Join(".", "home.go"))
	if err != nil {
		t.Fatal(err)
	}
	// putSettings saves with s.Store.SetSetting(ctx, <key>, ...).
	start := strings.Index(string(src), "func (s *Server) putSettings")
	body := string(src[start:])
	if end := strings.Index(body, "\n}\n"); end > 0 {
		body = body[:end]
	}
	known := append(slices.Clone(resetKeys), keptOnReset...)
	// Every key putSettings saves by name. A new one fails here until it's
	// added, and to resetKeys or keptOnReset.
	names := map[string]string{
		"SettingHardwareAcceleration": SettingHardwareAcceleration, "settingAdaptiveQuality": settingAdaptiveQuality,
		"settingAsksNeedApproval": settingAsksNeedApproval, "settingHolidayRows": settingHolidayRows, "settingHomeSignIn": settingHomeSignIn,
		"settingQualitySteps": settingQualitySteps, "settingRemoteQualityCap": settingRemoteQualityCap, "settingRemoteTrailers": settingRemoteTrailers,
		"settingReplaceDamaged": settingReplaceDamaged, "settingRequests": settingRequests, "settingSubtitleSync": settingSubtitleSync,
		"settingTheme": settingTheme, "settingToneMapping": settingToneMapping, "tz.Setting": tz.Setting,
		// The smart limits, saved in a loop.
		"c.key": settingPhoneQualityCap,
	}
	for _, m := range regexp.MustCompile(`SetSetting\(ctx, ([A-Za-z.]+),`).FindAllStringSubmatch(body, -1) {
		key, ok := names[m[1]]
		if !ok {
			t.Errorf("putSettings saves %s: add it to this test, and to resetKeys or keptOnReset", m[1])
			continue
		}
		if !slices.Contains(known, key) {
			t.Errorf("%s (%s) is neither reset nor kept: add it to resetKeys or keptOnReset", m[1], key)
		}
	}
	if !slices.Contains(resetKeys, settingMobileDataQualityCap) {
		t.Error("the mobile data limit isn't reset")
	}
}
