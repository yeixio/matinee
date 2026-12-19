package metadata

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yeixio/matinee/internal/store"
	"github.com/yeixio/matinee/internal/store/storetest"
)

// fakeOMDb answers like omdbapi.com for key "good" and a few titles; after
// limit lookups it says the day's lookups are used up.
func fakeOMDb(t *testing.T, limit int32) (*httptest.Server, *atomic.Int32) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("apikey") != "good" {
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `{"Response":"False","Error":"Invalid API key!"}`)
			return
		}
		if n.Add(1) > limit {
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `{"Response":"False","Error":"Request limit reached!"}`)
			return
		}
		switch r.URL.Query().Get("i") {
		case "tt0113277": // Heat: everything
			fmt.Fprint(w, `{"Title":"Heat","imdbRating":"8.3","imdbVotes":"756,123","Metascore":"76","Response":"True",
				"Ratings":[{"Source":"Internet Movie Database","Value":"8.3/10"},{"Source":"Rotten Tomatoes","Value":"88%"},{"Source":"Metacritic","Value":"76/100"}]}`)
		case "tt0903747": // a show: IMDb only
			fmt.Fprint(w, `{"Title":"Breaking Bad","imdbRating":"9.5","imdbVotes":"2,300,000","Metascore":"N/A","Response":"True",
				"Ratings":[{"Source":"Internet Movie Database","Value":"9.5/10"}]}`)
		case "tt0000001": // a film critics panned to nothing
			fmt.Fprint(w, `{"imdbRating":"N/A","imdbVotes":"N/A","Metascore":"N/A","Response":"True","Ratings":[{"Source":"Rotten Tomatoes","Value":"0%"}]}`)
		default:
			fmt.Fprint(w, `{"Response":"False","Error":"Incorrect IMDb ID."}`)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &n
}

func testOMDb(url, key string) *OMDb {
	o := NewOMDb(func(context.Context) (string, error) { return key, nil })
	o.Base = url + "/"
	return o
}

func TestOMDbScores(t *testing.T) {
	srv, _ := fakeOMDb(t, 100)
	ctx := context.Background()
	o := testOMDb(srv.URL, "good")

	sc, err := o.Scores(ctx, "tt0113277")
	if err != nil || sc.IMDb != 8.3 || sc.IMDbVotes != 756123 || sc.RottenTomatoes == nil || *sc.RottenTomatoes != 88 || sc.Metacritic == nil || *sc.Metacritic != 76 {
		t.Fatalf("Heat: %+v %v", sc, err)
	}
	sc, err = o.Scores(ctx, "tt0903747")
	if err != nil || sc.IMDb != 9.5 || sc.RottenTomatoes != nil || sc.Metacritic != nil {
		t.Fatalf("show: %+v %v", sc, err)
	}
	// 0% is a score, not none.
	sc, err = o.Scores(ctx, "tt0000001")
	if err != nil || sc.IMDb != 0 || sc.RottenTomatoes == nil || *sc.RottenTomatoes != 0 || sc.Empty() {
		t.Fatalf("panned: %+v %v", sc, err)
	}
	if sc, err := o.Scores(ctx, "tt9999999"); err != nil || !sc.Empty() {
		t.Fatalf("unknown id: %+v %v", sc, err)
	}
	if _, err := testOMDb(srv.URL, "bad").Scores(ctx, "tt0113277"); err != ErrOMDbBadKey {
		t.Fatalf("bad key: %v", err)
	}
	if _, err := testOMDb(srv.URL, "").Scores(ctx, "tt0113277"); err != ErrNoKey {
		t.Fatalf("no key: %v", err)
	}
	limited, _ := fakeOMDb(t, 0)
	if _, err := testOMDb(limited.URL, "good").Scores(ctx, "tt0113277"); err != ErrOMDbLimit {
		t.Fatalf("limit: %v", err)
	}
}

func TestFetchScores(t *testing.T) {
	ctx := context.Background()
	st := storetest.Open(t)
	lib, _ := st.CreateLibrary(ctx, "Movies", "movies", []string{"/m"})
	add := func(title, imdb, released string) int64 {
		id, err := st.UpsertFile(ctx, store.Item{LibraryID: lib.ID, Kind: "movie", Title: title, Path: "/m/" + title + ".mkv"})
		if err != nil {
			t.Fatal(err)
		}
		if err := st.ApplyDetails(ctx, id, store.DetailsUpdate{Details: store.Details{IMDbID: imdb, ReleaseDate: released}}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	heat := add("Heat", "tt0113277", "1995-12-15")
	unknown := add("Unknown", "tt9999999", "1990-01-01")
	noID := add("No id", "", "1990-01-01")
	third := add("Panned", "tt0000001", "1990-01-01")

	// The key has two lookups left today: the third waits for a later scan.
	srv, calls := fakeOMDb(t, 2)
	f := &Fetcher{Store: st, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Scores: testOMDb(srv.URL, "good")}
	f.FetchScores(ctx, lib)
	if sc, _ := st.ItemScores(ctx, heat); sc == nil || sc.IMDb != 8.3 || *sc.RottenTomatoes != 88 || *sc.Metacritic != 76 {
		t.Fatalf("Heat: %+v", sc)
	}
	if sc, _ := st.ItemScores(ctx, unknown); sc != nil {
		t.Fatalf("unknown: %+v", sc)
	}
	if sc, _ := st.ItemScores(ctx, third); sc != nil {
		t.Fatalf("past the limit: %+v", sc)
	}
	if sc, _ := st.ItemScores(ctx, noID); sc != nil {
		t.Fatalf("no id: %+v", sc)
	}

	// Tomorrow: only the one left is looked up; the others aren't due.
	calls.Store(0)
	f.FetchScores(ctx, lib)
	if sc, _ := st.ItemScores(ctx, third); sc == nil || *sc.RottenTomatoes != 0 {
		t.Fatalf("panned: %+v", sc)
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("second scan looked up %d, want 1", n)
	}

	// Without a key nothing is asked.
	calls.Store(0)
	f.Scores = testOMDb(srv.URL, "")
	st.SetScores(ctx, heat, "tt0000000", store.Scores{}) // matched again to another film
	f.FetchScores(ctx, lib)
	if n := calls.Load(); n != 0 {
		t.Fatalf("no key: %d lookups", n)
	}
}

func TestScoresDue(t *testing.T) {
	now := time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) int64 { return now.Add(-d).Unix() }
	day := 24 * time.Hour
	for _, c := range []struct {
		name string
		t    store.ScoreTitle
		want bool
	}{
		{"never", store.ScoreTitle{IMDbID: "tt1", Released: "1995-12-15"}, true},
		{"other film now", store.ScoreTitle{IMDbID: "tt1", Same: "tt2", LookedAt: ago(day), Released: "1995-12-15"}, true},
		{"old film, a month ago", store.ScoreTitle{IMDbID: "tt1", Same: "tt1", LookedAt: ago(30 * day), Released: "1995-12-15"}, false},
		{"old film, a year ago", store.ScoreTitle{IMDbID: "tt1", Same: "tt1", LookedAt: ago(365 * day), Released: "1995-12-15"}, true},
		{"new film, a week ago", store.ScoreTitle{IMDbID: "tt1", Same: "tt1", LookedAt: ago(7 * day), Released: "2026-11-01"}, false},
		{"new film, a month ago", store.ScoreTitle{IMDbID: "tt1", Same: "tt1", LookedAt: ago(30 * day), Released: "2026-11-01"}, true},
		{"no date, a month ago", store.ScoreTitle{IMDbID: "tt1", Same: "tt1", LookedAt: ago(30 * day)}, true},
	} {
		if got := scoresDue(c.t, now); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
