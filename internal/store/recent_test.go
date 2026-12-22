package store_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/yeixio/matinee/internal/store"
	"github.com/yeixio/matinee/internal/store/storetest"
)

// Recently added can leave out what a person has watched: movies they've
// seen, and shows whose newly added episodes they've all seen. A show with
// a new episode they haven't seen stays, however much of the rest they've
// watched, and albums are left alone.
func TestRecentlyAddedHideWatched(t *testing.T) {
	db := storetest.Open(t)
	ctx := context.Background()
	u, err := db.CreateUser(ctx, "ana", "x", false)
	if err != nil {
		t.Fatal(err)
	}
	movies, _ := db.CreateLibrary(ctx, "Movies", "movies", []string{"/m"})
	tv, _ := db.CreateLibrary(ctx, "TV", "tv", []string{"/tv"})
	music, _ := db.CreateLibrary(ctx, "Music", "music", []string{"/music"})
	movie := func(title string) int64 {
		id, err := db.UpsertFile(ctx, store.Item{LibraryID: movies.ID, Kind: "movie", Title: title, Path: "/m/" + title + ".mkv"})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	seen, unseen := movie("Seen"), movie("Unseen")
	now := time.Now().Unix()
	day := int64(24 * 60 * 60)
	// episodes adds a season of a show, one episode a day, ending at last.
	episodes := func(show string, season, n int, last int64) []int64 {
		sh, _ := db.EnsureContainer(ctx, tv.ID, nil, "show", show, nil, nil)
		se, _ := db.EnsureContainer(ctx, tv.ID, &sh, "season", "Season", nil, &season)
		var ids []int64
		for i := range n {
			ix := i + 1
			id, err := db.UpsertFile(ctx, store.Item{LibraryID: tv.ID, ParentID: &se, Kind: "episode", Title: show, IndexNumber: &ix,
				Path: "/tv/" + show + "/" + string(rune('0'+season)) + "-" + string(rune('a'+i)) + ".mkv"})
			if err != nil {
				t.Fatal(err)
			}
			db.SetAddedAt(ctx, id, last-int64(n-1-i)*day)
			ids = append(ids, id)
		}
		return ids
	}
	// Caught up: watched the season that just came.
	caughtUp := episodes("Caught Up", 1, 3, now)
	// An old season unwatched, the new one watched: nothing new to see.
	episodes("Old Unwatched", 1, 3, now-365*day)
	newSeason := episodes("Old Unwatched", 2, 3, now)
	// A new season they've started but not finished.
	started := episodes("Started", 1, 4, now)
	album, _ := db.EnsureContainer(ctx, music.ID, nil, "album", "An Album", nil, nil)
	db.UpsertFile(ctx, store.Item{LibraryID: music.ID, ParentID: &album, Kind: "track", Title: "Song", Path: "/music/song.flac"})

	db.SetProgress(ctx, u.ID, seen, 0, true)
	for _, id := range append(append(caughtUp, newSeason...), started[:3]...) {
		db.SetProgress(ctx, u.ID, id, 0, true)
	}

	titles := func(items []store.Item) []string {
		var out []string
		for _, it := range items {
			out = append(out, it.Title)
		}
		slices.Sort(out)
		return out
	}
	all, err := db.RecentlyAdded(ctx, u.ID, 50, false)
	if err != nil {
		t.Fatal(err)
	}
	if got := titles(all); len(got) != 6 {
		t.Fatalf("everything: %v", got)
	}
	hidden, err := db.RecentlyAdded(ctx, u.ID, 50, true)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := titles(hidden), []string{"An Album", "Started", "Unseen"}; !slices.Equal(got, want) {
		t.Fatalf("watched left out: %v, want %v", got, want)
	}
	shows, err := db.RecentlyAddedOf(ctx, u.ID, "show", 50, true)
	if err != nil {
		t.Fatal(err)
	}
	if got := titles(shows); !slices.Equal(got, []string{"Started"}) {
		t.Fatalf("shows: %v", got)
	}
	ms, _ := db.RecentlyAddedOf(ctx, u.ID, "movie", 50, true)
	if got := titles(ms); !slices.Equal(got, []string{"Unseen"}) || unseen == 0 {
		t.Fatalf("movies: %v", got)
	}
	// Someone else hasn't watched any of it.
	bo, _ := db.CreateUser(ctx, "bo", "x", false)
	if other, _ := db.RecentlyAdded(ctx, bo.ID, 50, true); len(other) != 6 {
		t.Fatalf("someone else: %v", titles(other))
	}
}
