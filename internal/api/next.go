package api

import (
	"cmp"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/yeixio/matinee/internal/store"
)

// Auto-play: when an episode's credits start (or near its end), players
// show an "Up next" card for the next episode with a countdown, or after a
// show's last episode a similar title. When a movie's credits start (or a
// show's last episode's), they offer a few titles from the library instead.
// Each person picks whether that happens and whether to skip the countdown;
// see docs/autoplay.md.

type nextView struct {
	// Next is the episode to play next, crossing into the next season.
	Next *store.Item `json:"next,omitempty"`
	// Similar is offered instead after a show's last episode. It's a movie
	// or show, so players open its page rather than play it.
	Similar *store.Item `json:"similar,omitempty"`
	// Picks are up to six titles to suggest after a movie or a show's last
	// episode, best first: the next film in its collection, then related
	// titles the person hasn't watched. Players open a pick's page; nothing
	// plays by itself. Left out when the person turned suggestions off.
	Picks []store.Item `json:"picks,omitempty"`
}

func (s *Server) itemNext(w http.ResponseWriter, r *http.Request) {
	it, ok := s.loadItem(w, r)
	if !ok {
		return
	}
	ctx, user := r.Context(), currentUser(r)
	v := nextView{}
	if from := r.URL.Query().Get("shuffle"); from != "" {
		s.shuffleNext(w, r, it, from)
		return
	}
	var next store.Item
	var err error
	if it.Kind == "podcastEpisode" {
		next, err = s.Store.NextPodcastEpisode(ctx, user.ID, it, today().AddDate(0, 0, -newEpisodeDays).Unix())
	} else {
		next, err = s.Store.NextEpisode(ctx, user.ID, it)
	}
	switch {
	case err == nil:
		v.Next = &next
	case !errors.Is(err, store.ErrNotFound):
		s.serverError(w, err)
		return
	case it.Kind == "episode":
		if show, ok := s.showOf(r, it); ok {
			similar, err := s.Store.Similar(ctx, user.ID, show)
			if err == nil {
				v.Similar = &similar
			} else if !errors.Is(err, store.ErrNotFound) {
				s.serverError(w, err)
				return
			}
			if v.Picks, err = s.endPicks(r, show); err != nil {
				s.serverError(w, err)
				return
			}
		}
	case it.Kind == "movie":
		if v.Picks, err = s.endPicks(r, it); err != nil {
			s.serverError(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, v)
}

// shuffleNext answers GET /items/{id}/next?shuffle={show or season id}: a
// shuffle of a show or season, playing on and on, picks its next episode at
// random. played lists episodes it played lately, comma-separated, so they
// don't come again until the rest have.
func (s *Server) shuffleNext(w http.ResponseWriter, r *http.Request, ep store.Item, from string) {
	ctx, user := r.Context(), currentUser(r)
	id, err := strconv.ParseInt(from, 10, 64)
	if err != nil || ep.Kind != "episode" || ep.ParentID == nil {
		writeError(w, http.StatusBadRequest, "shuffle is the id of the episode's show or season")
		return
	}
	container, err := s.Store.Item(ctx, user.ID, id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "item not found")
		return
	}
	if err != nil {
		s.serverError(w, err)
		return
	}
	inIt := container.ID == *ep.ParentID
	if !inIt && container.Kind == "show" {
		show, ok := s.showOf(r, ep)
		inIt = ok && show.ID == container.ID
	}
	if !inIt {
		writeError(w, http.StatusBadRequest, "shuffle is the id of the episode's show or season")
		return
	}
	var played []int64
	for _, p := range strings.Split(r.URL.Query().Get("played"), ",") {
		if n, err := strconv.ParseInt(strings.TrimSpace(p), 10, 64); err == nil {
			played = append(played, n)
		}
	}
	v := nextView{}
	next, err := s.Store.ShuffleEpisode(ctx, user.ID, container, ep.ID, played)
	switch {
	case err == nil:
		v.Next = &next
	case !errors.Is(err, store.ErrNotFound):
		s.serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// shuffleStart answers GET /items/{id}/shuffle for a show or season: the
// episode a shuffle of it starts with, at random. Players then play it with
// GET /items/{episode}/next?shuffle={id} for each one after.
func (s *Server) shuffleStart(w http.ResponseWriter, r *http.Request) {
	it, ok := s.loadItem(w, r)
	if !ok {
		return
	}
	if it.Kind != "show" && it.Kind != "season" {
		writeError(w, http.StatusBadRequest, "only a show or a season shuffles")
		return
	}
	ep, err := s.Store.ShuffleEpisode(r.Context(), currentUser(r).ID, it, 0, nil)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "no episodes to play")
		return
	}
	if err != nil {
		s.serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ep)
}

// endPicks are the titles to suggest at the end of a movie or show, unless
// the person turned that off.
func (s *Server) endPicks(r *http.Request, it store.Item) ([]store.Item, error) {
	p, err := s.myPlayback(r)
	if err != nil || !p.SuggestPicks {
		return nil, err
	}
	// Another version of a movie has the details and collection of the first.
	if it.VersionOf != nil {
		if first, err := s.Store.Item(r.Context(), currentUser(r).ID, *it.VersionOf); err == nil {
			it = first
		}
	}
	return s.Store.EndPicks(r.Context(), currentUser(r).ID, it, store.PicksLimit)
}

// showOf finds an episode's show: its season's parent.
func (s *Server) showOf(r *http.Request, ep store.Item) (store.Item, bool) {
	ctx, user := r.Context(), currentUser(r)
	if ep.ParentID == nil {
		return store.Item{}, false
	}
	season, err := s.Store.Item(ctx, user.ID, *ep.ParentID)
	if err != nil || season.ParentID == nil {
		return store.Item{}, false
	}
	show, err := s.Store.Item(ctx, user.ID, *season.ParentID)
	return show, err == nil && show.Kind == "show"
}

// playbackPrefs are a person's auto-play choices. They follow the person to
// every device; on the home network without signing in that's the shared
// Home account (or the picked profile).
type playbackPrefs struct {
	// AutoPlay offers the next episode with a countdown. On by default.
	AutoPlay bool `json:"autoPlay"`
	// Binge skips the countdown: the next episode starts as soon as the
	// credits do (or the episode ends). Only matters with AutoPlay on.
	Binge bool `json:"binge"`
	// SkipIntros jumps past an episode's intro by itself, instead of
	// offering a Skip intro button. Off by default.
	SkipIntros bool `json:"skipIntros"`
	// PodcastsPlayOn plays the next podcast episode when one ends (see
	// store.NextPodcastEpisode). On by default.
	PodcastsPlayOn bool `json:"podcastsPlayOn"`
	// SuggestPicks offers a few titles from the library when a movie's (or a
	// show's last episode's) credits start. On by default.
	SuggestPicks bool `json:"suggestPicks"`
	// Subtitles are when subtitles come on and how they look. Missing means
	// the app's defaults (forced lines only, in the app's language).
	Subtitles *subtitlePrefs `json:"subtitles,omitempty"`
	// Spoilers hides what's in episodes the person hasn't watched: off
	// (or empty), pictures (blur their pictures), or all (blur pictures
	// and hide descriptions, titles and chapter names). The apps do the
	// hiding; the server only keeps the choice. Always sent (off until
	// changed), so apps know the server has it.
	Spoilers string `json:"spoilers"`
	// VolumeBoost is the Volume boost videos start with: off, auto, or dB
	// (see boost.go). Always sent, so apps know the server has it.
	VolumeBoost string `json:"volumeBoost"`
}

// spoilerChoices are the ways of hiding spoilers the apps know.
var spoilerChoices = []string{"", "off", "pictures", "all"}

// subtitlePrefs are a person's subtitle choices, the same on every app.
type subtitlePrefs struct {
	// Mode is off, forced (only forced lines), always, or foreign (when the
	// sound isn't in one of Languages).
	Mode string `json:"mode"`
	// Languages are wanted in this order; empty means the app's language.
	Languages  []string `json:"languages,omitempty"`
	Size       string   `json:"size,omitempty"`       // small, medium, large, huge
	Color      string   `json:"color,omitempty"`      // white, yellow, cyan, green
	Edge       string   `json:"edge,omitempty"`       // shadow, outline, none
	Background *int     `json:"background,omitempty"` // how solid the box is, 0-100
	Position   string   `json:"position,omitempty"`   // bottom, raised
}

var subtitleChoices = map[string][]string{
	"mode":     {"off", "forced", "always", "foreign"},
	"size":     {"", "small", "medium", "large", "huge"},
	"color":    {"", "white", "yellow", "cyan", "green"},
	"edge":     {"", "shadow", "outline", "none"},
	"position": {"", "bottom", "raised"},
}

var languageTagRe = regexp.MustCompile(`^[a-zA-Z]{2,3}([-_][a-zA-Z0-9]{2,8})?$`)

// valid says whether every choice is one the apps know.
func (p *subtitlePrefs) valid() bool {
	for k, v := range map[string]string{"mode": p.Mode, "size": p.Size, "color": p.Color, "edge": p.Edge, "position": p.Position} {
		if !slices.Contains(subtitleChoices[k], v) {
			return false
		}
	}
	if p.Background != nil && (*p.Background < 0 || *p.Background > 100) {
		return false
	}
	if len(p.Languages) > 10 {
		return false
	}
	for _, l := range p.Languages {
		if !languageTagRe.MatchString(l) {
			return false
		}
	}
	return true
}

var defaultPlayback = playbackPrefs{AutoPlay: true, PodcastsPlayOn: true, SuggestPicks: true, VolumeBoost: "off", Spoilers: "off"}

func userPlaybackKey(userID int64) string { return "playback:user:" + strconv.FormatInt(userID, 10) }

func (s *Server) myPlayback(r *http.Request) (playbackPrefs, error) {
	raw, err := s.Store.Setting(r.Context(), userPlaybackKey(currentUser(r).ID))
	if err != nil {
		return defaultPlayback, err
	}
	p := defaultPlayback
	if raw != "" && json.Unmarshal([]byte(raw), &p) != nil {
		p = defaultPlayback
	}
	return p, nil
}

func (s *Server) getMyPlayback(w http.ResponseWriter, r *http.Request) {
	p, err := s.myPlayback(r)
	if err != nil {
		s.serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// putMyPlayback changes the choices sent and keeps the rest, so an app that
// doesn't know a newer one leaves it alone.
func (s *Server) putMyPlayback(w http.ResponseWriter, r *http.Request) {
	p, err := s.myPlayback(r)
	if err != nil {
		s.serverError(w, err)
		return
	}
	if err := readJSON(r, &p); err != nil {
		writeError(w, http.StatusBadRequest, "bad request")
		return
	}
	if p.Spoilers == "" {
		p.Spoilers = "off"
	}
	if !slices.Contains(spoilerChoices, p.Spoilers) {
		writeError(w, http.StatusBadRequest, "spoilers is off, pictures or all")
		return
	}
	if p.Subtitles != nil && !p.Subtitles.valid() {
		writeError(w, http.StatusBadRequest, "subtitle choices aren't ones the apps know")
		return
	}
	if !validBoost(p.VolumeBoost) {
		writeError(w, http.StatusBadRequest, "volumeBoost is off, auto, or 1 to 12 dB")
		return
	}
	p.VolumeBoost = cmp.Or(p.VolumeBoost, "off")
	raw, _ := json.Marshal(p)
	if err := s.Store.SetSetting(r.Context(), userPlaybackKey(currentUser(r).ID), string(raw)); err != nil {
		s.serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}
