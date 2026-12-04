package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/yeixio/matinee/internal/store"
	"github.com/yeixio/matinee/internal/stream"
)

// Streaming quality (issue #144). With adaptive quality on, a transcode
// makes several quality steps at once and players move between them as the
// connection allows; people can also pick one step themselves. A cap for
// streams away from home applies either way.
const (
	// settingAdaptiveQuality is "false" once an admin turns adaptive quality
	// off; it's on until then, since that's what keeps playback going.
	settingAdaptiveQuality = "adaptive_quality"
	// settingQualitySteps lists the steps adaptive streams use, by id and
	// comma-separated; unset means all of stream.Steps.
	settingQualitySteps = "quality_steps"
	// settingRemoteQualityCap is the best step a stream away from home may
	// use, by id; unset means no cap.
	settingRemoteQualityCap = "remote_quality_cap"
	// settingPhoneQualityCap is the best step Auto picks on a phone, by id,
	// or "none"; unset means defaultPhoneCap. A phone's screen gains
	// nothing from more.
	settingPhoneQualityCap = "phone_quality_cap"
	// settingMobileDataQualityCap is the best step Auto picks on mobile
	// data, by id, or "none"; unset means defaultMobileDataCap.
	settingMobileDataQualityCap = "mobile_data_quality_cap"
)

// Smart limits for Auto, until an admin changes them.
const (
	defaultPhoneCap      = "1080p"
	defaultMobileDataCap = "720p"
	// noCap is how an admin turns a smart limit off.
	noCap = "none"
)

// Why Auto plays at a lower quality than the file (streamingView.AutoCapFor).
const (
	capForPhone      = "phone"
	capForMobileData = "mobileData"
)

// Qualities a player can ask a transcode for, besides a step's id.
const (
	qualityAuto     = "auto"
	qualityOriginal = "original"
)

var errBadQuality = errors.New("quality must be auto, original or a quality step")

type qualitySettings struct {
	Adaptive bool
	// Steps are the ones adaptive streams use, best first.
	Steps []stream.Step
	// Cap is the remote cap's step id, or "".
	Cap string
	// PhoneCap and MobileDataCap are the smart limits for Auto, by step
	// id, or "" when an admin turned them off.
	PhoneCap      string
	MobileDataCap string
}

func (s *Server) qualitySettings(ctx context.Context) (qualitySettings, error) {
	var q qualitySettings
	on, err := s.Store.Setting(ctx, settingAdaptiveQuality)
	if err != nil {
		return q, err
	}
	steps, err := s.Store.Setting(ctx, settingQualitySteps)
	if err != nil {
		return q, err
	}
	q.Cap, err = s.Store.Setting(ctx, settingRemoteQualityCap)
	if err != nil {
		return q, err
	}
	phone, err := s.Store.Setting(ctx, settingPhoneQualityCap)
	if err != nil {
		return q, err
	}
	mobile, err := s.Store.Setting(ctx, settingMobileDataQualityCap)
	if err != nil {
		return q, err
	}
	q.Adaptive = on != "false"
	q.Steps = parseSteps(steps)
	if _, ok := stream.StepByID(q.Cap); !ok {
		q.Cap = ""
	}
	q.PhoneCap = smartCap(phone, defaultPhoneCap)
	q.MobileDataCap = smartCap(mobile, defaultMobileDataCap)
	return q, nil
}

// smartCap reads a smart limit's setting: a step's id, "" for none, or def
// while it's unset (or no longer a step).
func smartCap(v, def string) string {
	if v == noCap {
		return ""
	}
	if _, ok := stream.StepByID(v); ok {
		return v
	}
	return def
}

// capSetting is how a smart limit is shown and saved: a step's id, or
// "none".
func capSetting(id string) string {
	if id == "" {
		return noCap
	}
	return id
}

// What a player says about where it plays, so Auto can send no more than
// it gains from: ?device=phone on a phone, ?network=cellular on mobile data.
type playerHints struct {
	Phone, MobileData bool
}

func hintsOf(r *http.Request) playerHints {
	q := r.URL.Query()
	return playerHints{Phone: q.Get("device") == "phone", MobileData: q.Get("network") == "cellular"}
}

// parseSteps reads settingQualitySteps, keeping stream.Steps' order.
func parseSteps(v string) []stream.Step {
	if v == "" {
		return stream.Steps
	}
	ids := strings.Split(v, ",")
	var out []stream.Step
	for _, st := range stream.Steps {
		if slices.Contains(ids, st.ID) {
			out = append(out, st)
		}
	}
	if len(out) == 0 {
		return stream.Steps
	}
	return out
}

// stepIDs lists steps by id.
func stepIDs(steps []stream.Step) []string {
	out := []string{}
	for _, st := range steps {
		out = append(out, st.ID)
	}
	return out
}

// streamCap is the best step a stream for r may use: the remote cap away
// from home, nil at home or without one.
func (s *Server) streamCap(r *http.Request, q qualitySettings) *stream.Step {
	if q.Cap == "" || s.fromHome(r) {
		return nil
	}
	st, _ := stream.StepByID(q.Cap)
	return &st
}

// autoCap is the best step Auto picks for r beyond streamCap: the phone
// limit on a phone, the mobile data limit on mobile data (never at home,
// where a phone is on the home Wi-Fi), whichever is lower. Picking a step
// or Original in the player goes past it. nil means none, and why says
// which limit it is.
func (s *Server) autoCap(r *http.Request, q qualitySettings) (cap *stream.Step, why string) {
	h := hintsOf(r)
	consider := func(id, reason string) {
		st, ok := stream.StepByID(id)
		if ok && (cap == nil || st.Width < cap.Width) {
			cap, why = &st, reason
		}
	}
	if h.Phone {
		consider(q.PhoneCap, capForPhone)
	}
	if h.MobileData && !s.fromHome(r) {
		consider(q.MobileDataCap, capForMobileData)
	}
	return cap, why
}

// lower is the lower of two caps; nil is no cap.
func lower(a, b *stream.Step) *stream.Step {
	if a == nil || b != nil && b.Width < a.Width {
		return b
	}
	return a
}

// streamingView tells players which qualities they may offer.
type streamingView struct {
	// Adaptive means players offer Auto and the steps; without it they
	// only play the original.
	Adaptive bool `json:"adaptive"`
	// Steps are the fixed qualities to offer, best first, within the cap.
	Steps []stream.Step `json:"steps"`
	// Cap is the best quality this device may stream right now (it's away
	// from home and an admin set a cap), or null. A file that's bigger
	// plays through a transcode at this quality instead of directly.
	Cap *stream.Step `json:"cap"`
	// AutoCap is the best quality Auto plays at on this device now, for a
	// phone or mobile data (AutoCapFor says which), or null. A file that's
	// bigger plays through an adaptive stream within it under Auto; a step
	// picked in the player, or Original, goes past it (up to Cap).
	AutoCap    *stream.Step `json:"autoCap"`
	AutoCapFor string       `json:"autoCapFor,omitempty"`
}

func (s *Server) getStreaming(w http.ResponseWriter, r *http.Request) {
	q, err := s.qualitySettings(r.Context())
	if err != nil {
		s.serverError(w, err)
		return
	}
	cap := s.streamCap(r, q)
	v := streamingView{Adaptive: q.Adaptive, Steps: []stream.Step{}, Cap: cap}
	if q.Adaptive {
		v.Steps = withinCap(q.Steps, cap)
		// Smart limits only steer Auto, which needs adaptive quality.
		if auto, why := s.autoCap(r, q); auto != nil && (cap == nil || auto.Width < cap.Width) {
			v.AutoCap, v.AutoCapFor = auto, why
		}
	}
	writeJSON(w, http.StatusOK, v)
}

// withinCap leaves out the steps better than cap, keeping cap itself if
// none are left.
func withinCap(steps []stream.Step, cap *stream.Step) []stream.Step {
	if cap == nil {
		return steps
	}
	var out []stream.Step
	for _, st := range steps {
		if st.Width <= cap.Width {
			out = append(out, st)
		}
	}
	if len(out) == 0 {
		out = []stream.Step{*cap}
	}
	return out
}

// hlsSteps works out the steps a transcode of it makes for a player asking
// for quality (auto, original or a step's id), and what quality that is.
// Adaptive quality off leaves only the original, and a cap brings anything
// better down to it.
func (s *Server) hlsSteps(r *http.Request, it store.Item, quality string) ([]stream.Step, string, error) {
	q, err := s.qualitySettings(r.Context())
	if err != nil {
		return nil, "", err
	}
	if it.VideoCodec == "" {
		return nil, qualityOriginal, nil
	}
	cap := s.streamCap(r, q)
	if !q.Adaptive {
		quality = qualityOriginal
	}
	switch quality {
	case qualityAuto:
		auto, _ := s.autoCap(r, q)
		return withinCap(q.Steps, lower(cap, auto)), qualityAuto, nil
	case qualityOriginal, "":
		if cap != nil {
			return []stream.Step{*cap}, qualityOriginal, nil
		}
		return nil, qualityOriginal, nil
	}
	st, ok := stream.StepByID(quality)
	if !ok {
		return nil, "", errBadQuality
	}
	if cap != nil && st.Width > cap.Width {
		st = *cap
	}
	return []stream.Step{st}, st.ID, nil
}
