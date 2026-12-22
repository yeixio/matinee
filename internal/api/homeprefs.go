package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
)

// homePrefs are a person's choices for their Home page. Like their playback
// choices, they follow the person to every device.
type homePrefs struct {
	// HideWatchedRecent leaves titles they've watched out of the Recently
	// added rows: movies they've watched, and shows whose newly added
	// episodes they've all seen (see store.RecentlyAdded). Off by default.
	HideWatchedRecent bool `json:"hideWatchedRecent"`
}

func userHomeKey(userID int64) string { return "home:user:" + strconv.FormatInt(userID, 10) }

func (s *Server) myHome(r *http.Request) (homePrefs, error) {
	return s.homeChoices(r.Context(), currentUser(r).ID)
}

func (s *Server) homeChoices(ctx context.Context, userID int64) (homePrefs, error) {
	var p homePrefs
	raw, err := s.Store.Setting(ctx, userHomeKey(userID))
	if err != nil {
		return p, err
	}
	if raw != "" && json.Unmarshal([]byte(raw), &p) != nil {
		p = homePrefs{}
	}
	return p, nil
}

func (s *Server) getMyHome(w http.ResponseWriter, r *http.Request) {
	p, err := s.myHome(r)
	if err != nil {
		s.serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// putMyHome changes the choices sent and keeps the rest.
func (s *Server) putMyHome(w http.ResponseWriter, r *http.Request) {
	p, err := s.myHome(r)
	if err != nil {
		s.serverError(w, err)
		return
	}
	if err := readJSON(r, &p); err != nil {
		writeError(w, http.StatusBadRequest, "bad request")
		return
	}
	raw, _ := json.Marshal(p)
	if err := s.Store.SetSetting(r.Context(), userHomeKey(currentUser(r).ID), string(raw)); err != nil {
		s.serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}
