package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/yeixio/matinee/internal/trakt"
	"github.com/yeixio/matinee/internal/traktsync"
)

func TestTraktSettings(t *testing.T) {
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("trakt-api-key") != "good-client-id" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		switch r.URL.Path {
		case "/oauth/device/code":
			json.NewEncoder(w).Encode(map[string]any{"device_code": "dev", "user_code": "CODE1234", "verification_url": "https://trakt.tv/activate", "expires_in": 600, "interval": 5})
		case "/oauth/device/token":
			w.WriteHeader(http.StatusBadRequest) // not entered yet
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(fake.Close)
	c, _, st := newTestServerStore(t, func(s *Server) {
		s.TraktFallback = trakt.App{ClientID: "env-client-wxyz", ClientSecret: "env-secret"}
		s.Trakt = traktsync.New(s.Store, func(ctx context.Context) (trakt.App, error) { return TraktApp(ctx, s.Store, s.TraktFallback) },
			slog.New(slog.NewTextHandler(io.Discard, nil)))
		s.Trakt.Base = fake.URL
	})
	var login struct{ Token string }
	c.do("POST", "/api/setup", credentials{"admin", "correct horse"}, &login)
	c.token = login.Token

	// The environment's app until an admin saves one.
	var v traktAppView
	if c.do("GET", "/api/integrations/trakt", nil, &v); !v.Connected || v.Source != TMDBKeyFromEnvironment || v.Hint != "wxyz" {
		t.Fatalf("from the environment: %+v", v)
	}
	if code := c.do("PUT", "/api/integrations/trakt", map[string]string{"clientId": "bad-client-id", "clientSecret": "s"}, nil); code != http.StatusBadRequest {
		t.Fatalf("bad client id: %d", code)
	}
	if code := c.do("PUT", "/api/integrations/trakt", map[string]string{"clientId": "good-client-id"}, nil); code != http.StatusBadRequest {
		t.Fatalf("no secret: %d", code)
	}
	if code := c.do("PUT", "/api/integrations/trakt", map[string]string{"clientId": " good-client-id ", "clientSecret": "secret"}, &v); code != 200 || v.Source != TMDBKeyFromSettings || v.Hint != "t-id" {
		t.Fatalf("good app: %d %+v", code, v)
	}
	if app, _ := TraktApp(context.Background(), st, trakt.App{}); app.ClientID != "good-client-id" || app.ClientSecret != "secret" {
		t.Fatalf("app in use: %+v", app)
	}

	// Each person connects their own account with a code.
	var me myTraktView
	if c.do("GET", "/api/me/trakt", nil, &me); !me.Available || me.Connected || me.SignIn != nil {
		t.Fatalf("before connecting: %+v", me)
	}
	if code := c.do("POST", "/api/me/trakt/sign-in", nil, &me); code != 200 || me.SignIn == nil || me.SignIn.UserCode != "CODE1234" || me.SignIn.State != "waiting" ||
		time.Until(me.SignIn.ExpiresAt) < 9*time.Minute {
		t.Fatalf("sign-in: %d %+v", code, me.SignIn)
	}
	if me = (myTraktView{}); c.do("DELETE", "/api/me/trakt/sign-in", nil, &me) != 200 || me.SignIn != nil {
		t.Fatalf("after cancelling: %+v", me.SignIn)
	}
	if code := c.do("PUT", "/api/me/trakt", map[string]bool{"importHistory": false}, nil); code != http.StatusNotFound {
		t.Fatalf("options before connecting: %d", code)
	}

	// Once someone has connected, they can change what's synced.
	if err := st.ConnectTrakt(context.Background(), 1, "mike", "a", "r", time.Now().Add(24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if code := c.do("PUT", "/api/me/trakt", map[string]bool{"syncWatchList": false}, &me); code != 200 || !me.Connected || me.Username != "mike" ||
		!me.ImportHistory || me.SyncWatchList {
		t.Fatalf("options: %d %+v", code, me)
	}
	if c.do("GET", "/api/integrations/trakt", nil, &v); v.People != 1 {
		t.Fatalf("people connected: %+v", v)
	}
	if code := c.do("POST", "/api/me/trakt/sync", nil, nil); code != http.StatusAccepted {
		t.Fatalf("sync now: %d", code)
	}
	if me = (myTraktView{}); c.do("DELETE", "/api/me/trakt", nil, &me) != 200 || me.Connected {
		t.Fatalf("after disconnecting: %+v", me)
	}

	// Removing the saved app goes back to the environment's.
	if code := c.do("DELETE", "/api/integrations/trakt", nil, &v); code != 200 || v.Source != TMDBKeyFromEnvironment {
		t.Fatalf("remove: %d %+v", code, v)
	}
}
