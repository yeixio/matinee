package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yeixio/matinee/internal/scan"
	"github.com/yeixio/matinee/internal/tz"
)

func TestFromHome(t *testing.T) {
	req := func(addr string, headers ...string) *http.Request {
		r := httptest.NewRequest("GET", "/api/v1/home", nil)
		r.RemoteAddr = addr
		for i := 0; i+1 < len(headers); i += 2 {
			r.Header.Set(headers[i], headers[i+1])
		}
		return r
	}
	s := &Server{}
	for _, tc := range []struct {
		r    *http.Request
		want bool
	}{
		{req("192.168.1.20:5000"), true},
		{req("10.0.0.7:5000"), true},
		{req("[fd00::5]:5000"), true},
		{req("[fe80::1]:5000"), true},
		{req("127.0.0.1:5000"), true},
		{req("[::ffff:192.168.1.20]:5000"), true},
		{req("203.0.113.9:5000"), false},
		{req("[2001:db8::1]:5000"), false},
		// Through a proxy every request looks private, so none count.
		{req("10.42.0.15:5000", "X-Forwarded-For", "203.0.113.9"), false},
		{req("10.42.0.15:5000", "X-Forwarded-For", "192.168.1.20"), false},
		{req("10.42.0.15:5000", "X-Real-IP", "192.168.1.20"), false},
		{req("10.42.0.15:5000", "Forwarded", "for=192.168.1.20"), false},
		{req("not an address"), false},
	} {
		if got := s.fromHome(tc.r); got != tc.want {
			t.Errorf("%s %v: fromHome = %v, want %v", tc.r.RemoteAddr, tc.r.Header, got, tc.want)
		}
	}

	// With its own home listener, the main address never counts.
	s = &Server{HomeListener: true}
	r := req("192.168.1.20:5000")
	if s.fromHome(r) {
		t.Error("main listener counted as home")
	}
	if !s.fromHome(r.WithContext(context.WithValue(r.Context(), homeKey{}, true))) {
		t.Error("home listener didn't count")
	}
}

// The test server listens on 127.0.0.1, so its requests come from home.
func TestHomeAccess(t *testing.T) {
	c, _ := newTestServer(t)
	guest := &client{t: t, base: c.base}

	var info struct{ HomeAccess bool }
	guest.do("GET", "/api/v1/server", nil, &info)
	if info.HomeAccess {
		t.Fatal("a server with no admin yet offered home access")
	}
	if code := guest.do("GET", "/api/v1/home", nil, nil); code != http.StatusUnauthorized {
		t.Fatalf("home before setup: %d", code)
	}

	var login struct{ Token string }
	c.do("POST", "/api/v1/setup", credentials{"admin", "correct horse"}, &login)
	c.token = login.Token

	guest.do("GET", "/api/v1/server", nil, &info)
	if !info.HomeAccess {
		t.Fatal("no home access by default")
	}
	var me struct {
		Username string
		Guest    bool
		IsAdmin  bool
	}
	if code := guest.do("GET", "/api/v1/me", nil, &me); code != 200 || !me.Guest || me.IsAdmin || me.Username != "Home" {
		t.Fatalf("guest /me: %d %+v", code, me)
	}
	for _, path := range []string{"/api/v1/home", "/api/v1/libraries", "/api/v1/search?q=x"} {
		if code := guest.do("GET", path, nil, nil); code != 200 {
			t.Errorf("guest %s: %d", path, code)
		}
	}
	// Anything beyond looking and playing still needs a sign-in.
	for _, rt := range []struct{ method, path string }{
		{"GET", "/api/v1/devices"}, {"GET", "/api/v1/downloads"}, {"POST", "/api/v1/auth/device/ABCD-EFGH/approve"},
		{"GET", "/api/v1/users"}, {"GET", "/api/v1/settings"}, {"POST", "/api/v1/libraries"},
	} {
		if code := guest.do(rt.method, rt.path, nil, nil); code != http.StatusUnauthorized {
			t.Errorf("guest %s %s: %d, want 401", rt.method, rt.path, code)
		}
	}
	// The guest isn't a person on the server and can't sign in.
	var users []struct{ Username string }
	c.do("GET", "/api/v1/users", nil, &users)
	if len(users) != 1 {
		t.Errorf("users = %+v", users)
	}

	// An admin can require signing in at home too.
	var set serverSettings
	if code := c.do("PUT", "/api/v1/settings", serverSettings{RequireSignInAtHome: true}, &set); code != 200 || !set.RequireSignInAtHome {
		t.Fatalf("settings: %d %+v", code, set)
	}
	if code := guest.do("GET", "/api/v1/home", nil, nil); code != http.StatusUnauthorized {
		t.Fatalf("home with sign-in required: %d", code)
	}
	guest.do("GET", "/api/v1/server", nil, &info)
	if info.HomeAccess {
		t.Fatal("home access offered with sign-in required")
	}
	c.do("GET", "/api/v1/settings", nil, &set)
	if !set.RequireSignInAtHome {
		t.Fatal("setting didn't stick")
	}
	// A bad token is still refused rather than treated as a guest.
	c.do("PUT", "/api/v1/settings", serverSettings{}, nil)
	bad := &client{t: t, base: c.base, token: "nope"}
	if code := bad.do("GET", "/api/v1/home", nil, nil); code != http.StatusUnauthorized {
		t.Fatalf("bad token at home: %d", code)
	}
}

func TestHardwareAccelerationSetting(t *testing.T) {
	c, _ := newTestServer(t)
	var login struct{ Token string }
	c.do("POST", "/api/v1/setup", credentials{"admin", "correct horse"}, &login)
	c.token = login.Token
	var set serverSettings
	c.do("GET", "/api/v1/settings", nil, &set)
	if set.HardwareAcceleration != "auto" || set.Hardware == nil || set.Hardware.Active != nil {
		t.Fatalf("defaults: %+v", set)
	}
	if code := c.do("PUT", "/api/v1/settings", map[string]any{"hardwareAcceleration": "vaapi"}, &set); code != 200 || set.HardwareAcceleration != "vaapi" {
		t.Fatalf("choose vaapi: %d %+v", code, set)
	}
	if code := c.do("PUT", "/api/v1/settings", map[string]any{"hardwareAcceleration": "gpu please"}, nil); code != http.StatusBadRequest {
		t.Fatalf("bad choice: %d", code)
	}
	// What a client got back can be sent as is.
	set.HardwareAcceleration = "off"
	if code := c.do("PUT", "/api/v1/settings", set, &set); code != 200 || set.HardwareAcceleration != "off" {
		t.Fatalf("round trip: %d %+v", code, set)
	}
}

// HDR tone mapping is on (hable) unless an admin picks another way or off.
func TestToneMappingSetting(t *testing.T) {
	c, _ := newTestServer(t)
	var login struct{ Token string }
	c.do("POST", "/api/v1/setup", credentials{"admin", "correct horse"}, &login)
	c.token = login.Token
	var set serverSettings
	c.do("GET", "/api/v1/settings", nil, &set)
	if set.ToneMapping != "hable" || set.ToneMapTools == nil {
		t.Fatalf("defaults: %+v", set)
	}
	if code := c.do("PUT", "/api/v1/settings", map[string]any{"toneMapping": "off"}, &set); code != 200 || set.ToneMapping != "off" {
		t.Fatalf("off: %d %+v", code, set)
	}
	if code := c.do("PUT", "/api/v1/settings", map[string]any{"toneMapping": "bright"}, nil); code != http.StatusBadRequest {
		t.Fatalf("bad choice: %d", code)
	}
	set.ToneMapping = "mobius"
	if code := c.do("PUT", "/api/v1/settings", set, &set); code != 200 || set.ToneMapping != "mobius" {
		t.Fatalf("round trip: %d %+v", code, set)
	}
}

func TestLibraryWatchSetting(t *testing.T) {
	c, tmp := newTestServer(t, func(s *Server) {
		s.Watcher = scan.NewWatcher(s.Scanner, s.Log)
		s.Schedule = &scan.Schedule{Scanner: s.Scanner, Default: 15 * time.Minute}
		go s.Watcher.Run(s.BackgroundCtx)
	})
	var login struct{ Token string }
	c.do("POST", "/api/v1/setup", credentials{"admin", "correct horse"}, &login)
	c.token = login.Token
	var set serverSettings
	c.do("GET", "/api/v1/settings", nil, &set)
	if set.LibraryWatch != scan.WatchAuto || set.WatchPollSeconds != 30 || set.ScanIntervalSeconds != 900 {
		t.Fatalf("defaults: %+v", set)
	}
	if code := c.do("PUT", "/api/v1/settings", map[string]any{"libraryWatch": "sometimes"}, nil); code != http.StatusBadRequest {
		t.Fatalf("bad mode: %d", code)
	}
	for _, bad := range []int{1, 2 * 3600} {
		if code := c.do("PUT", "/api/v1/settings", map[string]any{"watchPollSeconds": bad}, nil); code != http.StatusBadRequest {
			t.Fatalf("poll every %ds: %d", bad, code)
		}
	}
	if code := c.do("PUT", "/api/v1/settings", map[string]any{"watchPollSeconds": 300}, &set); code != 200 || set.WatchPollSeconds != 300 {
		t.Fatalf("poll every 5 minutes: %d %+v", code, set)
	}

	dir := filepath.Join(tmp, "movies")
	os.MkdirAll(dir, 0o755)
	c.do("POST", "/api/libraries", map[string]any{"name": "Movies", "kind": "movies", "paths": []string{dir}}, nil)
	watch := func(want string) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			var libs []libraryView
			c.do("GET", "/api/libraries", nil, &libs)
			if len(libs) == 1 && len(libs[0].Watch) == 1 && libs[0].Watch[0].Method == want {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("want %s, libraries: %+v", want, libs)
			}
		}
	}
	watch(scan.MethodEvents)
	if code := c.do("PUT", "/api/v1/settings", map[string]any{"libraryWatch": "poll"}, &set); code != 200 || set.LibraryWatch != scan.WatchPoll {
		t.Fatalf("poll: %d %+v", code, set)
	}
	watch(scan.MethodPolling)
	c.do("PUT", "/api/v1/settings", set, nil)
	c.do("PUT", "/api/v1/settings", map[string]any{"libraryWatch": "off"}, nil)
	watch(scan.MethodOff)
}

// A page from another origin, like a website open at home, gets neither the
// guest account nor home's sign-in leniency, but can read the API with a token
// (the Samsung and LG TV apps run from file:// pages). The Windows, Xbox and
// Mac apps' own origins get the guest account.
func TestCrossOriginFromHome(t *testing.T) {
	c, _ := newTestServer(t)
	var login struct{ Token string }
	c.do("POST", "/api/v1/setup", credentials{"admin", "correct horse"}, &login)

	send := func(method, path, origin, token string, headers ...string) *http.Response {
		t.Helper()
		req, _ := http.NewRequest(method, c.base+path, nil)
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		for i := 0; i+1 < len(headers); i += 2 {
			req.Header.Set(headers[i], headers[i+1])
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res
	}

	if res := send("GET", "/api/v1/home", "", ""); res.StatusCode != http.StatusOK {
		t.Fatalf("guest at home: %d", res.StatusCode)
	}
	for _, origin := range []string{"null", "https://example.com"} {
		res := send("GET", "/api/v1/home", origin, "")
		if res.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s: guest got %d", origin, res.StatusCode)
		}
		if got := res.Header.Get("Access-Control-Allow-Origin"); got != "*" {
			t.Errorf("%s: Access-Control-Allow-Origin %q", origin, got)
		}
		if res := send("GET", "/api/v1/home", origin, login.Token); res.StatusCode != http.StatusOK {
			t.Errorf("%s with a token: %d", origin, res.StatusCode)
		}
	}

	res := send("OPTIONS", "/api/v1/auth/device", "null", "", "Access-Control-Request-Method", "POST", "Access-Control-Request-Headers", "authorization,content-type", "Access-Control-Request-Private-Network", "true")
	if res.StatusCode != http.StatusNoContent || res.Header.Get("Access-Control-Allow-Headers") != "authorization,content-type" || res.Header.Get("Access-Control-Allow-Private-Network") != "true" {
		t.Errorf("preflight: %d %v", res.StatusCode, res.Header)
	}

	// The server's own pages are no other origin.
	if res := send("GET", "/api/v1/home", c.base, ""); res.StatusCode != http.StatusOK || res.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("same origin: %d %v", res.StatusCode, res.Header)
	}

	// The Windows, Xbox and Mac apps are at home like the Apple TV, from
	// origins no website can have; they still read answers through CORS.
	for _, origin := range []string{"http://app.matinee.example", "https://app.matinee.example", "matinee-app://app"} {
		res := send("GET", "/api/v1/home", origin, "")
		if res.StatusCode != http.StatusOK || res.Header.Get("Access-Control-Allow-Origin") != "*" {
			t.Errorf("%s: guest got %d %v", origin, res.StatusCode, res.Header)
		}
	}
	// A look-alike isn't one of them.
	for _, origin := range []string{"https://app.matinee.example.com", "http://app.matinee.example:8080", "matinee-app://app.evil"} {
		if res := send("GET", "/api/v1/home", origin, ""); res.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s: guest got %d", origin, res.StatusCode)
		}
	}
}

func TestScanScheduleAndTimeZoneSettings(t *testing.T) {
	c, _ := newTestServer(t, func(s *Server) {
		s.Schedule = &scan.Schedule{Scanner: s.Scanner, Default: 15 * time.Minute}
		go s.Schedule.Run(s.BackgroundCtx)
	})
	var login struct{ Token string }
	c.do("POST", "/api/v1/setup", credentials{"admin", "correct horse"}, &login)
	c.token = login.Token
	var set serverSettings
	c.do("GET", "/api/v1/settings", nil, &set)
	if set.ScanIntervalSeconds != 900 || set.TimeZone != "" {
		t.Fatalf("defaults: %+v", set)
	}
	for _, bad := range []map[string]any{{"scanIntervalSeconds": 60}, {"scanIntervalSeconds": 30 * 24 * 3600}, {"timeZone": "Mars/Olympus_Mons"}} {
		if code := c.do("PUT", "/api/v1/settings", bad, nil); code != http.StatusBadRequest {
			t.Errorf("%v: %d", bad, code)
		}
	}
	if code := c.do("PUT", "/api/v1/settings", map[string]any{"scanIntervalSeconds": 6 * 3600, "timeZone": "America/Juneau"}, &set); code != 200 ||
		set.ScanIntervalSeconds != 6*3600 || set.TimeZone != "America/Juneau" {
		t.Fatalf("set: %d %+v", code, set)
	}
	// The server switches when it next starts.
	if set.TimeZoneInUse != tz.System() {
		t.Errorf("in use: %q", set.TimeZoneInUse)
	}
	// What a client got back can be sent back as it is.
	if code := c.do("PUT", "/api/v1/settings", set, &set); code != 200 || set.ScanIntervalSeconds != 6*3600 {
		t.Fatalf("round trip: %d %+v", code, set)
	}
	set = serverSettings{} // absent fields stay as they were otherwise
	if code := c.do("PUT", "/api/v1/settings", map[string]any{"scanIntervalSeconds": 0, "timeZone": ""}, &set); code != 200 ||
		set.ScanIntervalSeconds != 0 || set.NextScan != 0 || set.TimeZone != "" {
		t.Fatalf("off: %d %+v", code, set)
	}
}

func TestStopScanRoute(t *testing.T) {
	c, tmp := newTestServer(t)
	var login struct{ Token string }
	c.do("POST", "/api/v1/setup", credentials{"admin", "correct horse"}, &login)
	c.token = login.Token
	dir := filepath.Join(tmp, "movies")
	os.MkdirAll(dir, 0o755)
	var lib libraryView
	c.do("POST", "/api/libraries", map[string]any{"name": "Movies", "kind": "movies", "paths": []string{dir}}, &lib)
	for deadline := time.Now().Add(5 * time.Second); c.srv.Scanner.Running(lib.ID); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the new library's scan didn't finish")
		}
	}
	if code := c.do("DELETE", "/api/v1/libraries/"+itoa(lib.ID)+"/scan", nil, nil); code != http.StatusConflict {
		t.Fatalf("stopping an idle library: %d", code)
	}
}

func TestLibraryFoldersOnlyForAdmins(t *testing.T) {
	admin, tmp := newTestServer(t)
	var login struct{ Token string }
	admin.do("POST", "/api/v1/setup", credentials{"admin", "correct horse"}, &login)
	admin.token = login.Token
	dir := filepath.Join(tmp, "movies")
	os.MkdirAll(dir, 0o755)
	admin.do("POST", "/api/libraries", map[string]any{"name": "Movies", "kind": "movies", "paths": []string{dir}}, nil)
	admin.do("POST", "/api/v1/users", map[string]any{"username": "ellen", "password": "password123"}, nil)
	ellen := &client{t: t, base: admin.base}
	admin.do("POST", "/api/v1/auth/login", credentials{"ellen", "password123"}, &login)
	ellen.token = login.Token

	var libs []map[string]any
	admin.do("GET", "/api/libraries", nil, &libs)
	if len(libs) != 1 || len(libs[0]["paths"].([]any)) != 1 {
		t.Fatalf("admin: %+v", libs)
	}
	libs = nil
	if code := ellen.do("GET", "/api/libraries", nil, &libs); code != 200 || len(libs) != 1 {
		t.Fatalf("ellen: %d %+v", code, libs)
	}
	if p, w := libs[0]["paths"].([]any), libs[0]["watch"].([]any); len(p) != 0 || len(w) != 0 || libs[0]["skipped"] != nil {
		t.Fatalf("ellen sees folders: %+v", libs[0])
	}
}
