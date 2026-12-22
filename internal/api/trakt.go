package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/yeixio/matinee/internal/store"
	"github.com/yeixio/matinee/internal/trakt"
	"github.com/yeixio/matinee/internal/traktsync"
)

// Trakt: an admin registers a Trakt app once, under Settings → Add-ons →
// Trakt (or with MATINEE_TRAKT_CLIENT_ID and MATINEE_TRAKT_CLIENT_SECRET),
// and then each person connects their own Trakt account under Settings →
// You → Trakt, with a code entered on trakt.tv. See internal/traktsync for
// what is synced.

// SettingTraktClientID and SettingTraktClientSecret hold the app an admin
// saved. They win over the environment's.
const (
	SettingTraktClientID     = "trakt_client_id"
	SettingTraktClientSecret = "trakt_client_secret"
)

// TraktApp is the Trakt app in use: the one saved in Settings, or else
// fallback (from the environment).
func TraktApp(ctx context.Context, st *store.Store, fallback trakt.App) (trakt.App, error) {
	id, err := st.Setting(ctx, SettingTraktClientID)
	if err != nil {
		return trakt.App{}, err
	}
	if id == "" {
		return fallback, nil
	}
	secret, err := st.Setting(ctx, SettingTraktClientSecret)
	return trakt.App{ClientID: id, ClientSecret: secret}, err
}

// traktAppView is GET /integrations/trakt. The secret never leaves the
// server; Hint is the client ID's last four characters.
type traktAppView struct {
	Connected bool   `json:"connected"`
	Source    string `json:"source"`
	Hint      string `json:"hint,omitempty"`
	// People is how many people have connected their Trakt account.
	People int `json:"people"`
}

func (s *Server) getTraktApp(w http.ResponseWriter, r *http.Request) {
	id, err := s.Store.Setting(r.Context(), SettingTraktClientID)
	if err != nil {
		s.serverError(w, err)
		return
	}
	v := traktAppView{Source: TMDBKeyNone}
	switch {
	case id != "":
		v.Source = TMDBKeyFromSettings
	case s.TraktFallback.ClientID != "" && s.TraktFallback.ClientSecret != "":
		v.Source, id = TMDBKeyFromEnvironment, s.TraktFallback.ClientID
	}
	v.Connected = id != ""
	if len(id) >= 8 {
		v.Hint = id[len(id)-4:]
	}
	accounts, err := s.Store.TraktAccounts(r.Context())
	if err != nil {
		s.serverError(w, err)
		return
	}
	v.People = len(accounts)
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) putTraktApp(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ClientID     string `json:"clientId"`
		ClientSecret string `json:"clientSecret"`
	}
	if err := readJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	app := trakt.App{ClientID: strings.TrimSpace(in.ClientID), ClientSecret: strings.TrimSpace(in.ClientSecret)}
	if app.ClientID == "" || app.ClientSecret == "" {
		writeError(w, http.StatusBadRequest, "enter the client ID and the client secret")
		return
	}
	if s.Trakt != nil {
		// Asking for a sign-in code checks the client ID; the secret is
		// only checked when someone signs in.
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		switch _, err := s.Trakt.ClientFor(app).StartSignIn(ctx); {
		case errors.Is(err, trakt.ErrBadApp):
			writeError(w, http.StatusBadRequest, "Trakt didn't accept that client ID")
			return
		case err != nil:
			s.Log.Warn("trakt app check", "err", err)
			writeError(w, http.StatusBadGateway, "Trakt couldn't be reached to check the app")
			return
		}
	}
	for k, v := range map[string]string{SettingTraktClientID: app.ClientID, SettingTraktClientSecret: app.ClientSecret} {
		if err := s.Store.SetSetting(r.Context(), k, v); err != nil {
			s.serverError(w, err)
			return
		}
	}
	r.Body = http.NoBody
	s.getTraktApp(w, r)
}

func (s *Server) deleteTraktApp(w http.ResponseWriter, r *http.Request) {
	for _, k := range []string{SettingTraktClientID, SettingTraktClientSecret} {
		if err := s.Store.SetSetting(r.Context(), k, ""); err != nil {
			s.serverError(w, err)
			return
		}
	}
	r.Body = http.NoBody
	s.getTraktApp(w, r)
}

// myTraktView is GET /me/trakt: whether Trakt is set up here, and the
// person's own connection.
type myTraktView struct {
	// Available is false until an admin sets up a Trakt app.
	Available     bool       `json:"available"`
	Connected     bool       `json:"connected"`
	Username      string     `json:"username,omitempty"`
	ImportHistory bool       `json:"importHistory"`
	SyncWatchList bool       `json:"syncWatchList"`
	SyncedAt      *time.Time `json:"syncedAt,omitempty"`
	Syncing       bool       `json:"syncing,omitempty"`
	// Error is why the last sync failed: signed-out (connect again),
	// watchlist-full (a free Trakt account's watch list is full), or
	// another message.
	Error string `json:"error,omitempty"`
	// SignIn is a sign-in started on this server: the code to enter, and
	// its state (waiting, connected, expired, denied, bad-app).
	SignIn *traktsync.SignIn `json:"signIn,omitempty"`
}

func traktPerson(w http.ResponseWriter, r *http.Request) (store.User, bool) {
	u := currentUser(r)
	if u.Guest {
		writeError(w, http.StatusForbidden, "sign in to connect Trakt")
		return u, false
	}
	return u, true
}

func (s *Server) myTrakt(ctx context.Context, userID int64) (myTraktView, error) {
	v := myTraktView{ImportHistory: true, SyncWatchList: true}
	if s.Trakt == nil {
		return v, nil
	}
	_, err := s.Trakt.Client(ctx)
	v.Available = err == nil
	a, err := s.Store.TraktAccount(ctx, userID)
	switch {
	case err == nil:
		v.Connected, v.Username, v.ImportHistory, v.SyncWatchList, v.Error = true, a.Username, a.ImportHistory, a.SyncWatchList, a.Error
		if !a.SyncedAt.IsZero() {
			v.SyncedAt = &a.SyncedAt
		}
		v.Syncing = s.Trakt.Syncing(userID)
	case !errors.Is(err, store.ErrNotFound):
		return v, err
	}
	if si, ok := s.Trakt.SignInState(userID); ok && (si.State != "connected" || v.Connected) {
		v.SignIn = &si
	}
	return v, nil
}

func (s *Server) getMyTrakt(w http.ResponseWriter, r *http.Request) {
	u, ok := traktPerson(w, r)
	if !ok {
		return
	}
	v, err := s.myTrakt(r.Context(), u.ID)
	if err != nil {
		s.serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// startTraktSignIn gets a code for the person to enter on trakt.tv; the
// server waits for it and connects the account when it's entered.
func (s *Server) startTraktSignIn(w http.ResponseWriter, r *http.Request) {
	u, ok := traktPerson(w, r)
	if !ok {
		return
	}
	if s.Trakt == nil {
		writeError(w, http.StatusNotFound, "Trakt isn't set up on this server")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	switch _, err := s.Trakt.StartSignIn(ctx, u.ID); {
	case errors.Is(err, traktsync.ErrNoApp):
		writeError(w, http.StatusConflict, "Trakt isn't set up on this server")
		return
	case errors.Is(err, trakt.ErrBadApp):
		writeError(w, http.StatusBadGateway, "Trakt didn't accept this server's Trakt app")
		return
	case err != nil:
		s.Log.Warn("trakt sign-in", "err", err)
		writeError(w, http.StatusBadGateway, "Trakt couldn't be reached")
		return
	}
	s.getMyTrakt(w, r)
}

func (s *Server) cancelTraktSignIn(w http.ResponseWriter, r *http.Request) {
	u, ok := traktPerson(w, r)
	if !ok {
		return
	}
	if s.Trakt != nil {
		s.Trakt.CancelSignIn(u.ID)
	}
	s.getMyTrakt(w, r)
}

// putMyTrakt changes what is synced: {"importHistory": bool,
// "syncWatchList": bool}.
func (s *Server) putMyTrakt(w http.ResponseWriter, r *http.Request) {
	u, ok := traktPerson(w, r)
	if !ok {
		return
	}
	var in struct {
		ImportHistory *bool `json:"importHistory"`
		SyncWatchList *bool `json:"syncWatchList"`
	}
	if err := readJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	a, err := s.Store.TraktAccount(r.Context(), u.ID)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "connect Trakt first")
		return
	}
	if err != nil {
		s.serverError(w, err)
		return
	}
	imp, list := a.ImportHistory, a.SyncWatchList
	if in.ImportHistory != nil {
		imp = *in.ImportHistory
	}
	if in.SyncWatchList != nil {
		list = *in.SyncWatchList
	}
	if err := s.Store.SetTraktOptions(r.Context(), u.ID, imp, list); err != nil {
		s.serverError(w, err)
		return
	}
	s.Trakt.SyncSoon(u.ID, 0)
	r.Body = http.NoBody
	s.getMyTrakt(w, r)
}

// syncMyTrakt syncs the person's account straight away, in the background.
func (s *Server) syncMyTrakt(w http.ResponseWriter, r *http.Request) {
	u, ok := traktPerson(w, r)
	if !ok {
		return
	}
	if _, err := s.Store.TraktAccount(r.Context(), u.ID); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "connect Trakt first")
		return
	} else if err != nil {
		s.serverError(w, err)
		return
	}
	s.Trakt.SyncSoon(u.ID, 0)
	w.WriteHeader(http.StatusAccepted)
}

// disconnectMyTrakt signs the server out of the person's Trakt account.
// What was synced stays on both sides.
func (s *Server) disconnectMyTrakt(w http.ResponseWriter, r *http.Request) {
	u, ok := traktPerson(w, r)
	if !ok {
		return
	}
	if s.Trakt != nil {
		if err := s.Trakt.Disconnect(r.Context(), u.ID); err != nil {
			s.serverError(w, err)
			return
		}
	}
	s.getMyTrakt(w, r)
}

// traktChanged tells Trakt sync that someone changed what they watched,
// rated or listed here.
func (s *Server) traktChanged(r *http.Request) {
	if s.Trakt != nil {
		s.Trakt.Changed(r.Context(), currentUser(r).ID)
	}
}
