package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/yeixio/matinee/internal/metadata"
	"github.com/yeixio/matinee/internal/store"
)

// Scores: once an admin enters an OMDb key under Settings → Content →
// Scores, title pages show what a movie or show scored on IMDb, Rotten
// Tomatoes and Metacritic. Scans look them up by each title's IMDb id (see
// metadata.FetchScores); this is the key.

// SettingOMDbKey holds the OMDb key an admin entered. It wins over
// MATINEE_OMDB_KEY.
const SettingOMDbKey = "omdb_api_key"

// checkIMDbID is a title every OMDb key can look up, to check a key with.
const checkIMDbID = "tt0111161"

// OMDbKey is the key in use: the one saved in Settings, or else fallback
// (from the environment).
func OMDbKey(ctx context.Context, st *store.Store, fallback string) (string, error) {
	key, err := st.Setting(ctx, SettingOMDbKey)
	if key == "" {
		key = fallback
	}
	return key, err
}

// omdbView is GET /integrations/omdb. The key never leaves the server; Hint
// is its last four characters. Source is settings, environment or none.
type omdbView struct {
	Connected bool   `json:"connected"`
	Source    string `json:"source"`
	Hint      string `json:"hint,omitempty"`
}

func (s *Server) getOMDb(w http.ResponseWriter, r *http.Request) {
	saved, err := s.Store.Setting(r.Context(), SettingOMDbKey)
	if err != nil {
		s.serverError(w, err)
		return
	}
	v, key := omdbView{Source: TMDBKeyNone}, saved
	switch {
	case saved != "":
		v.Source = TMDBKeyFromSettings
	case s.OMDbFallback != "":
		v.Source, key = TMDBKeyFromEnvironment, s.OMDbFallback
	}
	v.Connected = key != ""
	if len(key) >= 8 {
		v.Hint = key[len(key)-4:]
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) putOMDb(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Key string `json:"key"`
	}
	if err := readJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	key := strings.TrimSpace(in.Key)
	if key == "" {
		writeError(w, http.StatusBadRequest, "enter the API key")
		return
	}
	if s.OMDb != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		switch _, err := s.OMDb.ScoresWith(ctx, key, checkIMDbID); {
		case errors.Is(err, metadata.ErrOMDbBadKey):
			writeError(w, http.StatusBadRequest, "OMDb didn't accept that key")
			return
		case errors.Is(err, metadata.ErrOMDbLimit):
			// The key works; it's only used up for today.
		case err != nil:
			s.Log.Warn("omdb check", "err", err)
			writeError(w, http.StatusBadGateway, "OMDb couldn't be reached to check the key")
			return
		}
	}
	if err := s.Store.SetSetting(r.Context(), SettingOMDbKey, key); err != nil {
		s.serverError(w, err)
		return
	}
	if s.OnOMDbKey != nil {
		s.OnOMDbKey()
	}
	r.Body = http.NoBody
	s.getOMDb(w, r)
}

func (s *Server) deleteOMDb(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.SetSetting(r.Context(), SettingOMDbKey, ""); err != nil {
		s.serverError(w, err)
		return
	}
	r.Body = http.NoBody
	s.getOMDb(w, r)
}
