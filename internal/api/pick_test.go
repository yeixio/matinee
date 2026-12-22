package api

import (
	"context"
	"strconv"
	"testing"

	"github.com/yeixio/matinee/internal/store"
)

// Play something picks a title the person hasn't started, keeps to a
// library and a running time when asked, and "Not this one" doesn't pick
// the same one again.
func TestPickSomething(t *testing.T) {
	c, _, db := newTestServerStore(t)
	var login struct{ Token string }
	c.do("POST", "/api/v1/setup", credentials{"admin", "correct horse"}, &login)
	c.token = login.Token
	ctx := context.Background()
	movies, _ := db.CreateLibrary(ctx, "Movies", "movies", []string{"/m"})
	other, _ := db.CreateLibrary(ctx, "Kids", "movies", []string{"/k"})
	add := func(lib int64, title string, minutes int64) int64 {
		ms := minutes * 60 * 1000
		id, err := db.UpsertFile(ctx, store.Item{LibraryID: lib, Kind: "movie", Title: title, Path: "/" + title + ".mkv", DurationMs: &ms})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	seen := add(movies.ID, "Seen", 100)
	short := add(movies.ID, "Short", 90)
	long := add(movies.ID, "Long", 170)
	elsewhere := add(other.ID, "Elsewhere", 80)
	c.do("PUT", "/api/v1/items/"+itoa(seen)+"/watched", map[string]bool{"played": true}, nil)

	pick := func(query string) pickView {
		var v pickView
		if code := c.do("GET", "/api/v1/pick"+query, nil, &v); code != 200 {
			t.Fatalf("pick %s: %d", query, code)
		}
		return v
	}
	for range 20 {
		v := pick("")
		if v.Item == nil || v.Item.ID == seen || v.Left != 2 {
			t.Fatalf("anything: %+v", v)
		}
	}
	lib := "?library=" + strconv.FormatInt(movies.ID, 10)
	for range 10 {
		if v := pick(lib); v.Item == nil || v.Item.ID == elsewhere || v.Item.ID == seen {
			t.Fatalf("one library: %+v", v.Item)
		}
		if v := pick(lib + "&maxMinutes=120"); v.Item == nil || v.Item.ID != short || v.Left != 0 {
			t.Fatalf("under two hours: %+v", v)
		}
	}
	if v := pick(lib + "&skip=" + itoa(short) + "," + itoa(long)); v.Item != nil {
		t.Fatalf("nothing left: %+v", v.Item)
	}
	if code := c.do("GET", "/api/v1/pick?maxMinutes=soon", nil, nil); code != 400 {
		t.Fatalf("bad running time: %d", code)
	}
}

// Genres a person finishes and likes come up more; genres they rated badly
// come up less.
func TestPickWeight(t *testing.T) {
	taste := map[string]float64{"Comedy": 4, "Drama": 1, "Horror": -2}
	eight := 8.0
	comedy := pickWeight(store.Item{Genres: []string{"Comedy"}}, taste)
	drama := pickWeight(store.Item{Genres: []string{"Drama"}}, taste)
	horror := pickWeight(store.Item{Genres: []string{"Horror"}}, taste)
	plain := pickWeight(store.Item{}, taste)
	rated := pickWeight(store.Item{Rating: &eight}, taste)
	if !(comedy > drama && drama > plain && plain > horror && rated > plain) {
		t.Fatalf("comedy %v, drama %v, none %v, horror %v, rated %v", comedy, drama, plain, horror, rated)
	}
	if weightedIndex([]float64{1, 3}, 0.2) != 0 || weightedIndex([]float64{1, 3}, 0.3) != 1 || weightedIndex([]float64{1, 3}, 0.999) != 1 {
		t.Fatal("weighted index")
	}
}

// Shuffling a show plays its episodes at random, never the one playing,
// and not one it played lately while others are left. A season keeps to
// itself, and the show leaves out specials.
func TestShuffleNext(t *testing.T) {
	c, _, db := newTestServerStore(t)
	var login struct{ Token string }
	c.do("POST", "/api/v1/setup", credentials{"admin", "correct horse"}, &login)
	c.token = login.Token
	ctx := context.Background()
	lib, _ := db.CreateLibrary(ctx, "TV", "tv", []string{"/tv"})
	show, _ := db.EnsureContainer(ctx, lib.ID, nil, "show", "Sitcom", nil, nil)
	seasonOf := map[int64]int{}
	var s1, s2 []int64
	var special int64
	for _, sn := range []int{0, 1, 2} {
		n := sn
		se, _ := db.EnsureContainer(ctx, lib.ID, &show, "season", "Season "+strconv.Itoa(n), &n, nil)
		for e := 1; e <= 3; e++ {
			ix := e
			id, err := db.UpsertFile(ctx, store.Item{LibraryID: lib.ID, ParentID: &se, Kind: "episode", Title: "E", IndexNumber: &ix,
				Path: "/tv/" + strconv.Itoa(n) + "x" + strconv.Itoa(e) + ".mkv"})
			if err != nil {
				t.Fatal(err)
			}
			seasonOf[id] = n
			switch n {
			case 0:
				special = id
			case 1:
				s1 = append(s1, id)
			default:
				s2 = append(s2, id)
			}
		}
	}
	next := func(ep int64, query string) *store.Item {
		var v nextView
		if code := c.do("GET", "/api/v1/items/"+itoa(ep)+"/next?"+query, nil, &v); code != 200 {
			t.Fatalf("next %s: %d", query, code)
		}
		return v.Next
	}
	for range 30 {
		n := next(s1[0], "shuffle="+itoa(show))
		if n == nil || n.ID == s1[0] || seasonOf[n.ID] == 0 {
			t.Fatalf("show shuffle: %+v", n)
		}
		if n := next(s1[0], "shuffle="+itoa(show)+"&played="+itoa(s1[1])+","+itoa(s1[2])+","+itoa(s2[0])+","+itoa(s2[1])); n == nil || n.ID != s2[2] {
			t.Fatalf("played lately: %+v", n)
		}
	}
	season1, _ := db.Item(ctx, 0, s1[0])
	for range 10 {
		if n := next(s1[0], "shuffle="+itoa(*season1.ParentID)); n == nil || seasonOf[n.ID] != 1 || n.ID == s1[0] {
			t.Fatalf("season shuffle: %+v", n)
		}
	}
	// Everything played lately: any but the one playing.
	all := itoa(s1[1]) + "," + itoa(s1[2])
	if n := next(s1[0], "shuffle="+itoa(*season1.ParentID)+"&played="+all); n == nil || n.ID == s1[0] {
		t.Fatalf("all played: %+v", n)
	}
	var first store.Item
	if code := c.do("GET", "/api/v1/items/"+itoa(show)+"/shuffle", nil, &first); code != 200 || first.Kind != "episode" || seasonOf[first.ID] == 0 {
		t.Fatalf("start: %d %+v", code, first)
	}
	if code := c.do("GET", "/api/v1/items/"+itoa(s1[0])+"/shuffle", nil, nil); code != 400 {
		t.Fatalf("an episode doesn't shuffle: %d", code)
	}
	if code := c.do("GET", "/api/v1/items/"+itoa(special)+"/next?shuffle="+itoa(*season1.ParentID), nil, nil); code != 400 {
		t.Fatalf("another season's episode: %d", code)
	}
}
