package traktsync

import (
	"context"
	"errors"
	"time"

	"github.com/yeixio/matinee/internal/store"
	"github.com/yeixio/matinee/internal/trakt"
)

// Scrobbling: while someone plays a movie or an episode, Trakt shows it as
// what they're watching now; when they get to the end, the play goes in
// their history straight away rather than at the next sync.

type play struct {
	key    string
	pct    float64
	last   time.Time
	paused bool
}

type knownAccount struct {
	ok bool
	at time.Time
}

// connected reports whether someone has a working Trakt sign-in, checked
// at most once a minute, as players report progress every few seconds.
func (s *Syncer) connected(ctx context.Context, userID int64) bool {
	s.mu.Lock()
	k, ok := s.known[userID]
	s.mu.Unlock()
	if ok && time.Since(k.at) < time.Minute {
		return k.ok
	}
	a, err := s.Store.TraktAccount(ctx, userID)
	yes := err == nil && a.Error != store.TraktSignedOut
	s.mu.Lock()
	if s.known == nil {
		s.known = map[int64]knownAccount{}
	}
	s.known[userID] = knownAccount{ok: yes, at: time.Now()}
	s.mu.Unlock()
	return yes
}

// forget drops what connected remembers about someone.
func (s *Syncer) forget(userID int64) {
	s.mu.Lock()
	delete(s.known, userID)
	s.mu.Unlock()
}

// Played records a progress report from a player: how far into the item
// someone is, of how long, and whether they finished it.
func (s *Syncer) Played(userID, itemID, positionMs, durationMs int64, finished bool) {
	if s == nil {
		return
	}
	ctx := context.Background()
	if _, err := s.Client(ctx); err != nil || !s.connected(ctx, userID) {
		return
	}
	pct := 0.0
	if durationMs > 0 {
		pct = min(100, float64(positionMs)*100/float64(durationMs))
	}
	if finished {
		pct = 100
	}
	id := [2]int64{userID, itemID}
	s.mu.Lock()
	if s.plays == nil {
		s.plays = map[[2]int64]*play{}
	}
	p := s.plays[id]
	action := ""
	switch {
	case finished:
		if p != nil || pct > 0 {
			action = "stop"
		}
		delete(s.plays, id)
	case p == nil:
		p = &play{}
		s.plays[id] = p
		action = "start"
	case p.paused:
		action = "start"
	}
	if p != nil && !finished {
		p.pct, p.last, p.paused = pct, time.Now(), false
	}
	if s.timer == nil && len(s.plays) > 0 {
		s.timer = time.AfterFunc(quiet, s.sweep)
	}
	s.mu.Unlock()
	if action != "" {
		go s.scrobble(userID, itemID, action, pct)
	}
}

// sweep pauses plays that went quiet.
func (s *Syncer) sweep() {
	s.mu.Lock()
	s.timer = nil
	type pause struct {
		id  [2]int64
		pct float64
	}
	var paused []pause
	for id, p := range s.plays {
		switch {
		case time.Since(p.last) >= 6*time.Hour:
			delete(s.plays, id)
		case !p.paused && time.Since(p.last) >= quiet:
			p.paused = true
			paused = append(paused, pause{id, p.pct})
		}
	}
	if len(s.plays) > 0 {
		s.timer = time.AfterFunc(quiet/2, s.sweep)
	}
	s.mu.Unlock()
	for _, p := range paused {
		go s.scrobble(p.id[0], p.id[1], "pause", p.pct)
	}
}

func (s *Syncer) scrobble(userID, itemID int64, action string, pct float64) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c, err := s.Client(ctx)
	if err != nil {
		return
	}
	t, err := s.Store.TraktTitle(ctx, userID, itemID)
	if err != nil || t.Kind != "movie" && t.Kind != "episode" {
		return
	}
	p, ok := parse(t.Key)
	if !ok {
		return
	}
	a, err := s.Store.TraktAccount(ctx, userID)
	if err != nil {
		return
	}
	access := a.AccessToken
	if time.Until(a.ExpiresAt) < 5*time.Minute {
		// Refresh only while no sync holds the account.
		if ok, err := s.Store.ClaimTrakt(ctx, userID, time.Minute); err != nil || !ok {
			return
		}
		access, err = s.token(ctx, c, a)
		s.Store.ReleaseTrakt(context.Background(), userID)
		if err != nil {
			return
		}
	}
	playing := trakt.Playing{}
	if p.kind == "movie" {
		playing.Movie = &trakt.Title{IDs: trakt.IDs{TMDB: p.tmdb}}
	} else {
		playing.Show = &trakt.Title{IDs: trakt.IDs{TMDB: p.tmdb}}
		playing.Season, playing.Episode = p.season, p.episode
	}
	err = c.Scrobble(ctx, access, action, playing, pct)
	if errors.Is(err, trakt.ErrSignedOut) {
		s.forget(userID)
		return
	}
	if err != nil {
		s.Log.Info("trakt scrobble", "action", action, "err", err)
		return
	}
	if action == "stop" && pct >= 80 {
		// Trakt added the play: the next sync needn't send it again.
		s.Store.SetTraktMark(ctx, userID, "watched", t.Key, store.TraktMark{Value: 1, At: time.Now().Unix()})
	}
}
