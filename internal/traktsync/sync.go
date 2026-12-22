// Package traktsync keeps each person's watched history, ratings and watch
// list the same in Matinee and on their Trakt account.
//
// What goes to Trakt: plays as they happen (scrobbling), anything marked
// watched, star ratings, and the watch list. What comes back, when the
// person keeps the option on: plays and ratings made elsewhere, and the
// watch list. Titles are matched by their TMDB ids (an episode by its
// show's and its numbers); titles that aren't in the library are left
// alone on Trakt.
//
// Plays only ever add up: sync never takes a play off Trakt's history, and
// a play on Trakt never makes a title unwatched here. Ratings and the
// watch list are compared with what sync last saw on Trakt, so a change on
// either side wins over the side that didn't change, and the newer wins
// when both did.
package traktsync

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yeixio/matinee/internal/store"
	"github.com/yeixio/matinee/internal/trakt"
)

const (
	// Every is how often everyone's account is checked for changes.
	Every = 20 * time.Minute
	// settle is how long after a change here sync waits, so marking a
	// season watched or rating a few titles goes in one sync.
	settle = 30 * time.Second
	// lease is how long one server holds an account while it syncs it.
	lease = 10 * time.Minute
	// sameAs is how close a play here and one on Trakt can be and still be
	// the same play: a scrobbled play is timed by Trakt's clock.
	sameAs = 15 * time.Minute
	// quiet is how long without a progress report counts as paused.
	quiet = 2 * time.Minute
)

// ErrNoApp means no admin has set up a Trakt app on this server.
var ErrNoApp = errors.New("trakt isn't set up on this server")

// Syncer syncs everyone who connected Trakt.
type Syncer struct {
	Store *store.Store
	// App is the Trakt app in use; an empty ClientID means none.
	App func(ctx context.Context) (trakt.App, error)
	Log *slog.Logger
	// Base and Wait are the client's (see trakt.Client); tests change them.
	Base string
	Wait time.Duration
	// poll, when set, is how often a sign-in code is checked, instead of
	// what Trakt says; for tests.
	poll time.Duration

	mu      sync.Mutex
	client  *trakt.Client
	signIns map[int64]*SignIn
	plays   map[[2]int64]*play
	timer   *time.Timer
	known   map[int64]knownAccount
	nudged  map[int64]time.Time
	wake    chan struct{}
	running map[int64]bool
}

// New makes a Syncer for a store and the app in use.
func New(st *store.Store, app func(ctx context.Context) (trakt.App, error), log *slog.Logger) *Syncer {
	return &Syncer{Store: st, App: app, Log: log, Base: trakt.BaseURL, Wait: time.Second}
}

// Client is a client for the app in use, or ErrNoApp.
func (s *Syncer) Client(ctx context.Context) (*trakt.Client, error) {
	app, err := s.App(ctx)
	if err != nil {
		return nil, err
	}
	if app.ClientID == "" || app.ClientSecret == "" {
		return nil, ErrNoApp
	}
	return s.ClientFor(app), nil
}

// ClientFor is a client for an app, such as one an admin is about to save.
func (s *Syncer) ClientFor(app trakt.App) *trakt.Client {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.client == nil || s.client.App != app {
		s.client = trakt.New(app)
		s.client.Base, s.client.Wait = s.Base, s.Wait
	}
	return s.client
}

// ---- signing in ----

// SignIn is someone signing in: the code they enter on Trakt, then how it
// went. State is waiting, connected, expired, denied or bad-app.
type SignIn struct {
	UserCode        string    `json:"userCode"`
	VerificationURL string    `json:"verificationUrl"`
	ExpiresAt       time.Time `json:"expiresAt"`
	State           string    `json:"state"`
	cancel          context.CancelFunc
}

// StartSignIn gets a code for someone to enter on Trakt, and waits for
// them in the background.
func (s *Syncer) StartSignIn(ctx context.Context, userID int64) (SignIn, error) {
	c, err := s.Client(ctx)
	if err != nil {
		return SignIn{}, err
	}
	d, err := c.StartSignIn(ctx)
	if err != nil {
		return SignIn{}, err
	}
	wait, cancel := context.WithTimeout(context.Background(), time.Duration(d.ExpiresIn)*time.Second)
	si := &SignIn{UserCode: d.UserCode, VerificationURL: d.VerificationURL, ExpiresAt: time.Now().Add(time.Duration(d.ExpiresIn) * time.Second),
		State: "waiting", cancel: cancel}
	s.mu.Lock()
	if s.signIns == nil {
		s.signIns = map[int64]*SignIn{}
	}
	if old := s.signIns[userID]; old != nil && old.cancel != nil {
		old.cancel()
	}
	s.signIns[userID] = si
	view := *si
	s.mu.Unlock()
	go s.waitForSignIn(wait, cancel, c, userID, si, d)
	return view, nil
}

func (s *Syncer) waitForSignIn(ctx context.Context, cancel context.CancelFunc, c *trakt.Client, userID int64, si *SignIn, d trakt.DeviceCode) {
	defer cancel()
	every := time.Duration(d.Interval) * time.Second
	if s.poll > 0 {
		every = s.poll
	}
	finish := func(state string) {
		s.mu.Lock()
		si.State = state
		s.mu.Unlock()
	}
	for {
		t := time.NewTimer(every)
		select {
		case <-ctx.Done():
			t.Stop()
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				finish("expired")
			}
			return
		case <-t.C:
		}
		tok, err := c.CheckSignIn(ctx, d.DeviceCode)
		switch {
		case errors.Is(err, trakt.ErrPending):
			continue
		case errors.Is(err, trakt.ErrSlowDown):
			every += time.Second
			continue
		case errors.Is(err, trakt.ErrExpired):
			finish("expired")
			return
		case errors.Is(err, trakt.ErrDenied):
			finish("denied")
			return
		case errors.Is(err, trakt.ErrBadApp):
			finish("bad-app")
			return
		case err != nil:
			if ctx.Err() != nil {
				continue
			}
			s.Log.Warn("trakt sign-in check", "err", err)
			continue
		}
		username := ""
		if set, err := c.Settings(ctx, tok.Access); err == nil {
			username = set.User.Username
			if username == "" {
				username = set.User.IDs.Slug
			}
		}
		if err := s.Store.ConnectTrakt(context.Background(), userID, username, tok.Access, tok.Refresh, tok.ExpiresAt); err != nil {
			s.Log.Error("saving a trakt sign-in", "err", err)
			finish("expired")
			return
		}
		s.forget(userID)
		finish("connected")
		s.SyncSoon(userID, 0)
		return
	}
}

// SignInState is how someone's sign-in on this server is going, if they
// started one here lately.
func (s *Syncer) SignInState(userID int64) (SignIn, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	si := s.signIns[userID]
	if si == nil || time.Since(si.ExpiresAt) > time.Hour {
		return SignIn{}, false
	}
	return *si, true
}

// CancelSignIn stops waiting for someone's code.
func (s *Syncer) CancelSignIn(userID int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if si := s.signIns[userID]; si != nil {
		if si.cancel != nil {
			si.cancel()
		}
		delete(s.signIns, userID)
	}
}

// Disconnect signs someone out of Trakt and forgets their sign-in. What
// was synced stays on both sides.
func (s *Syncer) Disconnect(ctx context.Context, userID int64) error {
	s.CancelSignIn(userID)
	if a, err := s.Store.TraktAccount(ctx, userID); err == nil {
		if c, err := s.Client(ctx); err == nil {
			rctx, cancel := context.WithTimeout(ctx, 15*time.Second)
			if err := c.Revoke(rctx, a.AccessToken); err != nil {
				s.Log.Info("trakt sign-out", "err", err)
			}
			cancel()
		}
	}
	s.forget(userID)
	return s.Store.DisconnectTrakt(ctx, userID)
}

// ---- tokens ----

// token is a working access token for an account, refreshed when it's
// near its end. Trakt's last a day.
func (s *Syncer) token(ctx context.Context, c *trakt.Client, a store.TraktAccount) (string, error) {
	if time.Until(a.ExpiresAt) > time.Hour {
		return a.AccessToken, nil
	}
	tok, err := c.Refresh(ctx, a.RefreshToken)
	if errors.Is(err, trakt.ErrSignedOut) {
		// Another server may have refreshed it first.
		if now, err2 := s.Store.TraktAccount(ctx, a.UserID); err2 == nil && now.RefreshToken != a.RefreshToken {
			return now.AccessToken, nil
		}
		s.Store.SetTraktError(ctx, a.UserID, store.TraktSignedOut)
		s.forget(a.UserID)
		return "", err
	}
	if err != nil {
		return "", err
	}
	saved, err := s.Store.SetTraktToken(ctx, a.UserID, a.RefreshToken, tok.Access, tok.Refresh, tok.ExpiresAt)
	if err != nil {
		return "", err
	}
	if !saved {
		now, err := s.Store.TraktAccount(ctx, a.UserID)
		if err != nil {
			return "", err
		}
		return now.AccessToken, nil
	}
	return tok.Access, nil
}

// ---- syncing ----

// Run syncs everyone every so often, and anyone who changed something
// soon after, until ctx ends.
func (s *Syncer) Run(ctx context.Context) {
	s.mu.Lock()
	if s.wake == nil {
		s.wake = make(chan struct{}, 1)
	}
	wake := s.wake
	s.mu.Unlock()
	next := time.Now().Add(time.Minute) // let the server settle after starting
	for {
		wait := time.Until(next)
		s.mu.Lock()
		for _, at := range s.nudged {
			if d := time.Until(at); d < wait {
				wait = d
			}
		}
		s.mu.Unlock()
		t := time.NewTimer(max(wait, 0))
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-wake:
			t.Stop()
			continue
		case <-t.C:
		}
		if !time.Now().Before(next) {
			next = time.Now().Add(Every)
			s.syncAll(ctx)
			continue
		}
		var due []int64
		s.mu.Lock()
		for id, at := range s.nudged {
			if !time.Now().Before(at) {
				due = append(due, id)
				delete(s.nudged, id)
			}
		}
		s.mu.Unlock()
		for _, id := range due {
			if a, err := s.Store.TraktAccount(ctx, id); err == nil {
				s.syncLogged(ctx, a)
			}
		}
	}
}

// SyncSoon has Run sync someone after a while (now, for 0).
func (s *Syncer) SyncSoon(userID int64, after time.Duration) {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.nudged == nil {
		s.nudged = map[int64]time.Time{}
	}
	at := time.Now().Add(after)
	if cur, ok := s.nudged[userID]; !ok || at.Before(cur) {
		s.nudged[userID] = at
	}
	if s.wake == nil {
		s.wake = make(chan struct{}, 1)
	}
	wake := s.wake
	s.mu.Unlock()
	select {
	case wake <- struct{}{}:
	default:
	}
}

// Changed says someone changed what they watched, rated or listed here.
func (s *Syncer) Changed(ctx context.Context, userID int64) {
	if s == nil || !s.connected(ctx, userID) {
		return
	}
	s.SyncSoon(userID, settle)
}

func (s *Syncer) syncAll(ctx context.Context) {
	if _, err := s.Client(ctx); err != nil {
		return
	}
	accounts, err := s.Store.TraktAccounts(ctx)
	if err != nil {
		s.Log.Warn("listing trakt accounts", "err", err)
		return
	}
	for _, a := range accounts {
		if ctx.Err() != nil {
			return
		}
		s.syncLogged(ctx, a)
	}
}

func (s *Syncer) syncLogged(ctx context.Context, a store.TraktAccount) {
	if a.Error == store.TraktSignedOut {
		return
	}
	if err := s.Sync(ctx, a.UserID); err != nil && !errors.Is(err, errBusy) {
		s.Log.Warn("trakt sync", "user", a.UserID, "err", err)
	}
}

var errBusy = errors.New("trakt: another sync of this account is running")

// Syncing says whether someone's account is syncing on this server now.
func (s *Syncer) Syncing(userID int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running[userID]
}

// Sync syncs one person's account now.
func (s *Syncer) Sync(ctx context.Context, userID int64) error {
	c, err := s.Client(ctx)
	if err != nil {
		return err
	}
	ok, err := s.Store.ClaimTrakt(ctx, userID, lease)
	if err != nil {
		return err
	}
	if !ok {
		return errBusy
	}
	s.mu.Lock()
	if s.running == nil {
		s.running = map[int64]bool{}
	}
	s.running[userID] = true
	s.mu.Unlock()
	defer func() {
		s.Store.ReleaseTrakt(context.Background(), userID)
		s.mu.Lock()
		delete(s.running, userID)
		s.mu.Unlock()
	}()
	a, err := s.Store.TraktAccount(ctx, userID)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, lease-time.Minute)
	defer cancel()
	activities, err := s.sync(ctx, c, a)
	msg := ""
	switch {
	case err == nil:
	case errors.Is(err, trakt.ErrSignedOut):
		msg = store.TraktSignedOut
	default:
		msg = err.Error()
	}
	if serr := s.Store.SetTraktSynced(context.Background(), userID, activities, msg); serr != nil && err == nil {
		err = serr
	}
	return err
}

// local is what one title key stands for here: every item with it, and
// what the person did with them taken together.
type local struct {
	items      []store.TraktTitle
	played     bool
	playedAt   int64
	progressAt int64 // the newest progress, played or not
	rating     store.TraktMark
	rated      bool
	listed     bool
	listedAt   int64
}

func gather(titles []store.TraktTitle) map[string]*local {
	out := map[string]*local{}
	for _, t := range titles {
		l := out[t.Key]
		if l == nil {
			l = &local{}
			out[t.Key] = l
		}
		l.items = append(l.items, t)
		if t.ProgressAt > l.progressAt {
			l.progressAt = t.ProgressAt
		}
		if t.Played && t.ProgressAt >= l.playedAt {
			l.played, l.playedAt = true, t.ProgressAt
		}
		if t.Rating > 0 && (!l.rated || t.RatedAt > l.rating.At) {
			l.rated, l.rating = true, store.TraktMark{Value: t.Rating, At: t.RatedAt}
		}
		if t.Listed {
			l.listed = true
			l.listedAt = max(l.listedAt, t.ListedAt)
		}
	}
	return out
}

// sync does the work, returning Trakt's last activities as JSON at the
// end ("" when they weren't read).
func (s *Syncer) sync(ctx context.Context, c *trakt.Client, a store.TraktAccount) (string, error) {
	access, err := s.token(ctx, c, a)
	if err != nil {
		return "", err
	}
	act, err := c.LastActivities(ctx, access)
	if err != nil {
		return "", err
	}
	var before *trakt.Activities
	if a.Activities != "" {
		var b trakt.Activities
		if json.Unmarshal([]byte(a.Activities), &b) == nil {
			before = &b
		}
	}
	titles, err := s.Store.TraktTitles(ctx, a.UserID)
	if err != nil {
		return "", err
	}
	here := gather(titles)
	sent := false

	// Plays.
	state, err := s.Store.TraktState(ctx, a.UserID, "watched")
	if err != nil {
		return "", err
	}
	there := state
	if before == nil || before.Watched() != act.Watched() {
		if there, err = watchedOnTrakt(ctx, c, access); err != nil {
			return "", err
		}
	}
	var plays []string
	playedAt := map[string]int64{}
	for k, l := range here {
		if !l.played || l.items[0].Kind != "movie" && l.items[0].Kind != "episode" {
			continue
		}
		if t, ok := there[k]; !ok || l.playedAt > t.At+int64(sameAs/time.Second) {
			plays = append(plays, k)
			playedAt[k] = l.playedAt
		}
	}
	if a.ImportHistory {
		for k, t := range there {
			l := here[k]
			if l == nil || l.played && l.playedAt >= t.At || l.progressAt >= t.At {
				continue // not here, or watched here since
			}
			for _, it := range l.items {
				if _, err := s.Store.MergeProgress(ctx, a.UserID, store.ProgressEvent{ItemID: it.ID, Played: true, At: t.At}); err != nil {
					return "", err
				}
			}
		}
	}
	if len(plays) > 0 {
		if err := c.AddHistory(ctx, access, build(plays, func(k string) (int, time.Time) { return 0, time.Unix(playedAt[k], 0) }, true)); err != nil {
			return "", err
		}
		sent = true
		for _, k := range plays {
			there[k] = store.TraktMark{Value: 1, At: playedAt[k]}
		}
	}
	if err := s.Store.SetTraktState(ctx, a.UserID, "watched", there); err != nil {
		return "", err
	}

	// Ratings.
	ratingsChanged := before == nil || before.Rated() != act.Rated()
	n, err := s.merge(ctx, c, access, a, "rating", ratingsChanged, a.ImportHistory, here,
		func(l *local) (store.TraktMark, bool) { return l.rating, l.rated },
		func(ctx context.Context) (map[string]store.TraktMark, error) { return ratingsOnTrakt(ctx, c, access) },
		func(ctx context.Context, it store.TraktTitle, m store.TraktMark, on bool) error {
			if !on {
				return s.Store.ClearRating(ctx, a.UserID, it.ID)
			}
			_, err := s.Store.MergeRating(ctx, a.UserID, it.ID, m.Value, m.At)
			return err
		},
		c.Rate, c.Unrate)
	if err != nil {
		return "", err
	}
	sent = sent || n

	// The watch list.
	limited := false
	if a.SyncWatchList {
		listChanged := before == nil || before.Listed() != act.Listed()
		n, err := s.merge(ctx, c, access, a, "watchlist", listChanged, true, here,
			func(l *local) (store.TraktMark, bool) {
				if l.items[0].Kind != "movie" && l.items[0].Kind != "show" {
					return store.TraktMark{}, false
				}
				return store.TraktMark{Value: 1, At: l.listedAt}, l.listed
			},
			func(ctx context.Context) (map[string]store.TraktMark, error) { return listOnTrakt(ctx, c, access) },
			func(ctx context.Context, it store.TraktTitle, m store.TraktMark, on bool) error {
				if !on {
					return s.Store.RemoveFromWatchList(ctx, a.UserID, it.ID)
				}
				return s.Store.AddToWatchList(ctx, a.UserID, it.ID)
			},
			c.List, c.Unlist)
		if errors.Is(err, trakt.ErrAccountLimit) {
			limited = true
		} else if err != nil {
			return "", err
		}
		sent = sent || n
	}

	if sent {
		// Read them again so the next sync doesn't take this one's own
		// changes for changes made on Trakt.
		if again, err := c.LastActivities(ctx, access); err == nil {
			act = again
		}
	}
	js, _ := json.Marshal(act)
	if limited {
		return string(js), errWatchListFull
	}
	return string(js), nil
}

// errWatchListFull means Trakt took no more titles for the watch list: a
// free account's holds only so many.
var errWatchListFull = errors.New("watchlist-full")

// merge syncs ratings or the watch list: each title is compared with what
// sync last saw on Trakt, and the side that changed wins (the newer, when
// both did). Without bring, nothing here changes; changes here still go to
// Trakt. It reports whether it sent anything.
func (s *Syncer) merge(ctx context.Context, c *trakt.Client, access string, a store.TraktAccount, what string, changed, bring bool,
	here map[string]*local,
	mine func(*local) (store.TraktMark, bool),
	fetch func(context.Context) (map[string]store.TraktMark, error),
	apply func(context.Context, store.TraktTitle, store.TraktMark, bool) error,
	add, remove func(context.Context, string, trakt.Changes) error,
) (bool, error) {
	state, err := s.Store.TraktState(ctx, a.UserID, what)
	if err != nil {
		return false, err
	}
	there := state
	if changed {
		if there, err = fetch(ctx); err != nil {
			return false, err
		}
	}
	keys := map[string]bool{}
	for k := range here {
		keys[k] = true
	}
	for k := range there {
		keys[k] = true
	}
	for k := range state {
		keys[k] = true
	}
	same := func(a store.TraktMark, aok bool, b store.TraktMark, bok bool) bool {
		return aok == bok && (!aok || what == "watchlist" || a.Value == b.Value)
	}
	next := map[string]store.TraktMark{}
	var adds, removes []string
	addValue := map[string]store.TraktMark{}
	for k := range keys {
		var l store.TraktMark
		var lok bool
		hereL := here[k]
		if hereL != nil {
			l, lok = mine(hereL)
		}
		t, tok := there[k]
		st, sok := state[k]
		send := func() {
			if lok {
				adds = append(adds, k)
				addValue[k] = l
				next[k] = l
			} else if tok {
				removes = append(removes, k)
			}
		}
		take := func() {
			if tok {
				next[k] = t
			}
			if hereL == nil {
				return
			}
			for _, it := range hereL.items {
				if err == nil {
					err = apply(ctx, it, t, tok)
				}
			}
		}
		switch {
		case hereL == nil:
			// Not in the library: only remember what Trakt has.
			if tok {
				next[k] = t
			}
		case same(l, lok, t, tok):
			if tok {
				next[k] = t
			}
		case !bring:
			// Only send what changed here since it was last sent.
			if !same(l, lok, st, sok) {
				if !lok && !(tok && sok && same(t, tok, st, sok)) {
					// Taken back here, but changed on Trakt since: leave it.
					if tok {
						next[k] = t
					}
					continue
				}
				send()
			} else if tok {
				next[k] = t
			}
		case same(l, lok, st, sok):
			take() // changed on Trakt
		case same(t, tok, st, sok):
			send() // changed here
		case lok && (!tok || l.At >= t.At):
			send()
		default:
			take()
		}
		if err != nil {
			return false, err
		}
	}
	sent := false
	var sendErr error
	if len(adds) > 0 {
		if err := add(ctx, access, build(adds, func(k string) (int, time.Time) { v := addValue[k]; return v.Value, time.Unix(v.At, 0) }, false)); err != nil {
			if !errors.Is(err, trakt.ErrAccountLimit) {
				return false, err
			}
			sendErr = err
			for _, k := range adds {
				if t, ok := there[k]; ok {
					next[k] = t
				} else {
					delete(next, k)
				}
			}
		}
		sent = true
	}
	if len(removes) > 0 {
		if err := remove(ctx, access, build(removes, nil, false)); err != nil {
			return false, err
		}
		sent = true
	}
	if err := s.Store.SetTraktState(ctx, a.UserID, what, next); err != nil {
		return false, err
	}
	return sent, sendErr
}

// ---- what's on Trakt, by title key ----

func watchedOnTrakt(ctx context.Context, c *trakt.Client, access string) (map[string]store.TraktMark, error) {
	out := map[string]store.TraktMark{}
	movies, err := c.WatchedMovies(ctx, access)
	if err != nil {
		return nil, err
	}
	for _, m := range movies {
		if m.Movie.IDs.TMDB > 0 {
			out[store.TraktKey("movie", m.Movie.IDs.TMDB, 0, 0)] = store.TraktMark{Value: 1, At: m.LastWatchedAt.Unix()}
		}
	}
	shows, err := c.WatchedShows(ctx, access)
	if err != nil {
		return nil, err
	}
	for _, sh := range shows {
		if sh.Show.IDs.TMDB <= 0 {
			continue
		}
		for _, se := range sh.Seasons {
			for _, e := range se.Episodes {
				out[store.TraktKey("episode", sh.Show.IDs.TMDB, se.Number, e.Number)] = store.TraktMark{Value: 1, At: e.LastWatchedAt.Unix()}
			}
		}
	}
	return out, nil
}

func ratingsOnTrakt(ctx context.Context, c *trakt.Client, access string) (map[string]store.TraktMark, error) {
	all, err := c.Ratings(ctx, access)
	if err != nil {
		return nil, err
	}
	out := map[string]store.TraktMark{}
	for _, r := range all {
		if r.Rating < 1 || r.Rating > 10 {
			continue
		}
		m := store.TraktMark{Value: r.Rating, At: r.RatedAt.Unix()}
		switch {
		case r.Movie != nil && r.Movie.IDs.TMDB > 0:
			out[store.TraktKey("movie", r.Movie.IDs.TMDB, 0, 0)] = m
		case r.Show == nil || r.Show.IDs.TMDB <= 0:
		case r.Episode != nil:
			out[store.TraktKey("episode", r.Show.IDs.TMDB, r.Episode.Season, r.Episode.Number)] = m
		case r.Season != nil:
			out[store.TraktKey("season", r.Show.IDs.TMDB, r.Season.Number, 0)] = m
		default:
			out[store.TraktKey("show", r.Show.IDs.TMDB, 0, 0)] = m
		}
	}
	return out, nil
}

func listOnTrakt(ctx context.Context, c *trakt.Client, access string) (map[string]store.TraktMark, error) {
	all, err := c.WatchList(ctx, access)
	if err != nil {
		return nil, err
	}
	out := map[string]store.TraktMark{}
	for _, l := range all {
		m := store.TraktMark{Value: 1, At: l.ListedAt.Unix()}
		switch {
		case l.Movie != nil && l.Movie.IDs.TMDB > 0:
			out[store.TraktKey("movie", l.Movie.IDs.TMDB, 0, 0)] = m
		case l.Show != nil && l.Show.IDs.TMDB > 0:
			out[store.TraktKey("show", l.Show.IDs.TMDB, 0, 0)] = m
		}
	}
	return out, nil
}

// parsed is a title key taken apart: kind and the numbers in it.
type parsed struct {
	kind            string
	tmdb            int64
	season, episode int
}

func parse(k string) (parsed, bool) {
	parts := strings.Split(k, ":")
	if len(parts) < 2 {
		return parsed{}, false
	}
	var p parsed
	var err error
	if p.tmdb, err = strconv.ParseInt(parts[1], 10, 64); err != nil {
		return parsed{}, false
	}
	switch {
	case parts[0] == "m" && len(parts) == 2:
		p.kind = "movie"
	case parts[0] == "s" && len(parts) == 2:
		p.kind = "show"
	case parts[0] == "s" && len(parts) == 3:
		p.kind = "season"
		p.season, err = strconv.Atoi(parts[2])
	case parts[0] == "s" && len(parts) == 4:
		p.kind = "episode"
		if p.season, err = strconv.Atoi(parts[2]); err == nil {
			p.episode, err = strconv.Atoi(parts[3])
		}
	default:
		return parsed{}, false
	}
	return p, err == nil
}

// build makes the changes for title keys. value gives each one's rating
// and time (nil for none); played puts the time in watched_at, else in
// rated_at when there's a rating. A show's own rating goes in an entry of
// its own, apart from its seasons' and episodes'.
func build(keys []string, value func(string) (int, time.Time), played bool) trakt.Changes {
	var ch trakt.Changes
	shows := map[int64]*trakt.Show{}
	var order []int64
	show := func(id int64) *trakt.Show {
		if s := shows[id]; s != nil {
			return s
		}
		shows[id] = &trakt.Show{IDs: trakt.IDs{TMDB: id}}
		order = append(order, id)
		return shows[id]
	}
	season := func(sh *trakt.Show, n int) *trakt.Season {
		for i := range sh.Seasons {
			if sh.Seasons[i].Number == n {
				return &sh.Seasons[i]
			}
		}
		sh.Seasons = append(sh.Seasons, trakt.Season{Number: n})
		return &sh.Seasons[len(sh.Seasons)-1]
	}
	stamp := func(k string) (int, *time.Time, *time.Time) {
		if value == nil {
			return 0, nil, nil
		}
		v, at := value(k)
		at = at.UTC()
		if played {
			return 0, &at, nil
		}
		if v > 0 {
			return v, nil, &at
		}
		return 0, nil, nil
	}
	for _, k := range keys {
		p, ok := parse(k)
		if !ok {
			continue
		}
		rating, watched, rated := stamp(k)
		switch p.kind {
		case "movie":
			ch.Movies = append(ch.Movies, trakt.Entry{IDs: trakt.IDs{TMDB: p.tmdb}, WatchedAt: watched, RatedAt: rated, Rating: rating})
		case "show":
			ch.Shows = append(ch.Shows, trakt.Show{IDs: trakt.IDs{TMDB: p.tmdb}, RatedAt: rated, Rating: rating})
		case "season":
			se := season(show(p.tmdb), p.season)
			se.Rating, se.RatedAt = rating, rated
		case "episode":
			se := season(show(p.tmdb), p.season)
			se.Episodes = append(se.Episodes, trakt.Episode{Number: p.episode, WatchedAt: watched, RatedAt: rated, Rating: rating})
		}
	}
	for _, id := range order {
		ch.Shows = append(ch.Shows, *shows[id])
	}
	return ch
}
