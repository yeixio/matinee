package api

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/yeixio/matinee/internal/metadata"
	"github.com/yeixio/matinee/internal/store"
)

func TestScores(t *testing.T) {
	omdb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("apikey") {
		case "good-key-1234":
			fmt.Fprint(w, `{"Response":"True","imdbRating":"9.3","imdbVotes":"3,000,000","Metascore":"82","Ratings":[{"Source":"Rotten Tomatoes","Value":"89%"}]}`)
		case "used-up-5678":
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `{"Response":"False","Error":"Request limit reached!"}`)
		default:
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `{"Response":"False","Error":"Invalid API key!"}`)
		}
	}))
	t.Cleanup(omdb.Close)
	var saved atomic.Int32
	c, _, st := newTestServerStore(t, func(s *Server) {
		s.OMDb = metadata.NewOMDb(func(context.Context) (string, error) { return "", nil })
		s.OMDb.Base = omdb.URL + "/"
		s.OMDbFallback = "env-key-abcd"
		s.OnOMDbKey = func() { saved.Add(1) }
	})
	var login struct{ Token string }
	c.do("POST", "/api/setup", credentials{"admin", "correct horse"}, &login)
	c.token = login.Token

	// The environment's key until an admin saves one.
	var v omdbView
	if c.do("GET", "/api/integrations/omdb", nil, &v); !v.Connected || v.Source != TMDBKeyFromEnvironment || v.Hint != "abcd" {
		t.Fatalf("from the environment: %+v", v)
	}
	if code := c.do("PUT", "/api/integrations/omdb", map[string]string{"key": "nope-nope"}, nil); code != http.StatusBadRequest {
		t.Fatalf("bad key: %d", code)
	}
	if code := c.do("PUT", "/api/integrations/omdb", map[string]string{"key": "good-key-1234"}, &v); code != 200 || v.Source != TMDBKeyFromSettings || v.Hint != "1234" {
		t.Fatalf("good key: %d %+v", code, v)
	}
	// A key used up for today is still a good key.
	if code := c.do("PUT", "/api/integrations/omdb", map[string]string{"key": "used-up-5678"}, &v); code != 200 || v.Hint != "5678" {
		t.Fatalf("used-up key: %d %+v", code, v)
	}
	if saved.Load() != 2 {
		t.Fatalf("OnOMDbKey ran %d times", saved.Load())
	}
	if key, _ := OMDbKey(context.Background(), st, "env-key-abcd"); key != "used-up-5678" {
		t.Fatalf("key in use: %q", key)
	}
	if code := c.do("DELETE", "/api/integrations/omdb", nil, &v); code != 200 || v.Source != TMDBKeyFromEnvironment {
		t.Fatalf("remove: %d %+v", code, v)
	}

	// A title page carries the scores a scan found.
	ctx := context.Background()
	lib, _ := st.CreateLibrary(ctx, "Movies", "movies", []string{"/m"})
	id, _ := st.UpsertFile(ctx, store.Item{LibraryID: lib.ID, Kind: "movie", Title: "Heat", Path: "/m/Heat.mkv"})
	st.ApplyDetails(ctx, id, store.DetailsUpdate{Details: store.Details{IMDbID: "tt0113277"}})
	var item itemView
	if c.do("GET", "/api/items/"+itoa(id), nil, &item); item.Scores != nil {
		t.Fatalf("before a lookup: %+v", item.Scores)
	}
	rt := 88
	st.SetScores(ctx, id, "tt0113277", store.Scores{IMDb: 8.3, IMDbVotes: 756123, RottenTomatoes: &rt})
	if c.do("GET", "/api/items/"+itoa(id), nil, &item); item.Scores == nil || item.Scores.IMDb != 8.3 || *item.Scores.RottenTomatoes != 88 || item.Scores.Metacritic != nil {
		t.Fatalf("after a lookup: %+v", item.Scores)
	}
}
