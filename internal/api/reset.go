package api

import (
	"net/http"

	"github.com/yeixio/matinee/internal/alerts"
	"github.com/yeixio/matinee/internal/hwaccel"
	"github.com/yeixio/matinee/internal/scan"
	"github.com/yeixio/matinee/internal/tz"
)

// Reset to default (Settings, at the bottom of every group): settings go
// back to what a new server or account starts with, so a server tuned
// into a corner works the way it should again.
//
// What's reset is how Matinee behaves. What's kept is what took work to
// set up or guards the server: libraries, accounts, profiles and friends,
// keys (TMDB, OMDb, OpenSubtitles, Podcast Index, the Trakt app), connections (Radarr, Sonarr,
// Overseerr, Box Office, game hosts, alert email and webhooks), remote
// access, sign-in at home, who may ask for titles, backups, updates and
// the time zone.

// resetKeys are the server's settings that go back to their defaults. Each
// one's default is what its reader returns while it's unset.
var resetKeys = []string{
	// Streaming → Transcoding (quality.go, home.go).
	settingAdaptiveQuality, settingQualitySteps, settingRemoteQualityCap,
	settingPhoneQualityCap, settingMobileDataQualityCap,
	SettingHardwareAcceleration, settingToneMapping,
	// Content.
	settingRemoteTrailers, settingHolidayRows, settingOnlineLyrics, settingSubtitleSync,
	// Add-ons → Box Office.
	settingAsksNeedApproval, settingReplaceDamaged,
	// Everyone's theme until they pick their own.
	settingTheme,
	// Libraries → New files (internal/scan).
	scan.SettingWatch, scan.SettingWatchPoll, scan.SettingScanInterval,
	// Libraries → Media analysis and seek bar pictures (internal/analyze,
	// internal/thumbs).
	"mediaAnalysis", "pauseWhilePlaying", "introDetection", "creditsDetection", "thumbnails",
}

// keptOnReset is listed so a new setting has to be put on one list or the
// other (see TestResetCoversEverySetting).
var keptOnReset = []string{
	settingRequests, settingHomeSignIn, SettingRemoteAccess, SettingRemoteForwardedPort,
	SettingTMDBKey, SettingOMDbKey, SettingTraktClientID, SettingTraktClientSecret, tz.Setting,
}

// resetSettings puts the server's settings back to their defaults and
// answers with them, as GET /settings does.
func (s *Server) resetSettings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	for _, k := range resetKeys {
		if err := s.Store.DeleteSetting(ctx, k); err != nil {
			s.serverError(w, err)
			return
		}
	}
	if s.HW != nil {
		s.HW.SetPreference(hwaccel.Auto)
	}
	if s.Watcher != nil {
		s.Watcher.Reload()
	}
	if s.Schedule != nil {
		if err := s.Schedule.Reload(ctx); err != nil {
			s.serverError(w, err)
			return
		}
	}
	// Alert rules go back; where alerts are sent stays.
	if s.Alerts != nil {
		c, err := s.Alerts.Config(ctx)
		if err == nil {
			c.Rules = alerts.DefaultRules()
			err = s.Alerts.SaveConfig(ctx, c)
		}
		if err != nil {
			s.serverError(w, err)
			return
		}
	}
	s.Log.Info("settings reset to default", "by", currentUser(r).ID)
	s.getSettings(w, r)
}

// resetMySettings puts a person's own settings on this server (playback,
// theme, language) back to their defaults. What only a device keeps, such
// as subtitle looks, that device resets itself.
func (s *Server) resetMySettings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := currentUser(r).ID
	for _, k := range []string{userPlaybackKey(id), userThemeKey(id), userHomeKey(id)} {
		if err := s.Store.DeleteSetting(ctx, k); err != nil {
			s.serverError(w, err)
			return
		}
	}
	if err := s.Store.SetUserLanguage(ctx, id, ""); err != nil {
		s.serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
