package store

import (
	"context"
	"slices"
)

// PicksLimit is how many titles players offer at a movie's end credits.
const PicksLimit = 6

// EndPicks are titles to suggest when a movie's (or a show's) end credits
// start, from the library only, best first: the next film in its collection
// the user hasn't watched (else an earlier one they haven't), then related
// titles they haven't watched (see Related). Titles the user may not see,
// such as ones above a kids profile's rating, never count (visibleToMe).
func (s *Store) EndPicks(ctx context.Context, userID int64, it Item, limit int) ([]Item, error) {
	out := []Item{}
	if it.Kind != "movie" && it.Kind != "show" {
		return out, nil
	}
	if d, err := s.ItemDetails(ctx, it.ID); err != nil {
		return nil, err
	} else if d != nil && d.Collection != nil {
		members, err := s.CollectionItems(ctx, userID, d.Collection.ID)
		if err != nil {
			return nil, err
		}
		if next, ok := nextInCollection(members, it.ID); ok {
			out = append(out, next)
		}
	}
	related, err := s.RelatedN(ctx, userID, it, relatedLimit)
	if err != nil {
		return nil, err
	}
	for _, r := range related {
		if len(out) == limit {
			break
		}
		if !r.Played && !slices.ContainsFunc(out, func(o Item) bool { return o.ID == r.ID }) {
			out = append(out, r)
		}
	}
	return out, nil
}

// nextInCollection is the first unwatched member after the one with id,
// oldest first, else the first unwatched one before it.
func nextInCollection(members []Item, id int64) (Item, bool) {
	at := -1
	for i, m := range members {
		if m.ID == id || m.VersionOf != nil && *m.VersionOf == id {
			at = i
			break
		}
	}
	if at < 0 {
		return Item{}, false
	}
	for _, m := range append(members[at+1:len(members):len(members)], members[:at]...) {
		if !m.Played && m.Playable {
			return m, true
		}
	}
	return Item{}, false
}
