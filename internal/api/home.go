package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yeixio/matinee/internal/hwaccel"
	"github.com/yeixio/matinee/internal/metadata"
	"github.com/yeixio/matinee/internal/remote"
	"github.com/yeixio/matinee/internal/scan"
	"github.com/yeixio/matinee/internal/stream"
	"github.com/yeixio/matinee/internal/tz"
)

// Devices on the home network can browse and play without signing in,
// unless an admin turns that off. They share one guest account (see
// store.HomeGuest), which can't change anything and can't get a token to
// use away from home.
//
// Telling "home" from the internet goes by the address the connection
// comes from, and fails closed:
//
//   - A request that came through a proxy (it carries X-Forwarded-For,
//     X-Real-IP or Forwarded) never counts. Behind an ingress or reverse
//     proxy every request arrives from a private address, the internet's
//     included, so the address says nothing.
//   - Otherwise it counts when it comes from a private, link-local or
//     loopback address.
//   - Requests to the remote access port (see remote.go) never count. Some
//     routers make forwarded connections look like they come from the
//     router itself.
//   - With a separate home listener (MATINEE_HOME_ADDR, which the Helm
//     chart opens as a host port on the node), only requests to that
//     listener count, never ones to the main address.

const settingHomeSignIn = "home_sign_in_required"

// SettingHardwareAcceleration holds serverSettings.HardwareAcceleration. The
// server reads it at startup to set up the transcoder.
const SettingHardwareAcceleration = "hardware_acceleration"

// settingToneMapping holds serverSettings.ToneMapping.
const settingToneMapping = "tone_mapping"

// toneMapping is how converted HDR is made SDR: an algorithm, or off.
func (s *Server) toneMapping(ctx context.Context) (string, error) {
	v, err := s.Store.Setting(ctx, settingToneMapping)
	return cmp.Or(v, stream.ToneMapHable), err
}

type homeKey struct{}

// HomeHandler serves the same API as Handler, on the listener meant for
// the home network.
func (s *Server) HomeHandler() http.Handler {
	h := s.Handler()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), homeKey{}, true)))
	})
}

// fromHome reports whether a request comes straight from the home network.
func (s *Server) fromHome(r *http.Request) bool {
	if s.HomeListener && r.Context().Value(homeKey{}) == nil {
		return false
	}
	if r.Context().Value(remoteKey{}) != nil {
		return false
	}
	return directFromPrivateNetwork(r)
}

func directFromPrivateNetwork(r *http.Request) bool {
	if !direct(r) {
		return false
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	ip = ip.Unmap()
	return ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast()
}

// homeAccess reports whether a request may use the guest account.
func (s *Server) homeAccess(r *http.Request) (bool, error) {
	// Not for a page from somewhere else, such as a website open at home,
	// unless it's one of the Matinee apps (cors.go).
	if !s.fromHome(r) || fromWebsite(r) {
		return false, nil
	}
	required, err := s.homeSignInRequired(r.Context())
	if err != nil || required {
		return false, err
	}
	// A brand new server has no admin yet; setup comes first. Once there is
	// one there always is, so that's only asked until then.
	if s.setUp.Load() {
		return true, nil
	}
	n, err := s.Store.CountUsers(r.Context())
	s.setUp.Store(n > 0)
	return n > 0, err
}

// The setting is read on almost every request, so it's kept in memory once
// read; putSettings updates both.
type homeSetting struct {
	mu       sync.Mutex
	loaded   bool
	required bool
}

func (s *Server) homeSignInRequired(ctx context.Context) (bool, error) {
	h := &s.homeSignIn
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.loaded {
		v, err := s.Store.Setting(ctx, settingHomeSignIn)
		if err != nil {
			return false, err
		}
		h.loaded, h.required = true, v == "true"
	}
	return h.required, nil
}

type serverSettings struct {
	// RequireSignInAtHome makes devices on the home network sign in too.
	RequireSignInAtHome bool `json:"requireSignInAtHome"`
	// Requests says who may add titles through Radarr and Sonarr besides
	// admins: off (nobody), approve (anyone may ask; an admin approves) or
	// auto (what people ask for is added right away). See arr.go.
	Requests string `json:"requests"`
	// HardwareAcceleration is what transcodes run on: auto (the best
	// accelerator that passed its test at startup), off (the CPU), or one
	// accelerator by id. See internal/hwaccel.
	HardwareAcceleration string `json:"hardwareAcceleration"`
	// Hardware says which accelerator is in use and which ones work here.
	// It can't be changed.
	Hardware *hwaccel.Status `json:"hardware,omitempty"`
	// ToneMapping is how an HDR picture that's converted is made SDR, so
	// it isn't flat and grey: hable (the default), mobius, reinhard, or
	// off. ToneMapTools says what this server's FFmpeg can do it with;
	// it can't be changed.
	ToneMapping  string            `json:"toneMapping"`
	ToneMapTools *stream.ToneTools `json:"toneMapTools,omitempty"`
	// RemoteTrailers offers trailers from TMDB (played from YouTube) along
	// with trailer files next to the media. On unless an admin turns it off.
	RemoteTrailers bool `json:"remoteTrailers"`
	// HolidayRows shows a row of titles for a holiday on Home in the weeks
	// before it (see holidays.go). On unless an admin turns it off.
	HolidayRows bool `json:"holidayRows"`
	// BoxOfficeAsksNeedApproval makes other editions and better copies,
	// asked for from Box Office, always wait for an admin, even when
	// requests are added right away (see boxoffice_pairing.go). Off unless
	// an admin turns it on.
	BoxOfficeAsksNeedApproval bool `json:"boxOfficeAsksNeedApproval"`
	// BoxOfficeReplaceDamaged reports videos the background jobs find
	// damaged to Box Office, which gets another copy (see
	// ReportUnreadable). Off unless an admin turns it on.
	BoxOfficeReplaceDamaged bool `json:"boxOfficeReplaceDamaged"`
	// OnlineLyrics looks up songs' words on LRCLIB when there are none
	// next to the song or in its tags (see lyrics.go). Off unless an admin
	// turns it on.
	OnlineLyrics bool `json:"onlineLyrics"`
	// SubtitleSync lines subtitle files up with the audio the first time a
	// video plays with them (see subsync.go). On unless an admin turns it off.
	SubtitleSync bool `json:"subtitleSync"`
	// AdaptiveQuality makes transcodes adaptive streams of the quality steps
	// in QualitySteps, and lets people pick a step (see quality.go). Off
	// unless an admin turns it on.
	AdaptiveQuality bool     `json:"adaptiveQuality"`
	QualitySteps    []string `json:"qualitySteps"`
	// RemoteQualityCap is the best quality step a stream away from home
	// may use, or "" for no cap. It applies with adaptive quality off too.
	RemoteQualityCap string `json:"remoteQualityCap"`
	// PhoneQualityCap and MobileDataQualityCap are the best quality step
	// Auto picks on a phone and on mobile data, or "none" (see autoCap).
	// 1080p and 720p unless an admin changes them.
	PhoneQualityCap      string `json:"phoneQualityCap"`
	MobileDataQualityCap string `json:"mobileDataQualityCap"`
	// Theme is what everyone sees until they pick their own (see themes.go).
	Theme string `json:"theme"`
	// ThemeProblems lists theme files in the themes folder that couldn't be
	// loaded, and why. It can't be changed.
	ThemeProblems []string `json:"themeProblems"`
	// RemoteAccess opens a port on the router so the apps reach this server
	// away from home (see remote.go). Off unless an admin turns it on.
	RemoteAccess bool `json:"remoteAccess"`
	// RemoteForwardedPort is the router port (443 or 80) an admin forwarded
	// to the remote access port by hand, for routers that won't open one
	// when asked; 0 asks the router.
	RemoteForwardedPort int `json:"remoteForwardedPort"`
	// Remote says how remote access is doing; nil when this server can't
	// offer it (MATINEE_REMOTE_ADDR=off). It can't be changed.
	Remote *remote.Status `json:"remote,omitempty"`
	// PublicURL is the address set with MATINEE_PUBLIC_URL, which the apps
	// use away from home instead. It can't be changed here.
	PublicURL string `json:"publicURL,omitempty"`
	// PublicURLHomeOnly means PublicURL's name doesn't resolve to a public
	// address, so it can't be reached from the internet and remote access
	// is offered as if it weren't set.
	PublicURLHomeOnly bool `json:"publicURLHomeOnly,omitempty"`
	// LibraryWatch is how library folders are watched for new files: auto
	// (change notifications on local disks, a quick check every so often on
	// network shares), poll (the quick check everywhere) or off. See
	// internal/scan/watch.go.
	LibraryWatch scan.WatchMode `json:"libraryWatch"`
	// WatchPollSeconds is how often polled folders (on network shares, or
	// all of them in poll mode) are checked for new files;
	// MATINEE_WATCH_POLL_INTERVAL until an admin changes it.
	WatchPollSeconds int `json:"watchPollSeconds"`
	// ScanIntervalSeconds is how often every library is rescanned in full,
	// 0 for never; MATINEE_SCAN_INTERVAL until an admin changes it.
	// NextScan is when the next one starts (milliseconds), absent when
	// they're off.
	ScanIntervalSeconds int   `json:"scanIntervalSeconds"`
	NextScan            int64 `json:"nextScan,omitempty"`
	// TimeZone is the time zone an admin picked for the server, such as
	// America/Juneau, or "" for the machine's own, which SystemTimeZone
	// names when it's known. The server switches to it when it next starts;
	// TimeZoneInUse is the one it runs in now ("" when not known).
	TimeZone       string `json:"timeZone"`
	SystemTimeZone string `json:"systemTimeZone,omitempty"`
	TimeZoneInUse  string `json:"timeZoneInUse,omitempty"`
	// TMDB says where the TMDB key in use comes from. An admin changes it
	// with tmdbKey (see tmdbkey.go); the key itself is never sent back.
	TMDB tmdbStatus `json:"tmdb"`
}

func (s *Server) settings(ctx context.Context) (serverSettings, error) {
	required, err := s.homeSignInRequired(ctx)
	if err != nil {
		return serverSettings{}, err
	}
	mode, err := s.requestMode(ctx)
	if err != nil {
		return serverSettings{}, err
	}
	trailers, err := s.remoteTrailersOn(ctx)
	if err != nil {
		return serverSettings{}, err
	}
	holidaysOn, err := s.holidayRowsOn(ctx)
	if err != nil {
		return serverSettings{}, err
	}
	lyricsOn, err := s.onlineLyricsOn(ctx)
	if err != nil {
		return serverSettings{}, err
	}
	remoteOn, err := RemoteAccessOn(ctx, s.Store)
	if err != nil {
		return serverSettings{}, err
	}
	forwarded, err := RemoteForwardedPort(ctx, s.Store)
	if err != nil {
		return serverSettings{}, err
	}
	tmdb, err := s.tmdbStatus(ctx)
	if err != nil {
		return serverSettings{}, err
	}
	quality, err := s.qualitySettings(ctx)
	if err != nil {
		return serverSettings{}, err
	}
	toneMap, err := s.toneMapping(ctx)
	if err != nil {
		return serverSettings{}, err
	}
	replaceDamaged, err := s.Store.Setting(ctx, settingReplaceDamaged)
	if err != nil {
		return serverSettings{}, err
	}
	asksNeed, err := s.Store.Setting(ctx, settingAsksNeedApproval)
	if err != nil {
		return serverSettings{}, err
	}
	themes, problems := s.themes()
	def, err := s.defaultTheme(ctx, themes)
	set := serverSettings{AdaptiveQuality: quality.Adaptive, QualitySteps: stepIDs(quality.Steps), RemoteQualityCap: quality.Cap, PhoneQualityCap: capSetting(quality.PhoneCap), MobileDataQualityCap: capSetting(quality.MobileDataCap), RequireSignInAtHome: required, Requests: mode, RemoteTrailers: trailers, HolidayRows: holidaysOn, OnlineLyrics: lyricsOn, SubtitleSync: s.autoSyncs(ctx), Theme: def,
		RemoteAccess: remoteOn, RemoteForwardedPort: forwarded, Remote: s.remoteStatus(), PublicURL: s.PublicURL, PublicURLHomeOnly: s.PublicURL != "" && !s.publicURLIsPublic(ctx), TMDB: tmdb,
		ThemeProblems: []string{}, HardwareAcceleration: hwaccel.Auto, Hardware: &hwaccel.Status{Available: []hwaccel.Accel{}}, ToneMapping: toneMap,
		BoxOfficeAsksNeedApproval: asksNeed == "true", BoxOfficeReplaceDamaged: replaceDamaged == "true"}
	if s.Transcoder != nil {
		tools := s.Transcoder.ToneTools()
		set.ToneMapTools = &tools
	}
	for _, p := range problems {
		set.ThemeProblems = append(set.ThemeProblems, p.Error())
	}
	if hw := s.HW; hw != nil {
		st := hw.Status()
		set.Hardware, set.HardwareAcceleration = &st, st.Preference
	}
	set.LibraryWatch, set.ScanIntervalSeconds = scan.WatchOff, int(s.scanInterval(ctx).Seconds())
	if sch := s.Schedule; sch != nil {
		if next := sch.Next(); !next.IsZero() {
			set.NextScan = next.UnixMilli()
		}
	}
	zone, zerr := s.Store.Setting(ctx, tz.Setting)
	if zerr != nil {
		return set, zerr
	}
	set.TimeZone, set.SystemTimeZone, set.TimeZoneInUse = zone, tz.System(), tz.InUse()
	if w := s.Watcher; w != nil && err == nil {
		set.LibraryWatch, err = w.Mode(ctx)
		every, perr := w.Poll(ctx)
		if perr != nil {
			return set, perr
		}
		set.WatchPollSeconds = int(every.Seconds())
	}
	return set, err
}

// scanInterval is how often every library is rescanned in full; 0 means
// never.
func (s *Server) scanInterval(ctx context.Context) time.Duration {
	if s.Schedule == nil {
		return 0
	}
	d, _ := s.Schedule.Interval(ctx)
	return d
}

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	set, err := s.settings(r.Context())
	if err != nil {
		s.serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, set)
}

// putSettings changes the settings it's sent; ones left out stay as they are.
func (s *Server) putSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		RequireSignInAtHome  *bool     `json:"requireSignInAtHome"`
		Requests             *string   `json:"requests"`
		HardwareAcceleration *string   `json:"hardwareAcceleration"`
		ToneMapping          *string   `json:"toneMapping"`
		RemoteTrailers       *bool     `json:"remoteTrailers"`
		HolidayRows          *bool     `json:"holidayRows"`
		BoxOfficeAsksNeed    *bool     `json:"boxOfficeAsksNeedApproval"`
		BoxOfficeReplace     *bool     `json:"boxOfficeReplaceDamaged"`
		OnlineLyrics         *bool     `json:"onlineLyrics"`
		SubtitleSync         *bool     `json:"subtitleSync"`
		AdaptiveQuality      *bool     `json:"adaptiveQuality"`
		QualitySteps         *[]string `json:"qualitySteps"`
		RemoteQualityCap     *string   `json:"remoteQualityCap"`
		PhoneQualityCap      *string   `json:"phoneQualityCap"`
		MobileDataQualityCap *string   `json:"mobileDataQualityCap"`
		Theme                *string   `json:"theme"`
		RemoteAccess         *bool     `json:"remoteAccess"`
		RemoteForwardedPort  *int      `json:"remoteForwardedPort"`
		LibraryWatch         *string   `json:"libraryWatch"`
		ScanIntervalSeconds  *int      `json:"scanIntervalSeconds"`
		WatchPollSeconds     *int      `json:"watchPollSeconds"`
		TimeZone             *string   `json:"timeZone"`
		// TMDBKey replaces the TMDB key; "" goes back to the environment's.
		TMDBKey *string `json:"tmdbKey"`
		// Read-only; accepted so a client can send back what it got.
		Hardware       json.RawMessage `json:"hardware"`
		ToneMapTools   json.RawMessage `json:"toneMapTools"`
		ThemeProblems  json.RawMessage `json:"themeProblems"`
		Remote         json.RawMessage `json:"remote"`
		PublicURL      json.RawMessage `json:"publicURL"`
		NextScan       json.RawMessage `json:"nextScan"`
		SystemTimeZone json.RawMessage `json:"systemTimeZone"`
		TimeZoneInUse  json.RawMessage `json:"timeZoneInUse"`
		TMDB           json.RawMessage `json:"tmdb"`
	}
	if err := readJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "bad request")
		return
	}
	ctx := r.Context()
	// First, so a key TMDB turns down changes nothing else.
	if in.TMDBKey != nil {
		switch err := s.setTMDBKey(ctx, *in.TMDBKey); {
		case errors.Is(err, metadata.ErrBadKey):
			writeError(w, http.StatusBadRequest, "TMDB didn't accept that key")
			return
		case errors.Is(err, errTMDBUnreachable):
			writeError(w, http.StatusBadGateway, "TMDB couldn't be reached to check the key")
			return
		case errors.Is(err, errNoTMDB):
			writeError(w, http.StatusBadRequest, "this server can't change its TMDB key")
			return
		case err != nil:
			s.serverError(w, err)
			return
		}
	}
	if m := in.Requests; m != nil && *m != "" {
		if *m != requestsOff && *m != requestsApprove && *m != requestsAuto {
			writeError(w, http.StatusBadRequest, "requests must be off, approve or auto")
			return
		}
		if err := s.Store.SetSetting(ctx, settingRequests, *m); err != nil {
			s.serverError(w, err)
			return
		}
	}
	if p := in.HardwareAcceleration; p != nil && *p != "" {
		if !hwaccel.ValidPreference(*p) {
			writeError(w, http.StatusBadRequest, "hardwareAcceleration must be auto, off or an accelerator's id")
			return
		}
		if err := s.Store.SetSetting(ctx, SettingHardwareAcceleration, *p); err != nil {
			s.serverError(w, err)
			return
		}
		if hw := s.HW; hw != nil {
			hw.SetPreference(*p)
		}
	}
	if m := in.ToneMapping; m != nil && *m != "" {
		if *m != stream.ToneMapOff && !slices.Contains(stream.ToneMapAlgorithms, *m) {
			writeError(w, http.StatusBadRequest, "toneMapping must be hable, mobius, reinhard or off")
			return
		}
		if err := s.Store.SetSetting(ctx, settingToneMapping, *m); err != nil {
			s.serverError(w, err)
			return
		}
	}
	if t := in.Theme; t != nil && *t != "" {
		if themes, _ := s.themes(); !hasTheme(themes, *t) {
			writeError(w, http.StatusBadRequest, "no such theme")
			return
		}
		if err := s.Store.SetSetting(ctx, settingTheme, *t); err != nil {
			s.serverError(w, err)
			return
		}
	}
	if m := in.LibraryWatch; m != nil && *m != "" {
		mode := scan.WatchMode(*m)
		if mode != scan.WatchAuto && mode != scan.WatchPoll && mode != scan.WatchOff {
			writeError(w, http.StatusBadRequest, "libraryWatch must be auto, poll or off")
			return
		}
		switch {
		case s.Watcher != nil:
			if err := s.Watcher.SetMode(ctx, mode); err != nil {
				s.serverError(w, err)
				return
			}
		case mode != scan.WatchOff:
			writeError(w, http.StatusBadRequest, "this server doesn't watch library folders")
			return
		}
	}
	if n := in.WatchPollSeconds; n != nil && s.Watcher != nil {
		d := time.Duration(*n) * time.Second
		if cur, err := s.Watcher.Poll(ctx); err != nil {
			s.serverError(w, err)
			return
		} else if d != cur {
			if d < scan.MinWatchPoll || d > scan.MaxWatchPoll {
				writeError(w, http.StatusBadRequest, "watchPollSeconds must be from 10 to 3600")
				return
			}
			if err := s.Watcher.SetPoll(ctx, d); err != nil {
				s.serverError(w, err)
				return
			}
		}
	}
	if n := in.ScanIntervalSeconds; n != nil && time.Duration(*n)*time.Second != s.scanInterval(ctx) {
		if s.Schedule == nil {
			writeError(w, http.StatusBadRequest, "this server doesn't rescan its libraries")
			return
		}
		d := time.Duration(*n) * time.Second
		if !scan.ValidScanInterval(d) {
			writeError(w, http.StatusBadRequest, "scanIntervalSeconds must be 0 or from 900 to 604800")
			return
		}
		if err := s.Schedule.SetInterval(ctx, d); err != nil {
			s.serverError(w, err)
			return
		}
	}
	if z := in.TimeZone; z != nil {
		if !tz.Valid(*z) {
			writeError(w, http.StatusBadRequest, "timeZone must be a time zone such as America/Juneau, or empty")
			return
		}
		if err := s.Store.SetSetting(ctx, tz.Setting, *z); err != nil {
			s.serverError(w, err)
			return
		}
	}
	if in.RemoteTrailers != nil {
		if err := s.Store.SetSetting(ctx, settingRemoteTrailers, strconv.FormatBool(*in.RemoteTrailers)); err != nil {
			s.serverError(w, err)
			return
		}
	}
	if in.QualitySteps != nil {
		for _, id := range *in.QualitySteps {
			if _, ok := stream.StepByID(id); !ok {
				writeError(w, http.StatusBadRequest, "qualitySteps must be quality steps")
				return
			}
		}
		if len(*in.QualitySteps) == 0 {
			writeError(w, http.StatusBadRequest, "pick at least one quality step")
			return
		}
		if err := s.Store.SetSetting(ctx, settingQualitySteps, strings.Join(*in.QualitySteps, ",")); err != nil {
			s.serverError(w, err)
			return
		}
	}
	if c := in.RemoteQualityCap; c != nil {
		if _, ok := stream.StepByID(*c); !ok && *c != "" {
			writeError(w, http.StatusBadRequest, "remoteQualityCap must be a quality step or empty")
			return
		}
		if err := s.Store.SetSetting(ctx, settingRemoteQualityCap, *c); err != nil {
			s.serverError(w, err)
			return
		}
	}
	for _, c := range []struct {
		v    *string
		key  string
		name string
	}{{in.PhoneQualityCap, settingPhoneQualityCap, "phoneQualityCap"}, {in.MobileDataQualityCap, settingMobileDataQualityCap, "mobileDataQualityCap"}} {
		if c.v == nil || *c.v == "" {
			continue
		}
		if _, ok := stream.StepByID(*c.v); !ok && *c.v != noCap {
			writeError(w, http.StatusBadRequest, c.name+" must be a quality step or none")
			return
		}
		if err := s.Store.SetSetting(ctx, c.key, *c.v); err != nil {
			s.serverError(w, err)
			return
		}
	}
	if in.AdaptiveQuality != nil {
		if err := s.Store.SetSetting(ctx, settingAdaptiveQuality, strconv.FormatBool(*in.AdaptiveQuality)); err != nil {
			s.serverError(w, err)
			return
		}
	}
	if in.BoxOfficeReplace != nil {
		if err := s.Store.SetSetting(ctx, settingReplaceDamaged, strconv.FormatBool(*in.BoxOfficeReplace)); err != nil {
			s.serverError(w, err)
			return
		}
	}
	if in.BoxOfficeAsksNeed != nil {
		if err := s.Store.SetSetting(ctx, settingAsksNeedApproval, strconv.FormatBool(*in.BoxOfficeAsksNeed)); err != nil {
			s.serverError(w, err)
			return
		}
	}
	if in.HolidayRows != nil {
		if err := s.Store.SetSetting(ctx, settingHolidayRows, strconv.FormatBool(*in.HolidayRows)); err != nil {
			s.serverError(w, err)
			return
		}
	}
	if in.OnlineLyrics != nil {
		if err := s.setOnlineLyrics(ctx, *in.OnlineLyrics); err != nil {
			s.serverError(w, err)
			return
		}
	}
	if in.SubtitleSync != nil {
		v := ""
		if !*in.SubtitleSync {
			v = "off"
		}
		if err := s.Store.SetSetting(ctx, settingSubtitleSync, v); err != nil {
			s.serverError(w, err)
			return
		}
	}
	if in.RemoteForwardedPort != nil {
		if !validForwardedPort(*in.RemoteForwardedPort) {
			writeError(w, http.StatusBadRequest, "remoteForwardedPort must be 443, 80 or 0")
			return
		}
		if err := s.setRemoteForwardedPort(ctx, *in.RemoteForwardedPort); err != nil {
			s.serverError(w, err)
			return
		}
	}
	if in.RemoteAccess != nil {
		if err := s.setRemoteAccess(ctx, *in.RemoteAccess); err != nil {
			s.serverError(w, err)
			return
		}
	}
	if in.RequireSignInAtHome != nil {
		required := *in.RequireSignInAtHome
		if err := s.Store.SetSetting(ctx, settingHomeSignIn, strconv.FormatBool(required)); err != nil {
			s.serverError(w, err)
			return
		}
		s.homeSignIn.mu.Lock()
		s.homeSignIn.loaded, s.homeSignIn.required = true, required
		s.homeSignIn.mu.Unlock()
	}
	set, err := s.settings(ctx)
	if err != nil {
		s.serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, set)
}
