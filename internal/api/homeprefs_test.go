package api

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"testing"

	"github.com/yeixio/matinee/internal/store"
	"github.com/yeixio/matinee/internal/store/storetest"
)

// Hide watched in Recently added is each person's own, follows them, and
// changes what Home and the row's page show.
func TestHideWatchedInRecentlyAdded(t *testing.T) {
	db := storetest.Open(t)
	srv := &Server{Store: db, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	c := &client{t: t, base: ts.URL}
	var login struct {
		Token string
		User  store.User
	}
	c.do("POST", "/api/v1/setup", credentials{"admin", "correct horse"}, &login)
	c.token = login.Token

	ctx := context.Background()
	lib, _ := db.CreateLibrary(ctx, "Movies", "movies", []string{"/m"})
	seen, _ := db.UpsertFile(ctx, store.Item{LibraryID: lib.ID, Kind: "movie", Title: "Seen", Path: "/m/Seen.mkv"})
	db.UpsertFile(ctx, store.Item{LibraryID: lib.ID, Kind: "movie", Title: "New", Path: "/m/New.mkv"})
	if code := c.do("PUT", "/api/v1/items/"+itoa(seen)+"/watched", map[string]bool{"played": true}, nil); code != 200 && code != 204 {
		t.Fatalf("mark watched: %d", code)
	}

	var p homePrefs
	if code := c.do("GET", "/api/v1/me/home", nil, &p); code != 200 || p.HideWatchedRecent {
		t.Fatalf("default: %d %+v", code, p)
	}
	count := func() (home, row, movies int) {
		var h struct {
			RecentlyAdded     []store.Item
			RecentlyAddedRows []HomeRow
		}
		c.do("GET", "/api/v1/home", nil, &h)
		var r HomeRow
		c.do("GET", "/api/v1/rows/recentlyAdded", nil, &r)
		var m HomeRow
		c.do("GET", "/api/v1/rows/recentlyAdded:movie", nil, &m)
		return len(h.RecentlyAdded), len(r.Items), len(m.Items)
	}
	if h, r, m := count(); h != 2 || r != 2 || m != 2 {
		t.Fatalf("off: home %d, row %d, movies %d", h, r, m)
	}
	if code := c.do("PUT", "/api/v1/me/home", map[string]any{"hideWatchedRecent": true}, &p); code != 200 || !p.HideWatchedRecent {
		t.Fatalf("turn on: %d %+v", code, p)
	}
	if h, r, m := count(); h != 1 || r != 1 || m != 1 {
		t.Fatalf("on: home %d, row %d, movies %d", h, r, m)
	}
	c.do("POST", "/api/v1/me/settings/reset", nil, nil)
	if c.do("GET", "/api/v1/me/home", nil, &p); p.HideWatchedRecent {
		t.Fatal("reset kept it")
	}
}
