package store

import (
	"context"
	"math/rand/v2"
	"slices"
)

// ShuffleEpisodes lists the episodes a shuffle of a show or one of its
// seasons plays from: every playable episode the user may see, leaving out
// a show's specials (a season of specials shuffles its own).
func (s *Store) ShuffleEpisodes(ctx context.Context, userID int64, container Item) ([]Item, error) {
	seasons := []Item{container}
	switch container.Kind {
	case "season":
	case "show":
		kids, err := s.Children(ctx, userID, container.ID)
		if err != nil {
			return nil, err
		}
		seasons = slices.DeleteFunc(kids, func(se Item) bool { return se.Kind != "season" || isSpecials(se) })
	default:
		return nil, ErrNotFound
	}
	var out []Item
	for _, se := range seasons {
		eps, err := s.Children(ctx, userID, se.ID)
		if err != nil {
			return nil, err
		}
		for _, e := range eps {
			if e.Kind == "episode" && e.Playable {
				out = append(out, e)
			}
		}
	}
	return out, nil
}

// ShuffleEpisode picks an episode of a show or season at random to play
// after current: one not in played (those the shuffle has played lately)
// while any are left, then any but current. It's ErrNotFound when there's
// no other episode.
func (s *Store) ShuffleEpisode(ctx context.Context, userID int64, container Item, current int64, played []int64) (Item, error) {
	eps, err := s.ShuffleEpisodes(ctx, userID, container)
	if err != nil {
		return Item{}, err
	}
	eps = slices.DeleteFunc(eps, func(e Item) bool { return e.ID == current })
	fresh := slices.DeleteFunc(slices.Clone(eps), func(e Item) bool { return slices.Contains(played, e.ID) })
	if len(fresh) > 0 {
		eps = fresh
	}
	if len(eps) == 0 {
		return Item{}, ErrNotFound
	}
	return eps[rand.IntN(len(eps))], nil
}
