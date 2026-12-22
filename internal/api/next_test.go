package api

import (
	"context"
	"slices"
	"testing"

	"github.com/yeixio/matinee/internal/probe"
	"github.com/yeixio/matinee/internal/rating"
	"github.com/yeixio/matinee/internal/store"
)

// After each episode comes the next, across seasons but not into specials,
// and after the last a similar show; reaching the credits counts as
// watched; and each person keeps their own auto-play choices.
func TestNextEpisodeAndPlaybackPrefs(t *testing.T) {
	c, _, db := newTestServerStore(t)
	ctx := context.Background()
	var login struct{ Token string }
	c.do("POST", "/api/v1/setup", credentials{"admin", "correct horse"}, &login)
	c.token = login.Token

	tv, _ := db.CreateLibrary(ctx, "TV", "tv", []string{"/t"})
	ids := map[string]int64{}
	show := func(title string, terms ...store.Term) int64 {
		id, _ := db.EnsureContainer(ctx, tv.ID, nil, "show", title, nil, nil)
		if err := db.ApplyDetails(ctx, id, store.DetailsUpdate{Terms: terms}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	season := func(show int64, n int) int64 {
		id, _ := db.EnsureContainer(ctx, tv.ID, &show, "season", "Season", new(n), nil)
		return id
	}
	episode := func(season int64, n int, title string) {
		dur := int64(1_800_000)
		id, err := db.UpsertFile(ctx, store.Item{LibraryID: tv.ID, ParentID: &season, Kind: "episode", Title: title,
			IndexNumber: new(n), DurationMs: &dur, Path: "/t/" + title + ".mkv"})
		if err != nil {
			t.Fatal(err)
		}
		ids[title] = id
	}
	drama := store.Term{Kind: "rec", Term: "drama"}
	office := show("The Office Hours", drama)
	s0, s1, s2 := season(office, 0), season(office, 1), season(office, 2)
	// Added out of order: the next episode goes by number.
	episode(s1, 2, "Second")
	episode(s1, 1, "Pilot")
	episode(s2, 1, "New Season")
	episode(s0, 1, "Blooper Reel")
	episode(s0, 2, "Behind the Scenes")
	other := show("Night Shift", drama)
	episode(season(other, 1), 1, "Night One")

	next := func(title string) nextView {
		t.Helper()
		var v nextView
		if code := c.do("GET", "/api/v1/items/"+itoa(ids[title])+"/next", nil, &v); code != 200 {
			t.Fatalf("next after %s: %d", title, code)
		}
		return v
	}
	for from, want := range map[string]string{"Pilot": "Second", "Second": "New Season", "Blooper Reel": "Behind the Scenes"} {
		if v := next(from); v.Next == nil || v.Next.Title != want || v.Similar != nil {
			t.Errorf("after %s: %+v, want %s", from, v.Next, want)
		}
	}
	if v := next("Behind the Scenes"); v.Next != nil {
		t.Errorf("specials lead into the show: %+v", v.Next)
	}
	if v := next("New Season"); v.Next != nil || v.Similar == nil || v.Similar.Title != "Night Shift" {
		t.Errorf("after the last episode: %+v", v)
	}
	if v := next("Night One"); v.Next != nil || v.Similar == nil || v.Similar.Title != "The Office Hours" {
		t.Errorf("after Night Shift: %+v", v)
	}

	// Reaching the credits marks an episode watched, even well before 92%.
	if _, err := db.SetMediaInfo(ctx, ids["Pilot"], 0, 0, `{"durationMs":1800000,"creditsMs":1500000}`, nil,
		store.MediaKey(probe.MediaInfoVersion, 0, 0)); err != nil {
		t.Fatal(err)
	}
	c.do("PUT", "/api/v1/items/"+itoa(ids["Pilot"])+"/progress", map[string]any{"positionMs": 1_400_000}, nil)
	var it store.Item
	c.do("GET", "/api/v1/items/"+itoa(ids["Pilot"]), nil, &it)
	if it.Played || it.PositionMs != 1_400_000 {
		t.Fatalf("before the credits: %+v", it)
	}
	c.do("PUT", "/api/v1/items/"+itoa(ids["Pilot"])+"/progress", map[string]any{"positionMs": 1_510_000}, nil)
	c.do("GET", "/api/v1/items/"+itoa(ids["Pilot"]), nil, &it)
	if !it.Played {
		t.Fatalf("in the credits: %+v", it)
	}

	// Auto-play is on by default, per person.
	var p playbackPrefs
	c.do("GET", "/api/v1/me/playback", nil, &p)
	if p != defaultPlayback {
		t.Fatalf("default: %+v", p)
	}
	if code := c.do("PUT", "/api/v1/me/playback", playbackPrefs{AutoPlay: true, Binge: true}, &p); code != 200 || !p.Binge {
		t.Fatalf("binge: %d %+v", code, p)
	}
	c.do("GET", "/api/v1/me/playback", nil, &p)
	if !p.Binge || !p.AutoPlay {
		t.Fatalf("saved: %+v", p)
	}
	if code := c.do("PUT", "/api/v1/me/playback", map[string]any{"countdown": 5}, nil); code != 400 {
		t.Errorf("unknown field: %d", code)
	}
}

// Hide spoilers is a playback choice like the others: kept per person,
// left alone when other choices change, and only one the apps know.
func TestSpoilerPrefs(t *testing.T) {
	c, _, _ := newTestServerStore(t)
	var login struct{ Token string }
	c.do("POST", "/api/v1/setup", credentials{"admin", "correct horse"}, &login)
	c.token = login.Token
	var p playbackPrefs
	// Always sent, off until changed, so apps can tell the server has it.
	if c.do("GET", "/api/v1/me/playback", nil, &p); p.Spoilers != "off" {
		t.Fatalf("default: %q", p.Spoilers)
	}
	if code := c.do("PUT", "/api/v1/me/playback", map[string]any{"spoilers": "all"}, &p); code != 200 || p.Spoilers != "all" || !p.AutoPlay {
		t.Fatalf("put: %d %+v", code, p)
	}
	if code := c.do("PUT", "/api/v1/me/playback", map[string]any{"binge": true}, &p); code != 200 || p.Spoilers != "all" {
		t.Fatalf("kept: %d %+v", code, p)
	}
	if code := c.do("PUT", "/api/v1/me/playback", map[string]any{"spoilers": "some"}, nil); code != 400 {
		t.Fatalf("unknown choice: %d", code)
	}
	if code := c.do("PUT", "/api/v1/me/playback", map[string]any{"spoilers": "off"}, &p); code != 200 || p.Spoilers != "off" {
		t.Fatalf("off: %d %+v", code, p)
	}
}

func TestSubtitlePrefs(t *testing.T) {
	c, _, _ := newTestServerStore(t)
	var login struct{ Token string }
	c.do("POST", "/api/v1/setup", credentials{"admin", "correct horse"}, &login)
	c.token = login.Token
	bg := 80
	in := playbackPrefs{AutoPlay: true, Subtitles: &subtitlePrefs{Mode: "foreign", Languages: []string{"es", "en-GB"}, Size: "large", Color: "yellow", Edge: "outline", Background: &bg, Position: "raised"}}
	var p playbackPrefs
	if code := c.do("PUT", "/api/v1/me/playback", in, &p); code != 200 || p.Subtitles == nil || p.Subtitles.Mode != "foreign" || *p.Subtitles.Background != 80 {
		t.Fatalf("put: %d %+v", code, p.Subtitles)
	}
	// Other choices sent alone keep the subtitles.
	if code := c.do("PUT", "/api/v1/me/playback", map[string]any{"binge": true}, &p); code != 200 || p.Subtitles == nil || p.Subtitles.Languages[0] != "es" {
		t.Fatalf("kept: %d %+v", code, p.Subtitles)
	}
	for _, bad := range []subtitlePrefs{{Mode: "sometimes"}, {Mode: "off", Size: "giant"}, {Mode: "off", Languages: []string{"not a language"}}, {Mode: "off", Background: new(int)}} {
		if bad.Background != nil {
			*bad.Background = 101
		}
		if code := c.do("PUT", "/api/v1/me/playback", playbackPrefs{Subtitles: &bad}, nil); code != 400 {
			t.Errorf("%+v: got %d, want 400", bad, code)
		}
	}
}

// At a movie's credits come picks from the library: the next unwatched film
// in its collection first, then related titles not yet watched, never more
// than six, never ones a kids profile may not see, and none once the person
// turns suggestions off.
func TestEndPicks(t *testing.T) {
	c, _, db := newTestServerStore(t)
	ctx := context.Background()
	var login struct{ Token string }
	c.do("POST", "/api/v1/setup", credentials{"admin", "correct horse"}, &login)
	c.token = login.Token
	var me store.User
	c.do("GET", "/api/v1/me", nil, &me)

	lib, _ := db.CreateLibrary(ctx, "Movies", "movies", []string{"/m"})
	ids := map[string]int64{}
	coll := &store.Collection{ID: 8091, Name: "Space Collection"}
	scott := store.Credit{PersonID: 578, Name: "Ridley Scott", Role: "Director", Department: "Directing"}
	add := func(title string, year, level int, inColl bool, crew ...store.Credit) {
		t.Helper()
		id, err := db.UpsertFile(ctx, store.Item{LibraryID: lib.ID, Kind: "movie", Title: title, Year: &year, Path: "/m/" + title + ".mkv"})
		if err != nil {
			t.Fatal(err)
		}
		u := store.DetailsUpdate{Crew: crew, RatingLevel: level}
		if inColl {
			u.Details.Collection = coll
			u.Terms = []store.Term{{Kind: "collection", Term: "8091"}}
		}
		if err := db.ApplyDetails(ctx, id, u); err != nil {
			t.Fatal(err)
		}
		ids[title] = id
	}
	add("Space One", 1979, rating.Kids, true, scott)
	add("Space Two", 1986, rating.Kids, true)
	add("Space Three", 1992, rating.Kids, true)
	for i, title := range []string{"Desert", "Duel", "Gladiator", "Legend", "Prometheus", "Robin", "Thelma"} {
		level := rating.Kids
		if i == 0 {
			level = rating.Adults
		}
		add(title, 1990+i, level, false, scott)
	}
	add("Unrelated", 2000, rating.Kids, false)

	picks := func(c *client, title string) []string {
		t.Helper()
		var v nextView
		if code := c.do("GET", "/api/v1/items/"+itoa(ids[title])+"/next", nil, &v); code != 200 {
			t.Fatalf("next after %s: %d", title, code)
		}
		if v.Next != nil || v.Similar != nil {
			t.Fatalf("a movie has no next episode: %+v", v)
		}
		return titlesOf(v.Picks)
	}
	got := picks(c, "Space One")
	if len(got) != store.PicksLimit || got[0] != "Space Two" || slices.Contains(got, "Space Three") || slices.Contains(got, "Unrelated") {
		t.Fatalf("after Space One: %v", got)
	}
	// Watched titles are skipped: the collection moves on to part three,
	// and a watched related film gives way to the next.
	db.SetProgress(ctx, me.ID, ids["Space Two"], 0, true)
	db.SetProgress(ctx, me.ID, ids["Duel"], 0, true)
	if got = picks(c, "Space One"); got[0] != "Space Three" || slices.Contains(got, "Duel") || slices.Contains(got, "Space Two") {
		t.Fatalf("after watching some: %v", got)
	}
	// After the last part comes an earlier one not yet seen.
	db.SetProgress(ctx, me.ID, ids["Space One"], 0, true)
	db.SetProgress(ctx, me.ID, ids["Space Two"], 0, false)
	if got = picks(c, "Space Three"); len(got) != 1 || got[0] != "Space Two" {
		t.Fatalf("after the last part: %v", got)
	}

	// A kids profile never gets a film above its rating.
	level := rating.Kids
	kid, err := db.CreateProfile(ctx, me.ID, store.ProfileChanges{KidsLevel: &level, Libraries: map[int64]string{lib.ID: store.LibraryRated}})
	if err != nil {
		t.Fatal(err)
	}
	one, _ := db.Item(ctx, kid.ID, ids["Space One"])
	kidPicks, err := db.EndPicks(ctx, kid.ID, one, store.PicksLimit)
	if err != nil || len(kidPicks) == 0 || slices.Contains(titlesOf(kidPicks), "Desert") {
		t.Fatalf("kids picks: %v %v", err, titlesOf(kidPicks))
	}
	if adult := picks(c, "Gladiator"); !slices.Contains(adult, "Desert") {
		t.Fatalf("grown-ups see every film: %v", adult)
	}

	// Each person can turn it off.
	var p playbackPrefs
	if code := c.do("PUT", "/api/v1/me/playback", map[string]any{"suggestPicks": false}, &p); code != 200 || p.SuggestPicks || !p.AutoPlay {
		t.Fatalf("turn off: %d %+v", code, p)
	}
	if got = picks(c, "Space One"); len(got) != 0 {
		t.Fatalf("turned off: %v", got)
	}
}
