package api

import (
	"net/http"
	"strconv"

	"github.com/yeixio/matinee/internal/loudness"
	"github.com/yeixio/matinee/internal/store"
)

// Volume boost makes quiet films and shows louder: off, auto (quiet titles
// brought up toward loudness.Target by how loud they measured, loud ones
// left alone), or a fixed number of dB. A person's default is in their
// playback choices; what they pick while watching is kept for the title and
// its show, like the sound track (see trackpick.go). Players that can make
// sound louder than full volume themselves use loudnessView's autoBoostDb;
// others ask the server for a boosted stream (boost= on /hls), which ends
// in a limiter so it never clips.

// validBoost says whether a boost is one the apps know: off, auto, or a
// whole number of dB from 1 to the most there is. "" is not picked.
func validBoost(b string) bool {
	switch b {
	case "", "off", "auto":
		return true
	}
	n, err := strconv.Atoi(b)
	return err == nil && n >= 1 && float64(n) <= loudness.MaxGain
}

// loudnessView is how loud a video measured, for players that boost the
// sound themselves.
type loudnessView struct {
	// LUFS is its integrated loudness.
	LUFS float64 `json:"lufs"`
	// AutoBoostDb is what Auto adds, in dB; 0 for a title loud enough.
	AutoBoostDb float64 `json:"autoBoostDb"`
}

// addLoudness says how loud a video measured, when it's been measured.
func (s *Server) addLoudness(r *http.Request, v *itemView) {
	if !v.Playable || v.VideoCodec == "" {
		return
	}
	lufs, ok, err := s.Store.ItemLoudness(r.Context(), v.ID, loudness.Version)
	if err != nil {
		s.Log.Warn("loudness", "item", v.ID, "err", err)
	}
	if ok {
		v.Loudness = &loudnessView{LUFS: lufs, AutoBoostDb: loudness.AutoGain(lufs)}
	}
}

// boostDb is how many dB a boost adds to an item's sound. ok is false for
// a boost that isn't valid.
func (s *Server) boostDb(r *http.Request, it store.Item, boost string) (db float64, ok bool) {
	switch boost {
	case "", "off", "0":
		return 0, true
	case "auto":
		lufs, measured, err := s.Store.ItemLoudness(r.Context(), it.ID, loudness.Version)
		if err != nil {
			s.Log.Warn("loudness", "item", it.ID, "err", err)
		}
		if !measured {
			return loudness.FallbackGain, true
		}
		return loudness.AutoGain(lufs), true
	}
	n, err := strconv.ParseFloat(boost, 64)
	if err != nil || n < 0 || n > loudness.MaxGain {
		return 0, false
	}
	return n, true
}
