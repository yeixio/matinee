package traktsync

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yeixio/matinee/internal/store"
	"github.com/yeixio/matinee/internal/store/storetest"
	"github.com/yeixio/matinee/internal/trakt"
)

// fakeTrakt is a Trakt account in memory, behind Trakt's API.
type fakeTrakt struct {
	mu        sync.Mutex
	watched   map[string]time.Time // title key (as store.TraktKey) to last play
	plays     map[string]int
	ratings   map[string]store.TraktMark
	listed    map[string]time.Time
	activity  time.Time // bumped on every change
	posts     []string  // paths of POSTs, in order
	scrobbled []string  // action key progress
	tokens    int       // refreshes so far
	codeTries int       // checks of the sign-in code
	full      bool      // the watch list takes no more
	srv       *httptest.Server
}

func newFake(t *testing.T) *fakeTrakt {
	f := &fakeTrakt{watched: map[string]time.Time{}, plays: map[string]int{}, ratings: map[string]store.TraktMark{},
		listed: map[string]time.Time{}, activity: time.Unix(1000, 0)}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeTrakt) touch() { f.activity = f.activity.Add(time.Second) }

type entryJSON struct {
	IDs       trakt.IDs  `json:"ids"`
	WatchedAt *time.Time `json:"watched_at"`
	Rating    int        `json:"rating"`
	RatedAt   *time.Time `json:"rated_at"`
	Seasons   []struct {
		Number   int        `json:"number"`
		Rating   int        `json:"rating"`
		RatedAt  *time.Time `json:"rated_at"`
		Episodes []struct {
			Number    int        `json:"number"`
			WatchedAt *time.Time `json:"watched_at"`
			Rating    int        `json:"rating"`
			RatedAt   *time.Time `json:"rated_at"`
		} `json:"episodes"`
	} `json:"seasons"`
}

// each calls fn for every title in a changes body, with its key.
func each(body []byte, fn func(key string, watched *time.Time, rating int, ratedAt *time.Time)) {
	var ch struct {
		Movies []entryJSON `json:"movies"`
		Shows  []entryJSON `json:"shows"`
	}
	json.Unmarshal(body, &ch)
	for _, m := range ch.Movies {
		fn(store.TraktKey("movie", m.IDs.TMDB, 0, 0), m.WatchedAt, m.Rating, m.RatedAt)
	}
	for _, s := range ch.Shows {
		if len(s.Seasons) == 0 {
			fn(store.TraktKey("show", s.IDs.TMDB, 0, 0), s.WatchedAt, s.Rating, s.RatedAt)
		}
		for _, se := range s.Seasons {
			if len(se.Episodes) == 0 {
				fn(store.TraktKey("season", s.IDs.TMDB, se.Number, 0), nil, se.Rating, se.RatedAt)
			}
			for _, e := range se.Episodes {
				fn(store.TraktKey("episode", s.IDs.TMDB, se.Number, e.Number), e.WatchedAt, e.Rating, e.RatedAt)
			}
		}
	}
}

func (f *fakeTrakt) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Header.Get("trakt-api-key") != "id-1234" || r.Header.Get("trakt-api-version") != "2" || r.Header.Get("User-Agent") == "" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	body, _ := io.ReadAll(r.Body)
	path := r.URL.Path
	if r.Method == http.MethodPost {
		f.posts = append(f.posts, path)
	}
	if !strings.HasPrefix(path, "/oauth/") && r.Header.Get("Authorization") != "Bearer access-"+fmt.Sprint(f.tokens) {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	out := func(v any) { json.NewEncoder(w).Encode(v) }
	ids := func(k string) (string, map[string]any, int, int) {
		p, _ := parse(k)
		return p.kind, map[string]any{"ids": map[string]int64{"tmdb": p.tmdb}}, p.season, p.episode
	}
	switch {
	case path == "/oauth/device/code":
		out(map[string]any{"device_code": "dev", "user_code": "ABCD1234", "verification_url": "https://trakt.tv/activate", "expires_in": 600, "interval": 0})
	case path == "/oauth/device/token":
		var in map[string]string
		json.Unmarshal(body, &in)
		if in["client_secret"] != "secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if f.codeTries++; f.codeTries < 2 {
			w.WriteHeader(http.StatusBadRequest) // not entered yet
			return
		}
		out(map[string]any{"access_token": "access-0", "refresh_token": "refresh-0", "expires_in": 86400, "created_at": time.Now().Unix()})
	case path == "/oauth/token":
		var in map[string]string
		json.Unmarshal(body, &in)
		if in["refresh_token"] != "refresh-"+fmt.Sprint(f.tokens) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		f.tokens++
		out(map[string]any{"access_token": "access-" + fmt.Sprint(f.tokens), "refresh_token": "refresh-" + fmt.Sprint(f.tokens), "expires_in": 86400, "created_at": time.Now().Unix()})
	case path == "/oauth/revoke":
	case path == "/users/settings":
		out(map[string]any{"user": map[string]any{"username": "mike", "ids": map[string]string{"slug": "mike"}}})
	case path == "/sync/last_activities":
		a := f.activity.UTC().Format(time.RFC3339)
		out(map[string]any{"all": a,
			"movies":   map[string]string{"watched_at": a, "rated_at": a, "watchlisted_at": a},
			"episodes": map[string]string{"watched_at": a, "rated_at": a},
			"shows":    map[string]string{"rated_at": a, "watchlisted_at": a},
			"seasons":  map[string]string{"rated_at": a}})
	case path == "/sync/watched/movies":
		var list []map[string]any
		for k, at := range f.watched {
			if kind, v, _, _ := ids(k); kind == "movie" {
				list = append(list, map[string]any{"plays": f.plays[k], "last_watched_at": at, "movie": v})
			}
		}
		out(list)
	case path == "/sync/watched/shows":
		shows := map[string]map[int][]map[string]any{}
		for k, at := range f.watched {
			if kind, _, s, e := ids(k); kind == "episode" {
				p, _ := parse(k)
				sk := fmt.Sprint(p.tmdb)
				if shows[sk] == nil {
					shows[sk] = map[int][]map[string]any{}
				}
				shows[sk][s] = append(shows[sk][s], map[string]any{"number": e, "plays": f.plays[k], "last_watched_at": at})
			}
		}
		var list []map[string]any
		for sk, seasons := range shows {
			var ss []map[string]any
			for n, eps := range seasons {
				ss = append(ss, map[string]any{"number": n, "episodes": eps})
			}
			var id int64
			fmt.Sscan(sk, &id)
			list = append(list, map[string]any{"show": map[string]any{"ids": map[string]int64{"tmdb": id}}, "seasons": ss})
		}
		out(list)
	case path == "/sync/ratings" && r.Method == http.MethodPost:
		f.rate(body)
	case path == "/sync/ratings":
		var list []map[string]any
		for k, m := range f.ratings {
			kind, v, s, e := ids(k)
			row := map[string]any{"rating": m.Value, "rated_at": time.Unix(m.At, 0).UTC(), "type": kind}
			switch kind {
			case "movie":
				row["movie"] = v
			case "show":
				row["show"] = v
			case "season":
				row["show"], row["season"] = v, map[string]int{"number": s}
			case "episode":
				row["show"], row["episode"] = v, map[string]int{"season": s, "number": e}
			}
			list = append(list, row)
		}
		out(list)
	case strings.HasPrefix(path, "/sync/watchlist/movies"), strings.HasPrefix(path, "/sync/watchlist/shows"):
		want := "movie"
		if strings.Contains(path, "shows") {
			want = "show"
		}
		var list []map[string]any
		for k, at := range f.listed {
			if kind, v, _, _ := ids(k); kind == want {
				list = append(list, map[string]any{"listed_at": at, "type": kind, kind: v})
			}
		}
		w.Header().Set("X-Pagination-Page-Count", "1")
		out(list)
	case path == "/sync/history":
		each(body, func(k string, at *time.Time, _ int, _ *time.Time) {
			f.plays[k]++
			if at != nil && at.After(f.watched[k]) {
				f.watched[k] = *at
			}
		})
		f.touch()
	case path == "/sync/ratings/remove":
		each(body, func(k string, _ *time.Time, _ int, _ *time.Time) { delete(f.ratings, k) })
		f.touch()
	case path == "/sync/watchlist" && r.Method == http.MethodPost:
		if f.full {
			w.WriteHeader(420)
			return
		}
		each(body, func(k string, _ *time.Time, _ int, _ *time.Time) { f.listed[k] = time.Now() })
		f.touch()
	case path == "/sync/watchlist/remove":
		each(body, func(k string, _ *time.Time, _ int, _ *time.Time) { delete(f.listed, k) })
		f.touch()
	case strings.HasPrefix(path, "/scrobble/"):
		var in struct {
			Movie    *entryJSON `json:"movie"`
			Show     *entryJSON `json:"show"`
			Episode  *struct{ Season, Number int }
			Progress float64 `json:"progress"`
		}
		json.Unmarshal(body, &in)
		k := ""
		if in.Movie != nil {
			k = store.TraktKey("movie", in.Movie.IDs.TMDB, 0, 0)
		} else {
			k = store.TraktKey("episode", in.Show.IDs.TMDB, in.Episode.Season, in.Episode.Number)
		}
		action := strings.TrimPrefix(path, "/scrobble/")
		f.scrobbled = append(f.scrobbled, fmt.Sprintf("%s %s %.0f", action, k, in.Progress))
		if action == "stop" && in.Progress >= 80 {
			f.plays[k]++
			f.watched[k] = time.Now()
			f.touch()
		}
		w.WriteHeader(http.StatusCreated)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

// rate saves the ratings in a body.
func (f *fakeTrakt) rate(body []byte) {
	each(body, func(k string, _ *time.Time, rating int, at *time.Time) {
		if rating > 0 {
			m := store.TraktMark{Value: rating, At: time.Now().Unix()}
			if at != nil {
				m.At = at.Unix()
			}
			f.ratings[k] = m
		}
	})
	f.touch()
}

type library struct {
	st                    *store.Store
	user                  int64
	heat, alien, show, s1 int64
	e1, e2                int64
	syncer                *Syncer
	fake                  *fakeTrakt
}

func setUp(t *testing.T) *library {
	t.Helper()
	ctx := context.Background()
	st := storetest.Open(t)
	u, err := st.CreateUser(ctx, "mike", "x", true)
	if err != nil {
		t.Fatal(err)
	}
	movies, _ := st.CreateLibrary(ctx, "Movies", "movies", []string{"/m"})
	shows, _ := st.CreateLibrary(ctx, "TV", "tv", []string{"/s"})
	l := &library{st: st, user: u.ID}
	movie := func(title string, tmdb int64) int64 {
		dur := int64(100 * 60000)
		id, err := st.UpsertFile(ctx, store.Item{LibraryID: movies.ID, Kind: "movie", Title: title, Path: "/m/" + title + ".mkv", DurationMs: &dur})
		if err != nil {
			t.Fatal(err)
		}
		st.ApplyMetadata(ctx, id, &store.Metadata{TMDBID: tmdb})
		return id
	}
	l.heat, l.alien = movie("Heat", 949), movie("Alien", 348)
	movie("Home Video", 0) // not on TMDB: left out
	l.show, _ = st.EnsureContainer(ctx, shows.ID, nil, "show", "Breaking Bad", nil, nil)
	st.ApplyMetadata(ctx, l.show, &store.Metadata{TMDBID: 1396})
	one := 1
	l.s1, _ = st.EnsureContainer(ctx, shows.ID, &l.show, "season", "Season 1", &one, nil)
	for e := 1; e <= 2; e++ {
		dur := int64(47 * 60000)
		id, err := st.UpsertFile(ctx, store.Item{LibraryID: shows.ID, ParentID: &l.s1, Kind: "episode", Title: "Episode", IndexNumber: &e,
			Path: fmt.Sprintf("/s/bb/S01E%02d.mkv", e), DurationMs: &dur})
		if err != nil {
			t.Fatal(err)
		}
		if e == 1 {
			l.e1 = id
		} else {
			l.e2 = id
		}
	}
	l.fake = newFake(t)
	l.syncer = New(st, func(context.Context) (trakt.App, error) {
		return trakt.App{ClientID: "id-1234", ClientSecret: "secret"}, nil
	},
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	l.syncer.Base, l.syncer.Wait, l.syncer.poll = l.fake.srv.URL, 0, 10*time.Millisecond
	return l
}

// connect signs the person in, the way Settings does.
func (l *library) connect(t *testing.T) {
	t.Helper()
	si, err := l.syncer.StartSignIn(context.Background(), l.user)
	if err != nil || si.UserCode != "ABCD1234" {
		t.Fatalf("start: %+v %v", si, err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		if si, _ := l.syncer.SignInState(l.user); si.State == "connected" {
			break
		} else if si.State != "waiting" || time.Now().After(deadline) {
			t.Fatalf("sign-in: %+v", si)
		}
		time.Sleep(20 * time.Millisecond)
	}
	a, err := l.st.TraktAccount(context.Background(), l.user)
	if err != nil || a.Username != "mike" || a.AccessToken != "access-0" || !a.ImportHistory || !a.SyncWatchList {
		t.Fatalf("account: %+v %v", a, err)
	}
}

func (l *library) sync(t *testing.T) {
	t.Helper()
	if err := l.syncer.Sync(context.Background(), l.user); err != nil {
		t.Fatalf("sync: %v", err)
	}
}

func (l *library) item(t *testing.T, id int64) store.Item {
	t.Helper()
	it, err := l.st.Item(context.Background(), l.user, id)
	if err != nil {
		t.Fatal(err)
	}
	return it
}

func rated(it store.Item) int {
	if it.MyRating == nil {
		return 0
	}
	return *it.MyRating
}

func TestSync(t *testing.T) {
	l := setUp(t)
	ctx := context.Background()
	f := l.fake
	// Before connecting: Heat watched and rated here, Alien on the list.
	l.st.SetProgress(ctx, l.user, l.heat, 0, true)
	l.st.MergeRating(ctx, l.user, l.heat, 8, time.Now().Add(-time.Hour).Unix())
	l.st.AddToWatchList(ctx, l.user, l.alien)
	// On Trakt: the first episode watched last week, the show rated 10,
	// and a movie that isn't in the library.
	lastWeek := time.Now().Add(-7 * 24 * time.Hour).Truncate(time.Second)
	f.watched["s:1396:1:1"], f.plays["s:1396:1:1"] = lastWeek, 1
	f.ratings["s:1396"] = store.TraktMark{Value: 10, At: lastWeek.Unix()}
	f.watched["m:603"], f.plays["m:603"] = lastWeek, 3

	l.connect(t)
	l.sync(t)

	// Here went there...
	if f.plays["m:949"] != 1 || f.ratings["m:949"].Value != 8 || f.listed["m:348"].IsZero() {
		t.Fatalf("on trakt: plays %v ratings %v listed %v posts %v", f.plays, f.ratings, f.listed, f.posts)
	}
	// ...and there came here.
	if e1 := l.item(t, l.e1); !e1.Played {
		t.Fatal("episode watched on Trakt isn't watched here")
	}
	if show := l.item(t, l.show); rated(show) != 10 {
		t.Fatalf("show rating here: %d", rated(show))
	}
	if e2 := l.item(t, l.e2); e2.Played {
		t.Fatal("unwatched episode marked watched")
	}

	// A second sync with nothing new sends nothing and reads only what changed.
	f.posts = nil
	l.sync(t)
	if len(f.posts) != 0 || f.plays["m:949"] != 1 || f.plays["s:1396:1:1"] != 1 {
		t.Fatalf("second sync sent %v; plays %v", f.posts, f.plays)
	}

	// Changes on each side.
	l.st.SetProgress(ctx, l.user, l.e2, 0, true)                          // watched here
	l.st.ClearRating(ctx, l.user, l.heat)                                 // taken back here
	l.st.RemoveFromWatchList(ctx, l.user, l.alien)                        // off the list here
	f.ratings["m:348"] = store.TraktMark{Value: 6, At: time.Now().Unix()} // rated on Trakt
	f.listed["m:949"] = time.Now()                                        // listed on Trakt
	f.touch()
	l.sync(t)
	if f.plays["s:1396:1:2"] != 1 {
		t.Fatalf("episode 2 not sent: %v", f.plays)
	}
	if _, ok := f.ratings["m:949"]; ok {
		t.Fatal("rating taken back here is still on Trakt")
	}
	if _, ok := f.listed["m:348"]; ok {
		t.Fatal("Alien is still on Trakt's list")
	}
	if alien := l.item(t, l.alien); rated(alien) != 6 {
		t.Fatalf("Alien's rating from Trakt: %d", rated(alien))
	}
	if list, _ := l.st.WatchList(ctx, l.user, 10); len(list) != 1 || list[0].ID != l.heat {
		t.Fatalf("watch list here: %+v", list)
	}
	// A movie off the library stays as it is on Trakt.
	if f.plays["m:603"] != 3 {
		t.Fatalf("movie not in the library was changed: %d", f.plays["m:603"])
	}

	// A rating changed on both sides: the newer wins.
	l.st.MergeRating(ctx, l.user, l.alien, 9, time.Now().Unix()+5)
	f.ratings["m:348"] = store.TraktMark{Value: 4, At: time.Now().Unix() - 60}
	f.touch()
	l.sync(t)
	if f.ratings["m:348"].Value != 9 {
		t.Fatalf("newer rating here lost: %+v", f.ratings["m:348"])
	}

	// Without bringing things from Trakt, Trakt's changes stay there.
	if err := l.st.SetTraktOptions(ctx, l.user, false, false); err != nil {
		t.Fatal(err)
	}
	f.ratings["s:1396:1"] = store.TraktMark{Value: 7, At: time.Now().Unix()}
	f.watched["m:348"], f.plays["m:348"] = time.Now(), 1
	f.listed["m:348"] = time.Now()
	f.touch()
	l.sync(t)
	if s1 := l.item(t, l.s1); rated(s1) != 0 {
		t.Fatalf("season rated from Trakt with import off: %d", rated(s1))
	}
	if alien := l.item(t, l.alien); alien.Played {
		t.Fatal("play brought from Trakt with import off")
	}
	if list, _ := l.st.WatchList(ctx, l.user, 10); len(list) != 1 {
		t.Fatalf("watch list changed with watch list sync off: %+v", list)
	}
	// ...while changes here still go.
	l.st.MergeRating(ctx, l.user, l.e1, 3, time.Now().Unix()+10)
	l.sync(t)
	if f.ratings["s:1396:1:1"].Value != 3 {
		t.Fatalf("episode rating not sent: %+v", f.ratings)
	}
	if a, _ := l.st.TraktAccount(ctx, l.user); a.Error != "" || a.SyncedAt.IsZero() {
		t.Fatalf("account after syncs: %+v", a)
	}
}

func TestSyncRefreshesAndSignsOut(t *testing.T) {
	l := setUp(t)
	ctx := context.Background()
	l.connect(t)
	// A token near its end is refreshed first.
	l.st.SetTraktToken(ctx, l.user, "refresh-0", "access-0", "refresh-0", time.Now().Add(10*time.Minute))
	l.sync(t)
	if a, _ := l.st.TraktAccount(ctx, l.user); a.AccessToken != "access-1" || a.RefreshToken != "refresh-1" || time.Until(a.ExpiresAt) < 23*time.Hour {
		t.Fatalf("after refresh: %+v", a)
	}
	// A refresh token Trakt no longer takes means connecting again.
	l.st.SetTraktToken(ctx, l.user, "refresh-1", "access-1", "refresh-gone", time.Now().Add(time.Minute))
	if err := l.syncer.Sync(ctx, l.user); err == nil {
		t.Fatal("sync with a dead sign-in worked")
	}
	if a, _ := l.st.TraktAccount(ctx, l.user); a.Error != store.TraktSignedOut {
		t.Fatalf("error: %q", a.Error)
	}
	if l.syncer.connected(ctx, l.user) {
		t.Fatal("still counted as connected")
	}
	// Disconnecting forgets the account.
	if err := l.syncer.Disconnect(ctx, l.user); err != nil {
		t.Fatal(err)
	}
	if _, err := l.st.TraktAccount(ctx, l.user); err != store.ErrNotFound {
		t.Fatalf("after disconnect: %v", err)
	}
}

func TestScrobble(t *testing.T) {
	l := setUp(t)
	ctx := context.Background()
	l.connect(t)
	f := l.fake
	wait := func(n int) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			f.mu.Lock()
			got := len(f.scrobbled)
			f.mu.Unlock()
			if got >= n {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("scrobbles: %v", f.scrobbled)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	dur := int64(47 * 60000)
	l.syncer.Played(l.user, l.e1, dur/4, dur, false)
	wait(1)
	l.syncer.Played(l.user, l.e1, dur/2, dur, false) // still playing: nothing new
	l.st.SetProgress(ctx, l.user, l.e1, 0, true)
	l.syncer.Played(l.user, l.e1, dur*95/100, dur, true)
	wait(2)
	f.mu.Lock()
	got := strings.Join(f.scrobbled, ", ")
	f.mu.Unlock()
	if got != "start s:1396:1:1 25, stop s:1396:1:1 100" {
		t.Fatalf("scrobbles: %s", got)
	}
	// The scrobbled play isn't sent again by the next sync.
	deadline := time.Now().Add(5 * time.Second)
	for {
		st, _ := l.st.TraktState(ctx, l.user, "watched")
		if _, ok := st["s:1396:1:1"]; ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("scrobbled play not recorded")
		}
		time.Sleep(10 * time.Millisecond)
	}
	l.sync(t)
	if f.plays["s:1396:1:1"] != 1 {
		t.Fatalf("plays of the scrobbled episode: %d", f.plays["s:1396:1:1"])
	}
	// Someone who hasn't connected isn't scrobbled.
	other, _ := l.st.CreateUser(ctx, "guest", "x", false)
	l.syncer.Played(other.ID, l.e2, 1000, dur, false)
	time.Sleep(50 * time.Millisecond)
	if len(f.scrobbled) != 2 {
		t.Fatalf("scrobbled for someone not connected: %v", f.scrobbled)
	}
}

func TestWatchListFull(t *testing.T) {
	l := setUp(t)
	ctx := context.Background()
	l.connect(t)
	l.fake.full = true
	l.st.AddToWatchList(ctx, l.user, l.heat)
	if err := l.syncer.Sync(ctx, l.user); err != errWatchListFull {
		t.Fatalf("sync: %v", err)
	}
	if a, _ := l.st.TraktAccount(ctx, l.user); a.Error != "watchlist-full" {
		t.Fatalf("error: %q", a.Error)
	}
	// It's tried again once there's room.
	l.fake.full = false
	l.sync(t)
	if l.fake.listed["m:949"].IsZero() {
		t.Fatal("not listed once there was room")
	}
}

func TestBuild(t *testing.T) {
	at := time.Unix(1700000000, 0)
	ch := build([]string{"m:1", "s:2", "s:2:1", "s:2:1:3", "s:2:1:4", "s:3:2:1", "bad"}, func(string) (int, time.Time) { return 7, at }, false)
	js, _ := json.Marshal(ch)
	want := `{"movies":[{"ids":{"tmdb":1},"rated_at":"2023-11-14T22:13:20Z","rating":7}],"shows":[{"ids":{"tmdb":2},"rated_at":"2023-11-14T22:13:20Z","rating":7},` +
		`{"ids":{"tmdb":2},"seasons":[{"number":1,"rated_at":"2023-11-14T22:13:20Z","rating":7,"episodes":[{"number":3,"rated_at":"2023-11-14T22:13:20Z","rating":7},{"number":4,"rated_at":"2023-11-14T22:13:20Z","rating":7}]}]},` +
		`{"ids":{"tmdb":3},"seasons":[{"number":2,"episodes":[{"number":1,"rated_at":"2023-11-14T22:13:20Z","rating":7}]}]}]}`
	if string(js) != want {
		t.Fatalf("got  %s\nwant %s", js, want)
	}
}
