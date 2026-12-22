package api

import (
	"context"
	"errors"
	"math/rand/v2"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/yeixio/matinee/internal/store"
)

// Play something: for when nobody wants to choose, Matinee picks a movie or
// show the person hasn't started, from everything, one library or one
// collection. Titles in genres they finish, and rate well, come up more
// often, and so do well-rated titles; genres of titles they rated badly
// come up less. "Not this one" asks again with the titles turned down in
// skip.

type pickView struct {
	Item *store.Item `json:"item,omitempty"` // missing when nothing's left
	// Left is how many other titles could still come up.
	Left int `json:"left"`
}

// pickSomething answers GET /pick?library={id}&collection={id}&maxMinutes={n}&skip={id,id}.
func (s *Server) pickSomething(w http.ResponseWriter, r *http.Request) {
	ctx, user := r.Context(), currentUser(r)
	q := r.URL.Query()
	f := store.ItemFilter{Kind: []string{"movie", "show"}, Watched: "notStarted"}
	if v := q.Get("library"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "library is a library's id")
			return
		}
		f.Library = []int64{id}
	}
	if v := q.Get("maxMinutes"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			writeError(w, http.StatusBadRequest, "maxMinutes is a number of minutes")
			return
		}
		f.RuntimeMax = n
	}
	candidates, err := s.Store.FilterItems(ctx, user.ID, f)
	if err != nil {
		s.serverError(w, err)
		return
	}
	if id := q.Get("collection"); id != "" {
		c, err := s.Store.Collection(ctx, id)
		if errors.Is(err, store.ErrNotFound) || err == nil && !canSee(user, c) {
			writeError(w, http.StatusNotFound, "collection not found")
			return
		}
		if err != nil {
			s.serverError(w, err)
			return
		}
		items, _, err := s.resolveCollection(ctx, user.ID, c, 0)
		if err != nil {
			s.serverError(w, err)
			return
		}
		in := map[int64]bool{}
		for _, it := range items {
			in[it.ID] = true
		}
		candidates = slices.DeleteFunc(candidates, func(it store.Item) bool { return !in[it.ID] })
	}
	var skip []int64
	for _, p := range strings.Split(q.Get("skip"), ",") {
		if n, err := strconv.ParseInt(strings.TrimSpace(p), 10, 64); err == nil {
			skip = append(skip, n)
		}
	}
	candidates = slices.DeleteFunc(candidates, func(it store.Item) bool { return slices.Contains(skip, it.ID) })
	v := pickView{}
	if len(candidates) == 0 {
		writeJSON(w, http.StatusOK, v)
		return
	}
	taste, err := s.tasteOf(ctx, user.ID)
	if err != nil {
		s.serverError(w, err)
		return
	}
	weights := make([]float64, len(candidates))
	for i, it := range candidates {
		weights[i] = pickWeight(it, taste)
	}
	it := candidates[weightedIndex(weights, rand.Float64())]
	v.Item, v.Left = &it, len(candidates)-1
	writeJSON(w, http.StatusOK, v)
}

// tasteOf scores genres by what a person watched to the end: each movie or
// show they finished counts once for its genres, twice when they rated it
// 8 or more out of 10, and against them when they rated it 4 or less.
func (s *Server) tasteOf(ctx context.Context, userID int64) (map[string]float64, error) {
	done, err := s.Store.FilterItems(ctx, userID, store.ItemFilter{Kind: []string{"movie", "show"}, Watched: "watched"})
	if err != nil {
		return nil, err
	}
	taste := map[string]float64{}
	for _, it := range done {
		w := 1.0
		if it.MyRating != nil {
			switch {
			case *it.MyRating >= 8:
				w = 2
			case *it.MyRating <= 4:
				w = -1
			}
		}
		for _, g := range it.Genres {
			taste[g] += w
		}
	}
	return taste, nil
}

// pickWeight is how likely a title is to be picked, against the others:
// 1, plus up to 3 for genres the person finishes (the best-liked genre
// counts in full), plus up to 2 for its rating. A title only in genres
// they rated badly falls to a fifth.
func pickWeight(it store.Item, taste map[string]float64) float64 {
	best := 0.0
	for _, v := range taste {
		best = max(best, v)
	}
	w := 1.0
	if best > 0 {
		like := 0.0
		for _, g := range it.Genres {
			like = max(like, taste[g])
		}
		w += 3 * like / best
	}
	if len(it.Genres) > 0 && !slices.ContainsFunc(it.Genres, func(g string) bool { return taste[g] >= 0 }) {
		w = 0.2
	}
	if it.Rating != nil {
		w += max(0, *it.Rating-5) / 2.5 // 10/10 adds 2
	}
	return w
}

// weightedIndex picks an index with chances in proportion to weights; r is
// a random number in [0, 1).
func weightedIndex(weights []float64, r float64) int {
	total := 0.0
	for _, w := range weights {
		total += w
	}
	at := r * total
	for i, w := range weights {
		if at < w {
			return i
		}
		at -= w
	}
	return len(weights) - 1
}
