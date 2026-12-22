// Package trakt talks to Trakt (trakt.tv), where many people keep a record
// of what they've watched across every device and service. Each person
// signs in with their own Trakt account, with a code shown on screen (the
// device flow), using an app that the server's admin registers on Trakt.
// The tokens stay on the server; nothing goes through anyone else's.
//
// Only what sync needs is here: signing in, what changed lately, watched
// history, ratings, the watch list, and scrobbling plays as they happen.
package trakt

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yeixio/matinee/internal/version"
)

// BaseURL is Trakt's API; tests and the docs' screenshot server point
// clients elsewhere.
var BaseURL = "https://api.trakt.tv"

// OOB is the redirect address apps without a web page of their own
// register; device sign-in doesn't use it, but Trakt's app form needs one.
const OOB = "urn:ietf:wg:oauth:2.0:oob"

var (
	// ErrPending means the person hasn't entered the code yet.
	ErrPending = errors.New("trakt: waiting for the code to be entered")
	// ErrSlowDown means the code is being checked too often.
	ErrSlowDown = errors.New("trakt: checking too often")
	// ErrExpired means the code ran out before it was entered.
	ErrExpired = errors.New("trakt: the code ran out")
	// ErrDenied means the person turned the sign-in down on Trakt.
	ErrDenied = errors.New("trakt: the sign-in was turned down")
	// ErrBadApp means Trakt didn't accept the app's client ID or secret.
	ErrBadApp = errors.New("trakt: the app's client ID or secret was turned down")
	// ErrSignedOut means the person's sign-in no longer works (revoked on
	// Trakt, or its refresh token ran out): they need to connect again.
	ErrSignedOut = errors.New("trakt: the sign-in no longer works")
	// ErrAccountLimit means the account is at a limit of its plan, such as
	// the number of titles a free account's watch list can hold.
	ErrAccountLimit = errors.New("trakt: the account is at its plan's limit")
)

// App is the app an admin registered on Trakt.
type App struct {
	ClientID     string
	ClientSecret string
}

// Client calls Trakt for one app.
type Client struct {
	App  App
	Base string
	HTTP *http.Client
	// Wait is how long to leave between changes (POSTs) for one person:
	// Trakt allows one a second.
	Wait time.Duration

	mu   sync.Mutex
	last map[string]time.Time // last POST by token
}

func New(app App) *Client {
	return &Client{App: app, Base: BaseURL, HTTP: &http.Client{Timeout: 30 * time.Second}, Wait: time.Second}
}

// Token is a person's sign-in. Trakt's access tokens last a day; the
// refresh token gets a new pair.
type Token struct {
	Access    string
	Refresh   string
	ExpiresAt time.Time
}

type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int64  `json:"expires_in"`
	CreatedAt    int64  `json:"created_at"`
}

func (t tokenResponse) token() Token {
	created := time.Now()
	if t.CreatedAt > 0 {
		created = time.Unix(t.CreatedAt, 0)
	}
	return Token{Access: t.AccessToken, Refresh: t.RefreshToken, ExpiresAt: created.Add(time.Duration(t.ExpiresIn) * time.Second)}
}

// StatusError is an answer Trakt gave that isn't one of the errors above.
type StatusError struct {
	Status int
	Body   string
}

func (e *StatusError) Error() string {
	if e.Body != "" {
		return fmt.Sprintf("trakt: %d %s", e.Status, e.Body)
	}
	return fmt.Sprintf("trakt: %d", e.Status)
}

// RetryError means Trakt asked to come back later (429 or 503).
type RetryError struct{ After time.Duration }

func (e *RetryError) Error() string { return fmt.Sprintf("trakt: busy, try again in %s", e.After) }

func (c *Client) do(ctx context.Context, method, path, access string, body, out any) (http.Header, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	if method == http.MethodPost && access != "" {
		if err := c.pace(ctx, access); err != nil {
			return nil, err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.Base, "/")+path, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("trakt-api-version", "2")
	req.Header.Set("trakt-api-key", c.App.ClientID)
	// Trakt's firewall turns away requests that don't say what they are.
	req.Header.Set("User-Agent", "Matinee/"+version.Version)
	if access != "" {
		req.Header.Set("Authorization", "Bearer "+access)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		if out != nil && len(data) > 0 {
			if err := json.Unmarshal(data, out); err != nil {
				return resp.Header, fmt.Errorf("trakt: reading %s: %w", path, err)
			}
		}
		return resp.Header, nil
	case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable:
		after := 10 * time.Second
		if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && s > 0 {
			after = time.Duration(s) * time.Second
		}
		return resp.Header, &RetryError{After: after}
	case resp.StatusCode == 420:
		return resp.Header, ErrAccountLimit
	case resp.StatusCode == http.StatusUnauthorized && access != "":
		return resp.Header, ErrSignedOut
	}
	msg := strings.TrimSpace(string(data))
	if len(msg) > 200 || strings.HasPrefix(msg, "<") {
		msg = ""
	}
	return resp.Header, &StatusError{Status: resp.StatusCode, Body: msg}
}

// pace leaves Wait between one person's changes.
func (c *Client) pace(ctx context.Context, access string) error {
	c.mu.Lock()
	if c.last == nil {
		c.last = map[string]time.Time{}
	}
	next := c.last[access].Add(c.Wait)
	now := time.Now()
	if next.Before(now) {
		next = now
	}
	c.last[access] = next
	c.mu.Unlock()
	if d := time.Until(next); d > 0 {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
	return nil
}

// ---- signing in ----

// DeviceCode is a code for the person to enter at VerificationURL.
type DeviceCode struct {
	DeviceCode      string `json:"device_code"`
	UserCode        string `json:"user_code"`
	VerificationURL string `json:"verification_url"`
	ExpiresIn       int    `json:"expires_in"`
	Interval        int    `json:"interval"`
}

// StartSignIn gets a code for someone to enter on Trakt.
func (c *Client) StartSignIn(ctx context.Context) (DeviceCode, error) {
	var d DeviceCode
	_, err := c.do(ctx, http.MethodPost, "/oauth/device/code", "", map[string]string{"client_id": c.App.ClientID}, &d)
	var se *StatusError
	if errors.As(err, &se) && (se.Status == http.StatusUnauthorized || se.Status == http.StatusForbidden || se.Status == http.StatusNotFound) {
		return d, ErrBadApp
	}
	if d.Interval <= 0 {
		d.Interval = 5
	}
	return d, err
}

// CheckSignIn asks whether the code was entered yet: a Token once it has,
// else ErrPending, ErrSlowDown, ErrExpired, ErrDenied or ErrBadApp.
func (c *Client) CheckSignIn(ctx context.Context, deviceCode string) (Token, error) {
	var t tokenResponse
	_, err := c.do(ctx, http.MethodPost, "/oauth/device/token", "", map[string]string{
		"code": deviceCode, "client_id": c.App.ClientID, "client_secret": c.App.ClientSecret,
	}, &t)
	var se *StatusError
	var re *RetryError
	switch {
	case err == nil:
		return t.token(), nil
	case errors.As(err, &re):
		return Token{}, ErrSlowDown
	case errors.As(err, &se):
		switch se.Status {
		case http.StatusBadRequest:
			return Token{}, ErrPending
		case http.StatusGone, http.StatusConflict:
			return Token{}, ErrExpired
		case http.StatusTeapot:
			return Token{}, ErrDenied
		case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound:
			// 404 is "invalid device code", which for a code Trakt just
			// gave out means the app's ID or secret doesn't match it.
			return Token{}, ErrBadApp
		}
	}
	return Token{}, err
}

// Refresh trades a refresh token for a new sign-in.
func (c *Client) Refresh(ctx context.Context, refresh string) (Token, error) {
	var t tokenResponse
	_, err := c.do(ctx, http.MethodPost, "/oauth/token", "", map[string]string{
		"refresh_token": refresh, "client_id": c.App.ClientID, "client_secret": c.App.ClientSecret,
		"redirect_uri": OOB, "grant_type": "refresh_token",
	}, &t)
	var se *StatusError
	if errors.As(err, &se) && (se.Status == http.StatusBadRequest || se.Status == http.StatusUnauthorized) {
		return Token{}, ErrSignedOut
	}
	return t.token(), err
}

// Revoke signs a token out on Trakt.
func (c *Client) Revoke(ctx context.Context, access string) error {
	_, err := c.do(ctx, http.MethodPost, "/oauth/revoke", "", map[string]string{
		"token": access, "client_id": c.App.ClientID, "client_secret": c.App.ClientSecret,
	}, nil)
	return err
}

// Settings is who a token belongs to.
type Settings struct {
	User struct {
		Username string `json:"username"`
		Name     string `json:"name"`
		VIP      bool   `json:"vip"`
		IDs      struct {
			Slug string `json:"slug"`
		} `json:"ids"`
	} `json:"user"`
}

func (c *Client) Settings(ctx context.Context, access string) (Settings, error) {
	var s Settings
	_, err := c.do(ctx, http.MethodGet, "/users/settings", access, nil, &s)
	return s, err
}

// ---- what's there ----

// IDs are a title's ids on Trakt and elsewhere. Matinee matches by TMDB.
type IDs struct {
	Trakt int64  `json:"trakt,omitempty"`
	Slug  string `json:"slug,omitempty"`
	IMDb  string `json:"imdb,omitempty"`
	TMDB  int64  `json:"tmdb,omitempty"`
	TVDB  int64  `json:"tvdb,omitempty"`
}

// Title is a movie or show.
type Title struct {
	Title string `json:"title,omitempty"`
	Year  int    `json:"year,omitempty"`
	IDs   IDs    `json:"ids"`
}

// Activities says when each kind of thing last changed on an account.
type Activities struct {
	All    time.Time `json:"all"`
	Movies struct {
		WatchedAt     time.Time `json:"watched_at"`
		RatedAt       time.Time `json:"rated_at"`
		WatchlistedAt time.Time `json:"watchlisted_at"`
	} `json:"movies"`
	Episodes struct {
		WatchedAt time.Time `json:"watched_at"`
		RatedAt   time.Time `json:"rated_at"`
	} `json:"episodes"`
	Shows struct {
		RatedAt       time.Time `json:"rated_at"`
		WatchlistedAt time.Time `json:"watchlisted_at"`
	} `json:"shows"`
	Seasons struct {
		RatedAt time.Time `json:"rated_at"`
	} `json:"seasons"`
}

// Watched, Rated and Listed are the dates each kind last changed.
func (a Activities) Watched() string {
	return a.Movies.WatchedAt.String() + "|" + a.Episodes.WatchedAt.String()
}
func (a Activities) Rated() string {
	return a.Movies.RatedAt.String() + "|" + a.Shows.RatedAt.String() + "|" + a.Seasons.RatedAt.String() + "|" + a.Episodes.RatedAt.String()
}
func (a Activities) Listed() string {
	return a.Movies.WatchlistedAt.String() + "|" + a.Shows.WatchlistedAt.String()
}

func (c *Client) LastActivities(ctx context.Context, access string) (Activities, error) {
	var a Activities
	_, err := c.do(ctx, http.MethodGet, "/sync/last_activities", access, nil, &a)
	return a, err
}

// WatchedMovie is a movie in someone's history.
type WatchedMovie struct {
	Plays         int       `json:"plays"`
	LastWatchedAt time.Time `json:"last_watched_at"`
	Movie         Title     `json:"movie"`
}

// WatchedShow is a show in someone's history, with each episode watched.
type WatchedShow struct {
	Show    Title `json:"show"`
	Seasons []struct {
		Number   int `json:"number"`
		Episodes []struct {
			Number        int       `json:"number"`
			Plays         int       `json:"plays"`
			LastWatchedAt time.Time `json:"last_watched_at"`
		} `json:"episodes"`
	} `json:"seasons"`
}

func (c *Client) WatchedMovies(ctx context.Context, access string) ([]WatchedMovie, error) {
	var out []WatchedMovie
	_, err := c.do(ctx, http.MethodGet, "/sync/watched/movies", access, nil, &out)
	return out, err
}

func (c *Client) WatchedShows(ctx context.Context, access string) ([]WatchedShow, error) {
	var out []WatchedShow
	_, err := c.do(ctx, http.MethodGet, "/sync/watched/shows", access, nil, &out)
	return out, err
}

// Rated is one rating: of a movie, a show, a season (Season set) or an
// episode (Episode set), with Show the show for the last two.
type Rated struct {
	RatedAt time.Time `json:"rated_at"`
	Rating  int       `json:"rating"`
	Type    string    `json:"type"`
	Movie   *Title    `json:"movie,omitempty"`
	Show    *Title    `json:"show,omitempty"`
	Season  *struct {
		Number int `json:"number"`
	} `json:"season,omitempty"`
	Episode *struct {
		Season int `json:"season"`
		Number int `json:"number"`
	} `json:"episode,omitempty"`
}

// Ratings lists every rating someone made.
func (c *Client) Ratings(ctx context.Context, access string) ([]Rated, error) {
	var out []Rated
	_, err := c.do(ctx, http.MethodGet, "/sync/ratings", access, nil, &out)
	return out, err
}

// Listed is a movie or show on someone's watch list.
type Listed struct {
	ListedAt time.Time `json:"listed_at"`
	Type     string    `json:"type"`
	Movie    *Title    `json:"movie,omitempty"`
	Show     *Title    `json:"show,omitempty"`
}

// WatchList lists the movies and shows on someone's watch list.
func (c *Client) WatchList(ctx context.Context, access string) ([]Listed, error) {
	var out []Listed
	for _, kind := range []string{"movies", "shows"} {
		for page := 1; page <= 100; page++ {
			var some []Listed
			h, err := c.do(ctx, http.MethodGet, fmt.Sprintf("/sync/watchlist/%s?page=%d&limit=1000", kind, page), access, nil, &some)
			if err != nil {
				return nil, err
			}
			out = append(out, some...)
			pages, _ := strconv.Atoi(h.Get("X-Pagination-Page-Count"))
			if page >= pages {
				break
			}
		}
	}
	return out, nil
}

// ---- changes ----

// Changes are movies and shows to add to history, rate, or put on or take
// off the watch list. Seasons and episodes go under their show.
type Changes struct {
	Movies []Entry `json:"movies,omitempty"`
	Shows  []Show  `json:"shows,omitempty"`
}

// Entry is a movie, or a show itself, in Changes.
type Entry struct {
	IDs       IDs        `json:"ids"`
	WatchedAt *time.Time `json:"watched_at,omitempty"`
	RatedAt   *time.Time `json:"rated_at,omitempty"`
	Rating    int        `json:"rating,omitempty"`
}

// Show is a show in Changes, with its seasons and episodes.
type Show struct {
	IDs     IDs        `json:"ids"`
	RatedAt *time.Time `json:"rated_at,omitempty"`
	Rating  int        `json:"rating,omitempty"`
	Seasons []Season   `json:"seasons,omitempty"`
}

type Season struct {
	Number   int        `json:"number"`
	RatedAt  *time.Time `json:"rated_at,omitempty"`
	Rating   int        `json:"rating,omitempty"`
	Episodes []Episode  `json:"episodes,omitempty"`
}

type Episode struct {
	Number    int        `json:"number"`
	WatchedAt *time.Time `json:"watched_at,omitempty"`
	RatedAt   *time.Time `json:"rated_at,omitempty"`
	Rating    int        `json:"rating,omitempty"`
}

// Size is how many things the changes hold.
func (c Changes) Size() int {
	n := len(c.Movies)
	for _, s := range c.Shows {
		n++
		for _, se := range s.Seasons {
			n += 1 + len(se.Episodes)
		}
	}
	return n
}

// chunks splits changes so no request carries more than about max things.
func (c Changes) chunks(max int) []Changes {
	var out []Changes
	cur, n := Changes{}, 0
	flush := func() {
		if n > 0 {
			out = append(out, cur)
		}
		cur, n = Changes{}, 0
	}
	for _, m := range c.Movies {
		if n >= max {
			flush()
		}
		cur.Movies = append(cur.Movies, m)
		n++
	}
	for _, s := range c.Shows {
		size := Changes{Shows: []Show{s}}.Size()
		if n > 0 && n+size > max {
			flush()
		}
		cur.Shows = append(cur.Shows, s)
		n += size
	}
	flush()
	return out
}

func (c *Client) send(ctx context.Context, path, access string, ch Changes) error {
	for _, part := range ch.chunks(500) {
		if _, err := c.do(ctx, http.MethodPost, path, access, part, nil); err != nil {
			return err
		}
	}
	return nil
}

// AddHistory adds plays to someone's history, each at its WatchedAt.
func (c *Client) AddHistory(ctx context.Context, access string, ch Changes) error {
	return c.send(ctx, "/sync/history", access, ch)
}

// Rate saves ratings, each from 1 to 10.
func (c *Client) Rate(ctx context.Context, access string, ch Changes) error {
	return c.send(ctx, "/sync/ratings", access, ch)
}

// Unrate takes ratings back.
func (c *Client) Unrate(ctx context.Context, access string, ch Changes) error {
	return c.send(ctx, "/sync/ratings/remove", access, ch)
}

// List puts movies and shows on the watch list.
func (c *Client) List(ctx context.Context, access string, ch Changes) error {
	return c.send(ctx, "/sync/watchlist", access, ch)
}

// Unlist takes movies and shows off the watch list.
func (c *Client) Unlist(ctx context.Context, access string, ch Changes) error {
	return c.send(ctx, "/sync/watchlist/remove", access, ch)
}

// ---- scrobbling ----

// Playing is what's being played: a movie, or an episode of a show by
// its season and number.
type Playing struct {
	Movie   *Title
	Show    *Title
	Season  int
	Episode int
}

// Scrobble says a play started, paused or stopped ("start", "pause",
// "stop") at progress percent. Stopping past 80% adds the play to history.
func (c *Client) Scrobble(ctx context.Context, access, action string, p Playing, progress float64) error {
	body := map[string]any{"progress": progress}
	if p.Movie != nil {
		body["movie"] = p.Movie
	} else {
		body["show"] = p.Show
		body["episode"] = map[string]int{"season": p.Season, "number": p.Episode}
	}
	_, err := c.do(ctx, http.MethodPost, "/scrobble/"+action, access, body, nil)
	var se *StatusError
	if errors.As(err, &se) && se.Status == http.StatusConflict {
		return nil // the same play was just scrobbled
	}
	return err
}
