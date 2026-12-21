package metadata

import (
	"context"
	"errors"
	"time"

	"github.com/yeixio/matinee/internal/store"
)

// ScoreSource looks up a movie's or show's scores on IMDb, Rotten Tomatoes
// and Metacritic by its IMDb id; OMDb is one. It answers ErrNoKey while it
// can't look anything up.
type ScoreSource interface {
	Scores(ctx context.Context, imdbID string) (store.Scores, error)
}

// Scores move while a title is new and hardly at all later, so new titles
// are looked up again sooner, which also keeps a free key's 1,000 lookups a
// day for titles that have none yet.
const (
	scoresRefreshNew = 14 * 24 * time.Hour
	scoresRefreshOld = 180 * 24 * time.Hour
	// A title is new for its first year.
	scoresNewFor = 365 * 24 * time.Hour
)

// scoresDue says whether a title's scores should be looked up (again).
func scoresDue(t store.ScoreTitle, now time.Time) bool {
	if t.LookedAt == 0 || t.Same != t.IMDbID {
		return true
	}
	every := scoresRefreshOld
	if r, err := time.Parse(time.DateOnly, t.Released); err != nil || now.Sub(r) < scoresNewFor {
		every = scoresRefreshNew
	}
	return now.Sub(time.Unix(t.LookedAt, 0)) >= every
}

// FetchScores looks up the scores of a library's movies and shows that
// don't have them yet, or had them a while ago. It stops at the key's
// daily limit; the next scan carries on.
func (f *Fetcher) FetchScores(ctx context.Context, lib store.Library) {
	if f.Scores == nil || lib.MetadataMode == store.LocalOnly {
		return
	}
	f.scoring.Lock()
	defer f.scoring.Unlock()
	titles, err := f.Store.ScoreTitles(ctx, lib.ID)
	if err != nil {
		f.Log.Error("list titles needing scores", "err", err)
		return
	}
	now, done := time.Now(), 0
	defer func() {
		if done > 0 {
			f.Log.Info("scores done", "library", lib.Name, "looked_up", done)
		}
	}()
	for _, t := range titles {
		if ctx.Err() != nil {
			return
		}
		if !scoresDue(t, now) {
			continue
		}
		sc, err := f.Scores.Scores(ctx, t.IMDbID)
		switch {
		case errors.Is(err, ErrNoKey):
			return
		case errors.Is(err, ErrOMDbLimit):
			f.Log.Info("scores: the OMDb key's lookups for today are used up; the rest come with a later scan", "library", lib.Name)
			return
		case errors.Is(err, ErrOMDbBadKey):
			f.Log.Warn("scores: OMDb turned the key down; check it in Settings → Content → Scores")
			return
		case err != nil:
			f.Log.Warn("scores lookup", "title", t.Title, "err", err)
			return // likely down; the next scan tries again
		}
		if err := f.Store.SetScores(ctx, t.ID, t.IMDbID, sc); err != nil {
			f.Log.Error("save scores", "err", err)
			return
		}
		done++
	}
}

// ScoreAll looks up scores for every library, such as right after an
// admin enters a key.
func (f *Fetcher) ScoreAll(ctx context.Context) {
	libs, err := f.Store.Libraries(ctx)
	if err != nil {
		f.Log.Error("list libraries", "err", err)
		return
	}
	for _, lib := range libs {
		f.FetchScores(ctx, lib)
	}
}
