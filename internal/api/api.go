// Package api is Matinee's HTTP API and the host for the web player.
package api

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yeixio/matinee/internal/alerts"
	"github.com/yeixio/matinee/internal/analyze"
	"github.com/yeixio/matinee/internal/artwork"
	"github.com/yeixio/matinee/internal/auth"
	"github.com/yeixio/matinee/internal/backup"
	"github.com/yeixio/matinee/internal/diagnose"
	"github.com/yeixio/matinee/internal/download"
	"github.com/yeixio/matinee/internal/gamehost"
	"github.com/yeixio/matinee/internal/gamelib"
	"github.com/yeixio/matinee/internal/gamestream"
	"github.com/yeixio/matinee/internal/health"
	"github.com/yeixio/matinee/internal/hwaccel"
	"github.com/yeixio/matinee/internal/live"
	"github.com/yeixio/matinee/internal/livetv"
	"github.com/yeixio/matinee/internal/lyrics"
	"github.com/yeixio/matinee/internal/metadata"
	"github.com/yeixio/matinee/internal/netstate"
	"github.com/yeixio/matinee/internal/pcremote"
	"github.com/yeixio/matinee/internal/plugin"
	"github.com/yeixio/matinee/internal/podcast"
	"github.com/yeixio/matinee/internal/probe"
	"github.com/yeixio/matinee/internal/psremote"
	"github.com/yeixio/matinee/internal/radio"
	"github.com/yeixio/matinee/internal/remote"
	"github.com/yeixio/matinee/internal/scan"
	"github.com/yeixio/matinee/internal/slowfs"
	"github.com/yeixio/matinee/internal/spectrum"
	"github.com/yeixio/matinee/internal/store"
	"github.com/yeixio/matinee/internal/stream"
	"github.com/yeixio/matinee/internal/subtitle"
	"github.com/yeixio/matinee/internal/thumbs"
	"github.com/yeixio/matinee/internal/together"
	"github.com/yeixio/matinee/internal/trakt"
	"github.com/yeixio/matinee/internal/traktsync"
	"github.com/yeixio/matinee/internal/update"
	"github.com/yeixio/matinee/internal/version"
	"github.com/yeixio/matinee/internal/xboxremote"
)

type Server struct {
	Store   *store.Store
	Scanner *scan.Scanner
	Watcher *scan.Watcher // nil means libraries aren't watched for changes
	// Schedule rescans every library every so often; nil means never.
	Schedule   *scan.Schedule
	Transcoder *stream.Transcoder
	HW         *hwaccel.Manager // hardware transcoding; nil means the CPU only
	Downloads  *download.Manager
	Analyzer   *analyze.Analyzer // nil when media analysis is off for this server
	// Thumbs makes and keeps the seek bar's pictures; nil offers none.
	Thumbs *thumbs.Generator
	Art    *artwork.Cache
	// Covers finds covers for admins to pick from; nil offers none online.
	Covers    CoverFinder
	Subtitles *subtitle.Converter
	// Levels works out songs' sound levels for the music visualizer; nil
	// means the visualizer has nothing to draw from.
	Levels *spectrum.Analyzer
	// Lyrics finds songs' words; nil offers none.
	Lyrics    *lyrics.Finder
	Web       fs.FS // built web player; nil serves a placeholder
	Log       *slog.Logger
	MediaRoot string // where the folder picker starts; empty means /
	Name      string // what the apps call this server
	// UUID names this server for good, whatever its name or address (see
	// ServerUUID); Home Assistant tells servers apart by it.
	UUID string
	// TrailerSource lists trailers online; nil, or TMDB without a key,
	// offers none.
	TrailerSource TrailerSource
	// Keywords finds TMDB keywords for holiday rows; nil (or no TMDB key)
	// matches on words alone.
	Keywords KeywordSource
	// People has biographies; nil (or no TMDB key) shows only names and photos.
	People PersonSource
	// TMDB is the client whose key admins can change in Settings (see
	// tmdbkey.go); nil means it can't be changed here. TMDBFallback is the
	// key it goes back to when the one in Settings is cleared, and
	// TMDBFallbackSource where that one comes from (environment or built-in).
	TMDB               TMDBKeyHolder
	TMDBFallback       string
	TMDBFallbackSource string
	// Matcher looks titles up for admins fixing a match (see match.go); nil
	// offers none. Refetch looks up what a library's titles still need
	// online, after a match changed; nil leaves it to the next scan.
	Matcher Matcher
	Refetch func(ctx context.Context, lib store.Library)
	// Connections knows which sites outside aren't answering (see
	// internal/netstate); nil reports none.
	Connections *netstate.Tracker
	// OnTMDBKey runs after an admin changes the TMDB key.
	OnTMDBKey func()
	// OMDb looks up IMDb, Rotten Tomatoes and Metacritic scores (see
	// scores.go); nil can't check keys. OMDbFallback is the key from the
	// environment, used while none is saved in Settings. OnOMDbKey runs
	// after an admin saves a key.
	OMDb         *metadata.OMDb
	OMDbFallback string
	OnOMDbKey    func()
	// Trakt syncs each person's watched history, ratings and watch list
	// with their Trakt account (see trakt.go); nil offers none.
	// TraktFallback is the app from the environment, used while none is
	// saved in Settings.
	Trakt         *traktsync.Syncer
	TraktFallback trakt.App
	// OnArr runs after an admin connects or disconnects Radarr or Sonarr.
	OnArr func()
	// ThemeDir holds the admin's own theme files (see themes.go); empty means
	// only the built-in themes.
	ThemeDir string

	// Games plays games on the server and streams them to players (see
	// games.go); nil when this server can't.
	Games *gamestream.Manager
	// GameHost plays PC games (internal/gamehost), when one is set up.
	GameHost *gamehost.Client
	// PlayStation plays a PlayStation on the home network (see
	// playstation.go); nil when this server can't.
	PlayStation *psremote.Bridge
	// SteamPC plays Steam on a gaming PC running Sunshine (see
	// steampc.go).
	SteamPC *pcremote.Bridge
	// Xbox plays the consoles of the Xbox account an admin signs in with
	// (see xbox.go); nil when this server can't.
	Xbox        *xboxremote.Client
	xboxPending xboxSignIn

	// Remote keeps remote access going (see remote.go); nil when this
	// server doesn't offer it.
	Remote *remote.Manager
	// PublicURL is the address set with MATINEE_PUBLIC_URL, if any.
	PublicURL string
	// LookupHost resolves PublicURL's host; nil uses the system resolver.
	LookupHost  func(ctx context.Context, host string) ([]string, error)
	publicCheck publicCheck // whether PublicURL's address is public (see remote.go)
	// TLSProbe checks an HTTPS address's key exchange for Settings →
	// Encryption; nil connects for real (see encryption.go).
	TLSProbe tlsProbe
	probes   probeCache

	// HomeListener means the home network has its own listener (HomeHandler),
	// so requests to the main one never count as coming from home.
	HomeListener    bool
	homeSignIn      homeSetting
	setUp           atomic.Bool     // the first account exists
	draining        atomic.Bool     // the server is shutting down (see drain.go)
	arrCache        ttlCache        // answers from Radarr and Sonarr (see arr.go)
	boxOffices      boxOffices      // the Box Offices notifications come from (see notifications.go)
	watchReports    watchReports    // what they were last told has been watched (see boxoffice_watched.go)
	discoverCache   ttlCache        // answers from Overseerr (see discover.go)
	catalogCache    ttlCache        // the official plugins (see plugins.go)
	trailerCache    ttlCache        // trailer files' probes and TMDB's trailer lists (see trailers.go)
	pins            pinGuard        // wrong profile PINs (see profiles.go)
	signIns         signInGuard     // wrong passwords (see signin.go)
	holidayKeywords holidayKeywords // TMDB's ids for holiday keywords (see holidays.go)
	langs           languages       // profiles' languages (see languages.go)
	imports         importState     // bringing history over from another server (see imports.go)
	syncs           subSyncs        // subtitles being lined up with the audio (see subsync.go)

	// Translate looks up translations for every library, when people start
	// using a language; nil without an online provider that has them.
	Translate func(context.Context)

	// Plugins are the installed plugins (see plugins.go); nil means this
	// server doesn't run them. PluginCatalog lists the official ones; empty
	// for none.
	Plugins       *plugin.Manager
	PluginCatalog string

	// Live keeps track of open players and runs the event feed (see
	// live.go); nil makes one.
	Live     *live.Hub
	liveOnce sync.Once
	// Why playback stalled, per person and item (see diagnose.go).
	causesOnce sync.Once
	causeLog   *diagnose.Log

	// Together holds Watch together sessions (see together.go); nil makes one.
	Together     *together.Hub
	togetherOnce sync.Once

	// Podcasts follows podcast libraries' shows (see podcasts.go).
	// PodcastIndexBase is Podcast Index's API; empty is the real one.
	Podcasts         *podcast.Manager
	PodcastIndexBase string
	// RadioBase is Radio Browser's API, for finding stations; empty is the
	// real one. stationTitles has the song each station played last.
	RadioBase     string
	stationTitles radio.Titles
	// OpenSubtitlesBase is the OpenSubtitles API; empty is the real one.
	OpenSubtitlesBase string
	openSubs          openSubsState
	podcastCache      ttlCache // Podcast Index's answers

	// LiveTV keeps live TV sources up to date (see livetv.go); nil makes
	// one that only refreshes when asked.
	LiveTV     *livetv.Manager
	liveTVOnce sync.Once
	liveSigner livetv.Signer
	iptvOrg    *livetv.Catalog

	// BackgroundCtx scopes scans started by API calls; it outlives any one request.
	BackgroundCtx context.Context

	// Health keeps the admin dashboard's readings and log lines (see
	// health.go); nil makes one that has no log lines. Storage lists the
	// server's own folders, for its disk space.
	Health     *health.Monitor
	Storage    []StoragePath
	healthOnce sync.Once
	diskMu     sync.Mutex
	diskBusy   map[string]bool
	ffmpegOnce sync.Once
	ffmpegVer  string

	// Alerts emails and posts to webhooks when something needs an admin
	// (see alerts.go); nil makes one that only sends while the API runs.
	Alerts *alerts.Manager
	// Backups makes and restores copies of a SQLite database; nil makes none.
	Backups *backup.Manager
	// Database is where the database is, for moving it (see database.go).
	Database DatabaseInfo
	// Updates looks for newer versions and installs them where it can.
	Updates *update.Manager
	// Restart stops the server and starts it again (cmd/matinee); nil
	// when it can't restart itself.
	Restart    func()
	restarting atomic.Bool
	alertsOnce sync.Once
}

// APIVersion is the version of the documented API served under /api/v1
// (openapi.yaml). Changes within a version only add things; anything that
// would break an app goes in /api/v2.
const APIVersion = 1

type access int

const (
	public access = iota
	// reader routes only look and play, so devices on the home network can
	// use them without signing in (see home.go).
	reader
	signedIn
	adminOnly
)

type route struct {
	pattern string // "METHOD /path", relative to /api/v1
	access  access
	handler http.HandlerFunc
}

func (s *Server) routes() []route {
	return []route{
		{"GET /health", public, func(w http.ResponseWriter, r *http.Request) {
			// state is "restarting" while the server shuts down; players
			// compare bootId before and after losing the server (drain.go).
			writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "version": version.Version, "apiVersion": APIVersion,
				"state": s.serverState(), "bootId": bootID})
		}},
		{"GET /server", public, s.serverInfo},
		{"POST /server/proof", public, s.proveServer},
		{"GET /openapi.yaml", public, serveOpenAPI},
		{"GET /setup", public, s.getSetup},
		{"POST /setup", public, s.postSetup},
		{"POST /auth/login", public, s.login},
		{"POST /auth/logout", public, s.logout},
		{"POST /auth/device", public, s.startDeviceCode},
		{"POST /auth/device/token", public, s.pollDeviceCode},
		{"GET /auth/device/{code}", signedIn, grownUps(s.getDeviceCode)},
		{"GET /auth/device/pair/{pair}", signedIn, grownUps(s.getPairedDeviceCode)},
		{"POST /auth/device/{code}/approve", signedIn, grownUps(s.approveDeviceCode)},
		{"POST /auth/device/{code}/deny", signedIn, grownUps(s.denyDeviceCode)},

		{"GET /me", reader, s.me},
		{"GET /me/theme", reader, s.getMyTheme},
		{"PUT /me/theme", reader, s.putMyTheme},
		{"GET /me/language", reader, s.getMyLanguage},
		{"PUT /me/language", reader, s.putMyLanguage},
		{"GET /languages", public, s.listLanguages},
		{"GET /me/playback", reader, s.getMyPlayback},
		{"GET /streaming", reader, s.getStreaming},
		{"PUT /me/playback", reader, s.putMyPlayback},
		{"GET /me/home", reader, s.getMyHome},
		{"PUT /me/home", reader, s.putMyHome},
		{"POST /me/settings/reset", reader, s.resetMySettings},
		{"PUT /me/password", signedIn, s.changeMyPassword},
		{"GET /me/trakt", signedIn, s.getMyTrakt},
		{"PUT /me/trakt", signedIn, s.putMyTrakt},
		{"DELETE /me/trakt", signedIn, s.disconnectMyTrakt},
		{"POST /me/trakt/sign-in", signedIn, s.startTraktSignIn},
		{"DELETE /me/trakt/sign-in", signedIn, s.cancelTraktSignIn},
		{"POST /me/trakt/sync", signedIn, s.syncMyTrakt},
		{"GET /themes", public, s.listThemes},
		{"GET /profiles", reader, s.listProfiles},
		{"POST /profiles/select", reader, s.selectProfile},
		{"GET /profiles/manage", adminOnly, s.manageProfiles},
		{"POST /profiles", adminOnly, s.createProfile},
		{"PUT /profiles/{id}", adminOnly, s.updateProfile},
		{"DELETE /profiles/{id}", adminOnly, s.deleteProfile},
		{"GET /devices", signedIn, grownUps(s.listDevices)},
		{"DELETE /devices/{id}", signedIn, grownUps(s.deleteDevice)},
		{"GET /settings", adminOnly, s.getSettings},
		{"PUT /settings", adminOnly, s.putSettings},
		{"POST /settings/reset", adminOnly, s.resetSettings},
		{"GET /settings/connect/plans", adminOnly, s.connectPlans},
		{"POST /settings/connect/subscribe", adminOnly, s.connectSubscribe},
		{"POST /settings/connect/manage", adminOnly, s.connectManage},
		{"GET /users", adminOnly, s.listUsers},
		{"POST /users", adminOnly, s.createUser},
		{"PATCH /users/{id}", adminOnly, s.updateUser},
		{"PUT /users/{id}/password", adminOnly, s.resetPassword},
		{"DELETE /users/{id}", adminOnly, s.deleteUser},
		{"GET /invites", adminOnly, s.listInvites},
		{"POST /invites", adminOnly, s.createInvite},
		{"DELETE /invites/{code}", adminOnly, s.deleteInvite},
		{"GET /join/{code}", public, s.joinInfo},
		{"POST /join/{code}", public, s.acceptInvite},

		{"GET /libraries", reader, s.listLibraries},
		{"POST /libraries", adminOnly, s.createLibrary},
		{"PUT /libraries/{id}", adminOnly, s.updateLibrary},
		{"DELETE /libraries/{id}", adminOnly, s.deleteLibrary},
		{"POST /libraries/{id}/merge", adminOnly, s.mergeLibrary},
		{"POST /libraries/{id}/scan", adminOnly, s.scanLibrary},
		{"DELETE /libraries/{id}/scan", adminOnly, s.stopScan},
		{"POST /libraries/{id}/artwork", adminOnly, s.refreshLibraryArtwork},
		{"PUT /libraries/{id}/metadata-mode", adminOnly, s.setLibraryMetadataMode},
		{"GET /libraries/{id}/items", reader, s.libraryItems},
		{"GET /libraries/{id}/letters", reader, s.libraryLetters},
		{"GET /libraries/{id}/filters", reader, s.libraryFilters},
		{"GET /libraries/{id}/people", reader, s.libraryPeople},
		{"GET /libraries/{id}/series", reader, s.librarySeries},
		{"GET /libraries/{id}/narrators", reader, s.libraryNarrators},
		{"GET /libraries/{id}/labels", reader, s.libraryLabels},
		{"GET /items", reader, s.filterItems},
		{"GET /fs", adminOnly, s.browseFS},
		{"GET /import", adminOnly, s.importStatus},
		{"GET /import/find", adminOnly, s.findImports},
		{"POST /import/upload", adminOnly, s.uploadImport},
		{"POST /import/preview", adminOnly, s.previewImport},
		{"POST /import/run", adminOnly, s.runImport},
		{"GET /analysis", adminOnly, s.getAnalysis},
		{"PUT /analysis", adminOnly, s.putAnalysis},
		{"POST /items/{id}/analyze", adminOnly, s.analyzeItem},
		{"GET /admin/health", adminOnly, s.getHealth},
		{"GET /admin/encryption", adminOnly, s.getEncryption},
		{"GET /admin/logs", adminOnly, s.getLogs},
		{"GET /admin/logs/download", adminOnly, s.downloadLogs},
		{"GET /admin/logs/runs", adminOnly, s.getLogRuns},
		{"GET /admin/backups", adminOnly, s.getBackups},
		{"POST /admin/backups", adminOnly, s.makeBackup},
		{"PUT /admin/backups/settings", adminOnly, s.setBackupSettings},
		{"DELETE /admin/backups/restore", adminOnly, s.cancelRestore},
		{"GET /admin/backups/{name}", adminOnly, s.downloadBackup},
		{"DELETE /admin/backups/{name}", adminOnly, s.deleteBackup},
		{"POST /admin/backups/{name}/restore", adminOnly, s.restoreBackup},
		{"GET /admin/database", adminOnly, s.getDatabase},
		{"POST /admin/database/check", adminOnly, s.checkDatabaseMove},
		{"POST /admin/database/move", adminOnly, s.moveDatabase},
		{"DELETE /admin/database/move", adminOnly, s.cancelDatabaseMove},
		{"GET /notifications", signedIn, grownUps(s.listNotifications)},
		{"GET /messages", reader, s.listMyMessages},
		{"POST /messages/{id}/dismiss", reader, s.dismissMessage},
		{"GET /admin/messages", adminOnly, s.getMessageBoard},
		{"POST /admin/messages", adminOnly, s.postMessage},
		{"PUT /admin/messages/settings", adminOnly, s.putMessageSettings},
		{"DELETE /admin/messages/{id}", adminOnly, s.deleteMessage},
		{"POST /notifications/read", signedIn, grownUps(s.readNotifications)},
		{"POST /notifications/clear", signedIn, grownUps(s.clearNotifications)},
		{"GET /admin/updates", adminOnly, s.getUpdates},
		{"PUT /admin/updates", adminOnly, s.putUpdates},
		{"POST /admin/updates/check", adminOnly, s.checkUpdates},
		{"POST /admin/updates/apply", adminOnly, s.applyUpdate},
		{"POST /admin/restart", adminOnly, s.restartServer},
		{"GET /admin/notifications", adminOnly, s.getNotificationSettings},
		{"PUT /admin/notifications", adminOnly, s.putNotificationSettings},
		{"GET /admin/alerts", adminOnly, s.getAlerts},
		{"PUT /admin/alerts", adminOnly, s.putAlerts},
		{"POST /admin/alerts/test", adminOnly, s.testAlerts},
		{"GET /admin/metrics", adminOnly, s.getMetricsSettings},
		{"POST /admin/metrics/token", adminOnly, s.newMetricsToken},
		{"DELETE /admin/metrics/token", adminOnly, s.deleteMetricsToken},
		{"DELETE /admin/transcodes/{session}", adminOnly, s.stopTranscode},

		{"GET /home", reader, s.home},
		{"GET /rows/{id}", reader, s.rowPage},
		{"GET /search", reader, s.search},
		{"GET /search/people", reader, s.searchPeople},
		{"GET /search/play", reader, s.searchPlay},
		{"GET /items/{id}", reader, s.getItem},
		{"GET /items/{id}/children", reader, s.itemChildren},
		{"GET /items/{id}/tracks", reader, s.itemTracks},
		{"GET /items/{id}/levels", reader, s.itemLevels},
		{"GET /items/{id}/lyrics", reader, s.itemLyrics},
		{"GET /items/{id}/thumbnails", reader, s.itemThumbnails},
		{"GET /items/{id}/thumbnails/{sheet}", reader, s.thumbnailSheet},
		{"GET /items/{id}/book", reader, s.getBook},
		{"GET /podcasts/directory", reader, grownUps(s.podcastDirectory)},
		{"GET /podcasts/following", reader, s.followedPodcasts},
		{"GET /podcasts/auto-downloads", reader, s.autoDownloadEpisodes},
		{"POST /podcasts", signedIn, grownUps(s.addPodcast)},
		{"DELETE /podcasts/{id}", adminOnly, s.deletePodcast},
		{"POST /podcasts/{id}/refresh", signedIn, grownUps(s.refreshPodcast)},
		{"PUT /podcasts/{id}/follow", reader, s.followPodcast},
		{"DELETE /podcasts/{id}/follow", reader, s.unfollowPodcast},
		{"PUT /podcasts/{id}/played", reader, s.markPodcastPlayed},
		{"PUT /podcasts/{id}/downloads", reader, s.setPodcastDownloads},
		{"GET /libraries/{id}/stations", reader, s.libraryStations},
		{"GET /stations/directory", reader, grownUps(s.stationDirectory)},
		{"POST /stations", signedIn, grownUps(s.addStation)},
		{"PUT /stations/{id}", signedIn, grownUps(s.renameStation)},
		{"DELETE /stations/{id}", signedIn, grownUps(s.deleteStation)},
		{"GET /items/{id}/now", reader, s.stationNow},
		{"GET /libraries/{id}/opml", reader, s.exportPodcasts},
		{"POST /libraries/{id}/opml", signedIn, grownUps(s.importPodcasts)},
		{"GET /items/{id}/related", reader, s.itemRelated},
		{"GET /items/{id}/next", reader, s.itemNext},
		{"GET /items/{id}/shuffle", reader, s.shuffleStart},
		{"GET /people/{id}", reader, s.getPerson},
		{"GET /people/{id}/image", reader, s.personImage},
		{"PUT /items/{id}/progress", reader, s.setProgress},
		{"PUT /items/{id}/tracks", reader, s.setTrackChoice},
		{"GET /items/{id}/watched", reader, s.getWatched},
		{"PUT /items/{id}/watched", reader, s.setWatched},
		{"DELETE /continue-watching/{id}", reader, s.hideFromContinueWatching},
		{"GET /items/{id}/image/{type}", reader, s.itemImage},
		{"GET /items/{id}/covers", adminOnly, s.coverOptions},
		{"PUT /items/{id}/cover", adminOnly, s.setCover},
		{"GET /items/{id}/match", adminOnly, s.itemMatch},
		{"PUT /items/{id}/match", adminOnly, s.setItemMatch},
		{"DELETE /items/{id}/match", adminOnly, s.clearItemMatch},
		{"POST /items/{id}/refresh", adminOnly, s.refreshItem},
		{"PUT /items/{id}/details", adminOnly, s.editItemDetails},
		{"DELETE /items/{id}/details", adminOnly, s.unlockItemDetails},
		{"PUT /items/{id}/episode-order", adminOnly, s.setEpisodeOrder},
		{"DELETE /items/{id}/cover", adminOnly, s.resetCover},
		{"GET /items/{id}/file", reader, s.directFile},
		{"GET /items/{id}/audio", reader, s.itemAudio},
		{"POST /items/{id}/playback-report", reader, s.reportPlayback},
		{"GET /items/{id}/playback-why", reader, s.playbackWhy},
		{"GET /speedtest", reader, s.speedTest},
		{"GET /items/{id}/subtitles/{track}", reader, s.subtitleFile},
		{"GET /items/{id}/fonts", reader, s.itemFonts},
		{"GET /items/{id}/fonts/{font}", reader, s.itemFont},
		{"GET /items/{id}/subtitles/search", reader, grownUps(s.searchSubtitles)},
		{"POST /items/{id}/subtitles", reader, grownUps(s.addFoundSubtitle)},
		{"DELETE /items/{id}/subtitles/{track}", reader, grownUps(s.removeFoundSubtitle)},
		{"GET /items/{id}/subtitles/{track}/sync", reader, s.getSubtitleSync},
		{"POST /items/{id}/subtitles/{track}/sync", reader, grownUps(s.syncSubtitle)},
		{"DELETE /items/{id}/subtitles/{track}/sync", reader, grownUps(s.unsyncSubtitle)},
		{"GET /items/{id}/trailers", reader, s.listTrailers},
		{"GET /items/{id}/trailers/{trailer}/file", reader, s.trailerFile},
		{"POST /items/{id}/trailers/{trailer}/hls", reader, s.trailerHLS},
		{"GET /items/{id}/extras", reader, s.listExtras},
		{"GET /items/{id}/extras/{extra}/file", reader, s.extraFile},
		{"POST /items/{id}/extras/{extra}/hls", reader, s.extraHLS},
		{"GET /items/{id}/extras/{extra}/image", reader, s.extraImage},
		{"POST /items/{id}/hls", reader, s.startHLS},
		{"POST /gapless", reader, s.startGapless},
		{"PUT /items/{id}/gapless", signedIn, grownUps(s.setGapless)},
		{"GET /hls/{session}/{file}", reader, s.hlsFile},

		{"GET /collections", reader, s.listCollections},
		{"POST /collections", signedIn, s.createCollection},
		{"GET /collections/{id}", reader, s.getCollection},
		{"GET /pick", reader, s.pickSomething},
		{"PUT /collections/{id}", signedIn, s.updateCollection},
		{"DELETE /collections/{id}", signedIn, s.deleteCollection},
		{"PUT /collections/{id}/items/{item}", signedIn, s.addToCollection},
		{"DELETE /collections/{id}/items/{item}", signedIn, s.removeFromCollection},
		{"GET /box-sets/{id}", reader, s.getBoxSet},
		{"GET /watchlist", reader, s.getWatchList},
		{"PUT /watchlist/{id}", reader, s.addToWatchList},
		{"DELETE /watchlist/{id}", reader, s.removeFromWatchList},
		{"PUT /items/{id}/rating", reader, s.setRating},
		{"DELETE /items/{id}/rating", reader, s.clearRating},
		{"GET /playlists", reader, s.listPlaylists},
		{"POST /playlists", reader, s.createPlaylist},
		{"GET /playlists/{id}", reader, s.getPlaylist},
		{"PUT /playlists/{id}", reader, s.renamePlaylist},
		{"DELETE /playlists/{id}", reader, s.deletePlaylist},
		{"POST /playlists/{id}/items", reader, s.addToPlaylist},
		{"DELETE /playlists/{id}/entries/{entry}", reader, s.removeFromPlaylist},
		{"PUT /playlists/{id}/order", reader, s.orderPlaylist},

		{"GET /downloads/qualities", signedIn, s.downloadQualities},
		{"POST /downloads", signedIn, s.createDownload},
		{"GET /downloads", signedIn, s.listDownloads},
		{"GET /downloads/{id}", signedIn, s.getDownload},
		{"DELETE /downloads/{id}", signedIn, s.deleteDownload},
		{"POST /downloads/{id}/finished", signedIn, s.finishDownload},
		{"GET /downloads/{id}/file", signedIn, s.downloadFile},
		{"POST /sync/progress", signedIn, s.syncProgress},

		{"GET /integrations", adminOnly, s.getIntegrations},
		{"PUT /integrations/{app}", adminOnly, s.putIntegration},
		{"DELETE /integrations/{app}", adminOnly, s.deleteIntegration},
		{"POST /integrations/{app}/test", adminOnly, s.testIntegration},
		{"GET /integrations/boxoffice", adminOnly, s.getBoxOffice},
		{"PUT /integrations/boxoffice", adminOnly, s.putBoxOffice},
		{"DELETE /integrations/boxoffice", adminOnly, s.deleteBoxOffice},
		{"POST /integrations/boxoffice/test", adminOnly, s.testBoxOffice},
		{"POST /integrations/boxoffice/find", adminOnly, s.findBoxOffice},
		{"GET /integrations/opensubtitles", adminOnly, s.getOpenSubtitles},
		{"PUT /integrations/opensubtitles", adminOnly, s.putOpenSubtitles},
		{"DELETE /integrations/opensubtitles", adminOnly, s.deleteOpenSubtitles},
		{"GET /integrations/omdb", adminOnly, s.getOMDb},
		{"PUT /integrations/omdb", adminOnly, s.putOMDb},
		{"DELETE /integrations/omdb", adminOnly, s.deleteOMDb},
		{"GET /integrations/trakt", adminOnly, s.getTraktApp},
		{"PUT /integrations/trakt", adminOnly, s.putTraktApp},
		{"DELETE /integrations/trakt", adminOnly, s.deleteTraktApp},
		{"GET /integrations/podcastindex", adminOnly, s.getPodcastIndex},
		{"PUT /integrations/podcastindex", adminOnly, s.putPodcastIndex},
		{"DELETE /integrations/podcastindex", adminOnly, s.deletePodcastIndex},
		{"GET /integrations/overseerr", adminOnly, s.getOverseerr},
		{"PUT /integrations/overseerr", adminOnly, s.putOverseerr},
		{"DELETE /integrations/overseerr", adminOnly, s.deleteOverseerr},
		{"POST /integrations/overseerr/test", adminOnly, s.testOverseerr},
		{"GET /discover", reader, grownUps(s.discover)},
		{"GET /discover/search", reader, grownUps(s.discoverSearch)},
		{"GET /discover/rows/{id}", reader, grownUps(s.discoverRowPage)},
		{"GET /discover/watch", reader, grownUps(s.discoverWatch)},
		{"POST /discover/requests", signedIn, grownUps(s.discoverRequest)},
		{"GET /requests/options", reader, grownUps(s.getRequestOptions)},
		{"GET /requests/search", signedIn, grownUps(s.searchTitles)},
		{"GET /requests", signedIn, grownUps(s.listRequests)},
		{"POST /requests", signedIn, grownUps(s.createRequest)},
		{"POST /requests/{id}/approve", adminOnly, s.approveRequest},
		{"POST /requests/{id}/decline", adminOnly, s.declineRequest},
		{"DELETE /requests/{id}", signedIn, grownUps(s.deleteRequest)},
		{"GET /boxoffice/coming-soon", reader, grownUps(s.getComingSoon)},
		{"POST /boxoffice/notify-me", signedIn, grownUps(s.postNotifyMe)},
		{"GET /items/{id}/editions", signedIn, grownUps(s.getItemEditions)},
		{"POST /items/{id}/editions", signedIn, grownUps(s.postItemEdition)},
		{"POST /items/{id}/copy", signedIn, grownUps(s.postItemCopy)},
		{"GET /upcoming", reader, grownUps(s.upcoming)},
		{"GET /items/{id}/quality", adminOnly, s.getItemQuality},
		{"PUT /items/{id}/quality", adminOnly, s.putItemQuality},
		{"POST /items/{id}/issues", signedIn, grownUps(s.reportIssue)},
		{"GET /issues", signedIn, grownUps(s.listIssues)},
		{"POST /issues/{id}/resolve", adminOnly, s.resolveIssue},
		{"POST /issues/{id}/replace", adminOnly, s.replaceIssue},

		{"GET /library-kinds", adminOnly, s.listLibraryKinds},
		{"GET /plugins", adminOnly, s.listPlugins},
		{"POST /plugins", adminOnly, s.installPlugin},
		{"GET /plugins/catalog", adminOnly, s.pluginCatalog},
		{"PUT /plugins/{plugin}", adminOnly, s.updatePlugin},
		{"DELETE /plugins/{plugin}", adminOnly, s.removePlugin},
		{"GET /plugins/{plugin}/files/{path...}", public, s.pluginFile},
		{"GET /plugins/{plugin}/storage", reader, s.listPluginStorage},
		{"GET /plugins/{plugin}/storage/{key...}", reader, s.getPluginValue},
		{"PUT /plugins/{plugin}/storage/{key...}", reader, s.putPluginValue},
		{"DELETE /plugins/{plugin}/storage/{key...}", reader, s.deletePluginValue},
		{"GET /plugins/{plugin}/libraries/{id}/file", reader, s.pluginLibraryFile},
		{"GET /players", reader, s.listPlayers},

		{"PUT /clients/{client}", reader, s.putClient},
		{"DELETE /clients/{client}", reader, s.deleteClient},
		{"GET /clients/{client}/commands", reader, s.clientCommands},
		{"GET /clients", signedIn, grownUps(s.listClients)},
		{"GET /clients/{client}", signedIn, grownUps(s.getClient)},
		{"POST /clients/{client}/commands", signedIn, grownUps(s.sendCommand)},
		{"GET /events", signedIn, grownUps(s.events)},

		{"POST /together", reader, s.startTogether},
		{"GET /together/{code}", reader, s.peekTogether},
		{"POST /together/{code}/join", reader, s.joinTogether},
		{"POST /together/{code}/actions", reader, s.actTogether},
		{"GET /together/{code}/state", reader, s.togetherState},
		{"DELETE /together/{code}/members/{client}", reader, s.leaveTogether},
		{"POST /together/{code}/end", reader, s.endTogether},
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	if s.Art != nil && s.Art.Chosen == nil {
		s.Art.Chosen = s.chosenCover
	}

	// Kubernetes probes: alive means the process answers, ready means the
	// database does too and the server isn't shutting down.
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if s.draining.Load() {
			http.Error(w, "restarting", http.StatusServiceUnavailable)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := s.Store.Ping(ctx); err != nil {
			http.Error(w, "database unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte("ok"))
	})

	for _, rt := range append(append(append(s.routes(), s.liveRoutes()...), s.gameRoutes()...), append(append(s.playStationRoutes(), s.steamPCRoutes()...), s.xboxRoutes()...)...) {
		var h http.Handler = rt.handler
		if rt.access != public {
			h = s.requireUser(rt.handler, rt.access)
		}
		method, path, _ := strings.Cut(rt.pattern, " ")
		mux.Handle(method+" /api/v1"+path, h)
		// The same routes without a version, as served before /api/v1, for web
		// players that were open during an upgrade. New clients use /api/v1.
		mux.Handle(method+" /api"+path, h)
	}

	// Prometheus, with the token from Settings (see metrics.go).
	mux.HandleFunc("GET /metrics", s.metrics)
	// A short JSON summary for dashboards, with the same token (stats.go).
	mux.HandleFunc("GET /stats", s.stats)
	// Go's profiler, with the same token, for chasing slowness and leaks
	// (see profiling.go).
	mux.HandleFunc("GET /debug/pprof/{profile...}", s.pprof)

	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "no such endpoint")
	})
	mux.Handle("/", s.webHandler())
	return s.logRequests(s.markRestarting(allowOtherOrigins(mux)))
}

// ---- helpers ----

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// writeLargeJSON is writeJSON compressed for clients that accept gzip, for
// lists that can run to megabytes, like a library of thousands of movies.
func writeLargeJSON(w http.ResponseWriter, r *http.Request, v any) {
	w.Header().Add("Vary", "Accept-Encoding")
	if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		writeJSON(w, http.StatusOK, v)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Encoding", "gzip")
	gz, _ := gzip.NewWriterLevel(w, gzip.BestSpeed)
	json.NewEncoder(gz).Encode(v)
	gz.Close()
}

// writeError answers with an error in English, and its code, which the web
// player and the apps show in their own language (i18n/locales/*/errors.json).
func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg, "code": errorCode(msg)})
}

// writeErrorWith is writeError for a message that names something, such as a
// title: template marks each name {{like_this}}, and params has them, so a
// client can put them into the message in its own language.
func writeErrorWith(w http.ResponseWriter, status int, template string, params map[string]string) {
	msg := template
	for k, v := range params {
		msg = strings.ReplaceAll(msg, "{{"+k+"}}", v)
	}
	writeJSON(w, status, map[string]any{"error": msg, "code": errorCode(template), "params": params})
}

// errorCode names an error message for the catalog: "no such theme" is
// no_such_theme, and "{{title}} is already on its way" is
// title_is_already_on_its_way. Messages with details pasted in get codes the
// catalog doesn't have, and show in English.
func errorCode(msg string) string {
	var b strings.Builder
	under := false
	for _, r := range strings.ToLower(msg) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			if under && b.Len() > 0 {
				b.WriteByte('_')
			}
			b.WriteRune(r)
			under = false
		} else if r != '\'' {
			under = true
		}
	}
	return b.String()
}

func (s *Server) serverError(w http.ResponseWriter, err error) {
	if errors.Is(err, context.Canceled) {
		// The player went away (or asked for something else) first; nothing
		// went wrong on the server, so it's no error on the dashboard.
		s.Log.Debug("request canceled", "err", err)
		writeError(w, http.StatusInternalServerError, "something went wrong")
		return
	}
	s.Log.Error("request failed", "err", err)
	writeError(w, http.StatusInternalServerError, "something went wrong")
}

func readJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

func pathID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id, err == nil
}

func currentUser(r *http.Request) store.User {
	u, _ := auth.UserFrom(r.Context())
	return u
}

func (s *Server) requireUser(h http.HandlerFunc, level access) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := auth.Token(r)
		if token == "" && level == reader {
			ok, err := s.homeAccess(r)
			if err != nil {
				s.serverError(w, err)
				return
			}
			if ok {
				guest, err := s.Store.HomeGuest(r.Context())
				if err != nil {
					s.serverError(w, err)
					return
				}
				h(w, r.WithContext(store.WithLanguage(auth.WithUser(r.Context(), guest), s.requestLanguage(r, guest))))
				return
			}
		}
		if token == "" {
			writeError(w, http.StatusUnauthorized, "sign in required")
			return
		}
		u, homeOnly, err := s.Store.SessionUser(r.Context(), token)
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusUnauthorized, "sign in required")
			return
		}
		if err != nil {
			s.serverError(w, err)
			return
		}
		if homeOnly {
			// A profile picked at home without signing in: it can only look
			// and play, and only from home.
			ok, err := s.homeAccess(r)
			if err != nil {
				s.serverError(w, err)
				return
			}
			if !ok || level > reader {
				writeError(w, http.StatusUnauthorized, "sign in required")
				return
			}
		}
		if level == adminOnly && !u.IsAdmin {
			writeError(w, http.StatusForbidden, "admins only")
			return
		}
		h(w, r.WithContext(store.WithLanguage(auth.WithUser(r.Context(), u), s.requestLanguage(r, u))))
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status  int
	traffic *health.Traffic // counts bytes sent, for the dashboard
}

func (s *statusRecorder) WriteHeader(code int) { s.status = code; s.ResponseWriter.WriteHeader(code) }

func (s *statusRecorder) Write(b []byte) (int, error) {
	n, err := s.ResponseWriter.Write(b)
	s.traffic.Sent(n)
	return n, err
}

// ReadFrom keeps the connection's own ReadFrom (sendfile, for video
// files) while counting what it sends.
func (s *statusRecorder) ReadFrom(r io.Reader) (int64, error) {
	var n int64
	var err error
	if rf, ok := s.ResponseWriter.(io.ReaderFrom); ok {
		n, err = rf.ReadFrom(r)
	} else {
		n, err = io.Copy(struct{ io.Writer }{s.ResponseWriter}, r)
	}
	s.traffic.Sent(int(n))
	return n, err
}

// Unwrap lets http.ResponseController reach the connection, for streams.
func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		traffic := &s.health().Traffic
		rec := &statusRecorder{ResponseWriter: w, status: 200, traffic: traffic}
		next.ServeHTTP(rec, r)
		traffic.Answered(rec.status)
		if strings.HasPrefix(r.URL.Path, "/api/") && !strings.HasPrefix(r.URL.Path, "/api/hls/") && !strings.HasPrefix(r.URL.Path, "/api/v1/hls/") {
			// Rejected requests are logged by default, so "it failed" shows up in the pod logs.
			level := slog.LevelDebug
			if rec.status >= 400 && rec.status != http.StatusUnauthorized {
				level = slog.LevelInfo
			}
			s.Log.Log(r.Context(), level, "http", "method", r.Method, "path", r.URL.Path, "status", rec.status, "took", time.Since(start))
		}
	})
}

// ---- setup and auth ----

func (s *Server) getSetup(w http.ResponseWriter, r *http.Request) {
	n, err := s.Store.CountUsers(r.Context())
	if err != nil {
		s.serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"needsSetup": n == 0})
}

type credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (c credentials) validate() string {
	switch {
	case strings.TrimSpace(c.Username) == "":
		return "username is required"
	}
	return validatePassword(c.Password)
}

// validatePassword says what's wrong with a new password, or "" if nothing.
func validatePassword(pw string) string {
	switch {
	case len([]rune(pw)) < 8:
		return "password must be at least 8 characters"
	case len(pw) > 72: // bcrypt's limit
		return "password must be at most 72 bytes"
	}
	return ""
}

// postSetup creates the first (admin) account. It only works once.
func (s *Server) postSetup(w http.ResponseWriter, r *http.Request) {
	var c credentials
	if err := readJSON(r, &c); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if msg := c.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	n, err := s.Store.CountUsers(r.Context())
	if err != nil {
		s.serverError(w, err)
		return
	}
	if n > 0 {
		writeError(w, http.StatusConflict, "setup is already done")
		return
	}
	hash, err := auth.HashPassword(c.Password)
	if err != nil {
		s.serverError(w, err)
		return
	}
	if _, err := s.Store.CreateUser(r.Context(), strings.TrimSpace(c.Username), hash, true); err != nil {
		s.serverError(w, err)
		return
	}
	s.login(w, r.WithContext(context.WithValue(r.Context(), credsKey{}, loginRequest{credentials: c})))
}

type credsKey struct{}

type loginRequest struct {
	credentials
	// Apps name themselves so people can tell their devices apart; browsers
	// are named from their User-Agent.
	DeviceName string `json:"deviceName"`
	Platform   string `json:"platform"`
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	req, ok := r.Context().Value(credsKey{}).(loginRequest)
	if !ok {
		if err := readJSON(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request")
			return
		}
	}
	keys, home := s.signInKeys(r, req.Username)
	if wait := s.signIns.locked(keys); wait > 0 && !home {
		tooManySignIns(w, wait)
		return
	}
	u, token, err := auth.Login(r.Context(), s.Store, strings.TrimSpace(req.Username), req.Password, requestDevice(r, req.DeviceName, req.Platform))
	if errors.Is(err, auth.ErrBadCredentials) {
		if !home {
			s.signIns.record(keys, false)
		}
		s.Log.Info("wrong password", "from", r.RemoteAddr)
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	if err != nil {
		s.serverError(w, err)
		return
	}
	s.signIns.record(keys, true)
	setSessionCookie(w, r, token)
	writeJSON(w, http.StatusOK, map[string]any{"user": u, "token": token})
}

func setSessionCookie(w http.ResponseWriter, r *http.Request, token string) {
	http.SetCookie(w, &http.Cookie{
		Name: auth.CookieName, Value: token, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: r.TLS != nil, MaxAge: int(auth.SessionTTL.Seconds()),
	})
}

// requestDevice names the device a request comes from.
func requestDevice(r *http.Request, name, platform string) store.Device {
	name, platform = clip(strings.TrimSpace(name), 80), clip(strings.ToLower(strings.TrimSpace(platform)), 20)
	if name == "" {
		name = auth.BrowserName(r.UserAgent())
		if platform == "" {
			platform = "web"
		}
	}
	return store.Device{Name: name, Platform: platform}
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if token := auth.Token(r); token != "" {
		s.Store.DeleteSession(r.Context(), token)
	}
	http.SetCookie(w, &http.Cookie{Name: auth.CookieName, Value: "", Path: "/", MaxAge: -1})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, currentUser(r))
}

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.Store.Users(r.Context())
	if err != nil {
		s.serverError(w, err)
		return
	}
	libs, err := s.Store.FriendLibraries(r.Context())
	if err != nil {
		s.serverError(w, err)
		return
	}
	out := make([]friendView, 0, len(users))
	for _, u := range users {
		v := friendView{User: u}
		if u.Friend {
			v.Libraries = libs[u.ID]
		}
		out = append(out, v)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) createUser(w http.ResponseWriter, r *http.Request) {
	var req struct {
		credentials
		IsAdmin bool `json:"isAdmin"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if msg := req.validate(); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		s.serverError(w, err)
		return
	}
	u, err := s.Store.CreateUser(r.Context(), strings.TrimSpace(req.Username), hash, req.IsAdmin)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			writeError(w, http.StatusConflict, "that username is taken")
			return
		}
		s.serverError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, u)
}

// ---- libraries ----

type libraryView struct {
	store.Library
	Scanning bool `json:"scanning"`
	// ScanReason is what started the running scan (scan.Reason).
	ScanReason scan.Reason `json:"scanReason,omitempty"`
	// Watch says how each folder is watched for new files (scan.FolderWatch).
	Watch []scan.FolderWatch `json:"watch"`
	// Skipped is what the last full scan left out and why, such as arcade
	// sets in a Games library (scan.SkipCount).
	Skipped []scan.SkipCount `json:"skipped,omitempty"`
	// Counts are how many titles (movies, shows, artists) and how many
	// files the library has, for admins who ask with ?counts=1, such as
	// Home Assistant's sensors.
	Titles *int `json:"titles,omitempty"`
	Files  *int `json:"files,omitempty"`
}

func (s *Server) libraryView(l store.Library, scanning bool) libraryView {
	v := libraryView{Library: l, Scanning: scanning}
	if scanning && s.Scanner != nil {
		v.ScanReason = s.Scanner.Reason(l.ID)
	}
	if s.Watcher != nil {
		v.Watch = s.Watcher.Status(l.ID)
	}
	if v.Watch == nil {
		v.Watch = []scan.FolderWatch{}
	}
	if s.Scanner != nil {
		v.Skipped = s.Scanner.Skipped(l.ID)
	}
	return v
}

func (s *Server) listLibraries(w http.ResponseWriter, r *http.Request) {
	libs, err := s.Store.Libraries(r.Context())
	if err != nil {
		s.serverError(w, err)
		return
	}
	admin := currentUser(r).IsAdmin
	var counts map[int64]store.LibraryCount
	if r.URL.Query().Get("counts") == "1" && admin {
		if counts, err = s.Store.LibraryCounts(r.Context()); err != nil {
			s.serverError(w, err)
			return
		}
	}
	out := []libraryView{}
	for _, l := range libs {
		ok, err := s.Store.LibraryVisible(r.Context(), currentUser(r), l.ID)
		if err != nil {
			s.serverError(w, err)
			return
		}
		if ok {
			v := s.libraryView(l, s.Scanner.Running(l.ID))
			if !admin {
				// Folders and what the scan left out are for the admins
				// who set the library up, not for everyone who watches it.
				v.Paths, v.Watch, v.Skipped = []string{}, []scan.FolderWatch{}, nil
			}
			if counts != nil {
				c := counts[l.ID]
				v.Titles, v.Files = &c.Titles, &c.Files
			}
			out = append(out, v)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) createLibrary(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name  string   `json:"name"`
		Kind  string   `json:"kind"`
		Paths []string `json:"paths"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	if _, ok := scan.KindByName(req.Kind); !ok {
		writeError(w, http.StatusBadRequest, "kind must be one of: "+strings.Join(scan.KindNames(), ", "))
		return
	}
	if req.Kind == "podcasts" {
		// Shows come from their feeds; a podcast library has no folders.
		req.Paths = nil
	} else if len(req.Paths) == 0 {
		writeError(w, http.StatusBadRequest, "add at least one folder")
		return
	}
	paths, ok := s.libraryFolders(w, r, 0, nil, req.Paths)
	if !ok {
		return
	}
	lib, err := s.Store.CreateLibrary(r.Context(), req.Name, req.Kind, paths)
	if err != nil {
		s.serverError(w, err)
		return
	}
	s.Scanner.Start(s.BackgroundCtx, lib)
	if s.Watcher != nil {
		s.Watcher.Reload()
	}
	writeJSON(w, http.StatusCreated, s.libraryView(lib, true))
}

func (s *Server) deleteLibrary(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "bad id")
		return
	}
	if err := s.Store.DeleteLibrary(r.Context(), id); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "library not found")
		return
	} else if err != nil {
		s.serverError(w, err)
		return
	}
	if s.Watcher != nil {
		s.Watcher.Reload()
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) scanLibrary(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "bad id")
		return
	}
	lib, err := s.Store.Library(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "library not found")
		return
	} else if err != nil {
		s.serverError(w, err)
		return
	}
	if lib.Kind == "podcasts" && s.Podcasts != nil {
		// Every show's feed, now, however recently it was checked.
		go s.Podcasts.RefreshLibrary(s.BackgroundCtx, lib)
	} else {
		s.Scanner.Start(scan.WithReason(s.BackgroundCtx, scan.ReasonManual), lib)
	}
	w.WriteHeader(http.StatusAccepted)
}

// stopScan stops a library's running scan, whatever started it. What it
// found so far stays; files it didn't get to are looked at next time.
func (s *Server) stopScan(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "bad id")
		return
	}
	if !s.Scanner.Stop(id) {
		writeError(w, http.StatusConflict, "this library isn't being scanned")
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

// refreshLibraryArtwork looks again for the covers and photos a music or
// audiobook library is missing: in the folders, where covers added since
// the last scan turn up, and online, for everything without one of its own.
func (s *Server) refreshLibraryArtwork(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "bad id")
		return
	}
	lib, err := s.Store.Library(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "library not found")
		return
	} else if err != nil {
		s.serverError(w, err)
		return
	}
	if lib.Kind != "music" && lib.Kind != "audiobooks" {
		writeError(w, http.StatusBadRequest, "only music and audiobook libraries")
		return
	}
	n, err := s.Store.ResetArtLookups(r.Context(), lib.ID)
	if err != nil {
		s.serverError(w, err)
		return
	}
	// A full scan checks the folders, then looks up what's still missing.
	s.Scanner.Start(s.BackgroundCtx, lib)
	writeJSON(w, http.StatusAccepted, map[string]int64{"lookingUp": n})
}

// browseFS lists subfolders so admins can pick library folders from the browser.
// paths has each subfolder's full path, so the browser needn't know how this
// server's paths are written. On Windows, / lists the drives (drives is true),
// since there's no one root above them.
func (s *Server) browseFS(w http.ResponseWriter, r *http.Request) {
	dir := r.URL.Query().Get("path")
	if dir == "" {
		dir = s.MediaRoot
	}
	if dir == "" {
		dir = "/"
	}
	if isDriveList(dir) {
		drives := listDrives()
		writeJSON(w, http.StatusOK, map[string]any{"path": "/", "parent": "/", "dirs": drives, "paths": drives, "drives": true})
		return
	}
	dir = filepath.Clean(dir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		writeError(w, http.StatusBadRequest, "can't read that folder")
		return
	}
	dirs := []string{}
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			dirs = append(dirs, e.Name())
		}
	}
	sort.Strings(dirs)
	paths := make([]string, len(dirs))
	for i, d := range dirs {
		paths[i] = filepath.Join(dir, d)
	}
	writeJSON(w, http.StatusOK, map[string]any{"path": dir, "parent": parentDir(dir), "dirs": dirs, "paths": paths})
}

// ---- browsing ----

func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	ctx, uid := r.Context(), currentUser(r).ID
	now := today()
	// One more than a row shows says whether it has more.
	cont, err := s.Store.ContinueWatching(ctx, uid, continueItems+1)
	if err != nil {
		s.serverError(w, err)
		return
	}
	homeChoices, err := s.myHome(r)
	if err != nil {
		s.serverError(w, err)
		return
	}
	recent, err := s.Store.RecentlyAdded(ctx, uid, homeRowItems+1, homeChoices.HideWatchedRecent)
	if err != nil {
		s.serverError(w, err)
		return
	}
	watchList, err := s.Store.WatchList(ctx, uid, homeRowItems+1)
	if err != nil {
		s.serverError(w, err)
		return
	}
	releases, err := s.Store.NewReleases(ctx, uid, now.Year()-newReleaseYrs+1, homeRowItems+1)
	if err != nil {
		s.serverError(w, err)
		return
	}
	listening, err := s.Store.ContinueListening(ctx, uid, continueItems+1)
	if err != nil {
		s.serverError(w, err)
		return
	}
	episodes, err := s.Store.NewEpisodes(ctx, uid, now.AddDate(0, 0, -newEpisodeDays).Unix(), homeRowItems+1)
	if err != nil {
		s.serverError(w, err)
		return
	}
	// Recently added, split by kind: a row each for movies, TV shows,
	// music, audiobooks and podcasts that have any. Apps that know these
	// show them instead of the mixed recentlyAdded list.
	recentRows := []HomeRow{}
	for _, kind := range store.RecentlyAddedKinds {
		items, err := s.Store.RecentlyAddedOf(ctx, uid, kind, homeRowItems+1, homeChoices.HideWatchedRecent)
		if err != nil {
			s.serverError(w, err)
			return
		}
		if len(items) == 0 {
			continue
		}
		row := HomeRow{ID: rowRecent + ":" + kind, Title: recentRowTitles[kind], Kind: kind}
		row.Items, row.More = cut(items, homeRowItems)
		recentRows = append(recentRows, row)
	}
	more := map[string]bool{}
	cont, more[rowContinue] = cut(cont, continueItems)
	recent, more[rowRecent] = cut(recent, homeRowItems)
	watchList, more[rowWatchList] = cut(watchList, homeRowItems)
	releases, more[rowReleases] = cut(releases, homeRowItems)
	pinned, err := s.pinnedRows(ctx, currentUser(r))
	if err != nil {
		s.serverError(w, err)
		return
	}
	rows, err := s.genreRows(ctx, uid, now)
	if err != nil {
		s.serverError(w, err)
		return
	}
	holidayRows, err := s.holidayRows(ctx, uid, now)
	if err != nil {
		s.serverError(w, err)
		return
	}
	// Books and episodes someone is listening to come first, then new
	// episodes of the shows they follow, then a holiday coming up,
	// then pinned collections, then the day's genres.
	rows = append(append(holidayRows, pinned...), rows...)
	// What Box Office is about to clear out comes before those, while
	// there's still time to watch it.
	leaving, err := s.leavingSoon(ctx, currentUser(r), homeRowItems+1)
	if err != nil {
		s.serverError(w, err)
		return
	}
	if len(leaving) > 0 {
		row := HomeRow{ID: rowLeaving, Title: "Leaving soon"}
		row.Items, row.More = cut(leaving, homeRowItems)
		rows = append([]HomeRow{row}, rows...)
	}
	if len(episodes) > 0 {
		row := HomeRow{ID: rowNewEpisodes, Title: "New episodes"}
		row.Items, row.More = cut(episodes, homeRowItems)
		rows = append([]HomeRow{row}, rows...)
	}
	if len(listening) > 0 {
		row := HomeRow{ID: rowListening, Title: "Continue listening"}
		row.Items, row.More = cut(listening, continueItems)
		rows = append([]HomeRow{row}, rows...)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"continueWatching": cont, "watchList": watchList, "recentlyAdded": recent,
		"recentlyAddedRows": recentRows, "newReleases": releases, "rows": rows,
		// Which of the lists above have more titles than they show (see rows.go).
		"more": more,
	})
}

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	items, err := s.Store.Search(r.Context(), currentUser(r).ID, r.URL.Query().Get("q"), 50)
	if err != nil {
		s.serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

// searchPeople finds cast members by name, as search finds what they're
// in, for the People row above the results.
func (s *Server) searchPeople(w http.ResponseWriter, r *http.Request) {
	people, err := s.Store.SearchPeople(r.Context(), currentUser(r).ID, r.URL.Query().Get("q"), 12)
	if err != nil {
		s.serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, people)
}

func (s *Server) loadItem(w http.ResponseWriter, r *http.Request) (store.Item, bool) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "bad id")
		return store.Item{}, false
	}
	it, err := s.Store.Item(r.Context(), currentUser(r).ID, id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "item not found")
		return it, false
	}
	if err != nil {
		s.serverError(w, err)
		return it, false
	}
	return it, true
}

type itemView struct {
	store.Item
	MimeType  string           `json:"mimeType,omitempty"`
	Subtitles []subtitle.Track `json:"subtitles,omitempty"`
	// SubtitleSearch says the person can look for more subtitles online.
	SubtitleSearch bool         `json:"subtitleSearch,omitempty"`
	Parents        []store.Item `json:"parents"` // root first: show, season
	// MediaInfo is the background analysis of a file, every stream in
	// detail; absent until the file is analyzed. MediaInfoStale is true
	// while the file changed and is waiting to be analyzed again.
	MediaInfo      *probe.MediaInfo `json:"mediaInfo,omitempty"`
	MediaInfoStale bool             `json:"mediaInfoStale,omitempty"`
	// Intro is where an episode's intro plays, from its chapters or found
	// by matching the season's audio; absent when unknown.
	Intro *introView `json:"intro,omitempty"`
	// EndCredits is where an episode's or movie's closing credits are, from
	// its chapters, the season's audio or the picture going dark; absent
	// when unknown. (Credits is the cast and crew.)
	EndCredits *endCreditsView `json:"endCredits,omitempty"`
	// Chapters are a video's own marked chapters, in order, for marks on
	// the seek bar; absent when it has fewer than two or isn't analyzed.
	Chapters []probe.Chapter `json:"chapters,omitempty"`
	// FilePath is where the file is on the server, for admins only.
	FilePath string `json:"filePath,omitempty"`
	FileSize int64  `json:"fileSize,omitempty"`
	// Details and Credits are set for movies, shows, seasons and episodes
	// once looked up; Details stays absent until then.
	Details *store.Details `json:"details,omitempty"`
	Credits *store.Credits `json:"credits,omitempty"`
	// Scores are a movie's or show's IMDb, Rotten Tomatoes and Metacritic
	// scores; absent until looked up, or when it has none.
	Scores *store.Scores `json:"scores,omitempty"`
	// Podcast is a show's feed and whether the person follows it; Episode
	// is a podcast episode's link and type.
	Podcast *podcastView       `json:"feed,omitempty"`
	Episode *store.EpisodeInfo `json:"episode,omitempty"`
	// Versions are the files of a movie or episode with more than one,
	// the title's own first; absent when it has only one.
	Versions []versionView `json:"versions,omitempty"`
	// StreamedGame says the item is a game this server plays itself and
	// streams to the app (POST /items/{id}/game).
	StreamedGame bool `json:"streamedGame,omitempty"`
	// NoEmulator says the item is a game of a Games library that no
	// emulator on this server plays (yet), such as a Switch game.
	NoEmulator bool `json:"noEmulator,omitempty"`
	// TrackPick is which sound and subtitles a video starts with, for this
	// person (see trackpick.go).
	TrackPick *trackPickView `json:"trackPick,omitempty"`
	// Loudness is how loud the video measured, for Volume boost; absent
	// until it's measured (see boost.go).
	Loudness *loudnessView `json:"loudness,omitempty"`
	// EpisodeOrder is how a show's episodes named by their number from the
	// first ("Show - 0123") are put in seasons: aired, dvd or absolute.
	// Absent for shows without such episodes.
	EpisodeOrder string `json:"episodeOrder,omitempty"`
	// Absolute is an episode's number from the show's first, when its file
	// is named that way.
	Absolute int `json:"absolute,omitempty"`
}

func (s *Server) getItem(w http.ResponseWriter, r *http.Request) {
	it, ok := s.loadItem(w, r)
	if !ok {
		return
	}
	v := itemView{Item: it, Parents: []store.Item{}}
	if it.Playable {
		v.MimeType = stream.MimeType(it.Path)
		v.MediaInfo, v.MediaInfoStale = s.mediaInfo(r, it)
		v.Intro = s.intro(r.Context(), it, v.MediaInfo)
		v.EndCredits = s.endCredits(r.Context(), it, v.MediaInfo)
		if mi := v.MediaInfo; mi != nil && mi.ChapterList != nil {
			if it.VideoCodec != "" && len(mi.ChapterList) >= 2 {
				v.Chapters = mi.ChapterList
			}
			c := *mi
			c.ChapterList = nil
			v.MediaInfo = &c
		}
		// Apps from before endCredits start Up next at mediaInfo.creditsMs.
		// Credits with something after them leave it at the end, so that
		// plays too.
		if c := v.EndCredits; c != nil && c.EndMs == 0 && v.MediaInfo != nil && v.MediaInfo.CreditsMs == 0 {
			mi := *v.MediaInfo
			mi.CreditsMs = c.StartMs
			v.MediaInfo = &mi
		}
		v.FileSize = it.Size
		if currentUser(r).IsAdmin {
			v.FilePath = it.Path
		}
		if len(it.Parts) > 1 {
			// A movie in parts plays as one video through the server. Its
			// intro and chapters are in its first part, but the credits
			// found are where that part ends.
			v.MimeType, v.EndCredits = "", nil
			v.FileSize = 0
			for _, p := range it.Parts {
				v.FileSize += p.Size
			}
			if mi := v.MediaInfo; mi != nil {
				c := *mi
				c.CreditsMs = 0
				if it.DurationMs != nil {
					c.DurationMs = *it.DurationMs
				}
				v.MediaInfo = &c
			}
		}
	}
	if it.Kind == "game" && it.Path != "" && s.Games != nil {
		_, v.StreamedGame = s.Games.SystemForGame(it.Path, gamelib.SystemKey(it.PluginData))
		v.NoEmulator = !v.StreamedGame && gamelib.InLibrary(it.PluginData)
	}
	if it.Playable && it.VideoCodec != "" {
		v.Subtitles = s.subtitleTracks(r.Context(), it)
		v.SubtitleSearch = s.canFindSubtitles(r.Context(), currentUser(r), it)
	}
	for p := it.ParentID; p != nil; {
		parent, err := s.Store.Item(r.Context(), currentUser(r).ID, *p)
		if err != nil {
			break
		}
		v.Parents = append([]store.Item{parent}, v.Parents...)
		p = parent.ParentID
	}
	if err := s.addDetails(r.Context(), &v); err != nil {
		s.serverError(w, err)
		return
	}
	if err := s.addEpisodeOrder(r.Context(), &v); err != nil {
		s.serverError(w, err)
		return
	}
	if err := s.addPodcastDetails(r.Context(), currentUser(r), &v); err != nil {
		s.serverError(w, err)
		return
	}
	if err := s.addVersions(r, &v); err != nil {
		s.serverError(w, err)
		return
	}
	s.addTrackPick(r, &v)
	s.addLoudness(r, &v)
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) itemChildren(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "bad id")
		return
	}
	items, err := s.Store.Children(r.Context(), currentUser(r).ID, id)
	if err != nil {
		s.serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

// itemTracks lists every track of an artist or album, for playing or
// shuffling them all.
func (s *Server) itemTracks(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "bad id")
		return
	}
	items, err := s.Store.Tracks(r.Context(), currentUser(r).ID, id)
	if err != nil {
		s.serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

// itemLevels sends a song's sound levels, moment by moment, for the music
// visualizer (see internal/spectrum). The first time takes a moment, while
// the server listens to the song; after that they're kept.
func (s *Server) itemLevels(w http.ResponseWriter, r *http.Request) {
	it, ok := s.loadItem(w, r)
	if !ok {
		return
	}
	if it.Kind != "track" {
		writeError(w, http.StatusBadRequest, "not a song")
		return
	}
	if s.Levels == nil {
		writeError(w, http.StatusNotFound, "no levels on this server")
		return
	}
	levels, err := s.Levels.Levels(r.Context(), it.Path)
	if err != nil {
		if r.Context().Err() == nil {
			s.Log.Warn("working out a song's levels", "item", it.ID, "err", err)
		}
		writeError(w, http.StatusUnprocessableEntity, "couldn't read the song's sound")
		return
	}
	// The song's file doesn't change without its id's levels changing too, so
	// a day is safe; a new file is a new scan anyway.
	w.Header().Set("Cache-Control", "private, max-age=86400")
	writeLargeJSON(w, r, struct {
		FPS    int    `json:"fps"`
		Bands  int    `json:"bands"`
		Levels []byte `json:"levels"`
	}{spectrum.FPS, spectrum.Bands, levels})
}

func (s *Server) setProgress(w http.ResponseWriter, r *http.Request) {
	it, ok := s.loadItem(w, r)
	if !ok {
		return
	}
	var req struct {
		PositionMs int64 `json:"positionMs"`
		Played     bool  `json:"played"`
	}
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if it.Kind == "book" {
		s.setBookProgress(w, r, it, req.PositionMs, req.Played)
		return
	}
	if it.Kind == "part" {
		s.setPartProgress(w, r, it, req.PositionMs, req.Played)
		return
	}
	if it.Kind == "podcastEpisode" {
		if it.DurationMs != nil && *it.DurationMs > 0 && req.PositionMs >= *it.DurationMs-podcastFinishedMs {
			req.Played = true
		}
		if req.Played {
			req.PositionMs = 0
		}
		if err := s.Store.SetProgress(r.Context(), currentUser(r).ID, it.ID, req.PositionMs, req.Played); err != nil {
			s.serverError(w, err)
			return
		}
		s.Plugins.Played(currentUser(r), it, req.PositionMs, req.Played)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	reported := req.PositionMs
	// Past 92% counts as watched, the way credits usually start.
	// So does reaching the closing credits, when chapters or the credits
	// detector say where they are.
	if it.DurationMs != nil && *it.DurationMs > 0 && req.PositionMs > *it.DurationMs*92/100 {
		req.Played, req.PositionMs = true, 0
	} else if req.PositionMs > 0 {
		mi, _ := s.mediaInfo(r, it)
		if c := s.endCredits(r.Context(), it, mi); c != nil && req.PositionMs >= c.StartMs {
			req.Played, req.PositionMs = true, 0
		}
	}
	if err := s.Store.SetProgress(r.Context(), currentUser(r).ID, it.ID, req.PositionMs, req.Played); err != nil {
		s.serverError(w, err)
		return
	}
	if err := s.watched(r.Context(), currentUser(r).ID, it, req.Played); err != nil {
		s.serverError(w, err)
		return
	}
	s.Plugins.Played(currentUser(r), it, req.PositionMs, req.Played)
	if s.Trakt != nil && (it.Kind == "movie" || it.Kind == "episode") {
		var dur int64
		if it.DurationMs != nil {
			dur = *it.DurationMs
		}
		s.Trakt.Played(currentUser(r).ID, it.ID, reported, dur, req.Played)
	}
	w.WriteHeader(http.StatusNoContent)
}

// hideFromContinueWatching takes an item off the Continue Watching row,
// keeping its place for when it's played again.
func (s *Server) hideFromContinueWatching(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "bad id")
		return
	}
	if err := s.Store.HideFromContinueWatching(r.Context(), currentUser(r).ID, id); err != nil {
		s.serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// itemImage serves a poster or backdrop. Seasons, tracks, book parts and
// podcast episodes without their own poster borrow their show's, album's,
// book's or podcast's.
func (s *Server) itemImage(w http.ResponseWriter, r *http.Request) {
	it, ok := s.loadItem(w, r)
	if !ok {
		return
	}
	kind := r.PathValue("type")
	if kind != "poster" && kind != "backdrop" {
		http.NotFound(w, r)
		return
	}
	for range 3 {
		src := it.Poster
		if kind == "backdrop" {
			src = it.Backdrop
		}
		if src != "" {
			// TVs ask for size=large, falling back to the usual size.
			if r.URL.Query().Get("size") == "large" {
				if large := artwork.Large(src, kind); large != src {
					s.Art.Serve(w, r, large, src)
					return
				}
			}
			s.Art.Serve(w, r, src)
			return
		}
		borrow := kind == "poster" && (it.Kind == "season" || it.Kind == "track" || it.Kind == "part" || it.Kind == "podcastEpisode") ||
			kind == "backdrop" && (it.Kind == "season" || it.Kind == "episode")
		if !borrow || it.ParentID == nil {
			break
		}
		parent, err := s.Store.Item(r.Context(), 0, *it.ParentID)
		if err != nil {
			break
		}
		it = parent
	}
	http.NotFound(w, r)
}

// ---- playback ----

func (s *Server) directFile(w http.ResponseWriter, r *http.Request) {
	it, ok := s.loadItem(w, r)
	if !ok {
		return
	}
	if !it.Playable {
		writeError(w, http.StatusBadRequest, "not a playable item")
		return
	}
	if it.Kind == "station" {
		s.playStation(w, r, it)
		return
	}
	if !filesAnswering(w, it) {
		return
	}
	stream.ServeDirect(w, r, it)
}

// pastCutOff says whether a stream starting at start seconds starts where
// a cut-off copy has nothing left (see probe.MediaInfo.CutOffMs), or within
// a few seconds of it, where a player would stop again at once.
func pastCutOff(cutOffMs int64, start float64) bool {
	return cutOffMs > 0 && start*1000 >= float64(cutOffMs)-5000
}

// clockTime writes ms as h:mm:ss, or m:ss under an hour.
func clockTime(ms int64) string {
	sec := ms / 1000
	if sec >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", sec/3600, sec/60%60, sec%60)
	}
	return fmt.Sprintf("%d:%02d", sec/60, sec%60)
}

// filesAnswering says whether an item's file can be read now, and otherwise
// answers that its network share isn't answering, at once and with a 503,
// so a player says the title can't be read right now rather than waiting
// on the share or saying the server can't be reached.
func filesAnswering(w http.ResponseWriter, it store.Item) bool {
	if it.Path == "" || !filepath.IsAbs(it.Path) {
		return true // played from the internet, not a library folder
	}
	if !slowfs.Answering(it.Path) {
		writeError(w, http.StatusServiceUnavailable, "this title's files can't be read right now: the network share they're on isn't answering")
		return false
	}
	return true
}

func (s *Server) startHLS(w http.ResponseWriter, r *http.Request) {
	it, ok := s.loadItem(w, r)
	if !ok {
		return
	}
	if !it.Playable {
		writeError(w, http.StatusBadRequest, "not a playable item")
		return
	}
	if !filesAnswering(w, it) {
		return
	}
	start, _ := strconv.ParseFloat(r.URL.Query().Get("start"), 64)
	if mi, stale := s.mediaInfo(r, it); mi != nil && !stale && pastCutOff(mi.CutOffMs, start) {
		// A copy whose end was never written: say so rather than start a
		// transcode that has nothing to read (and the player trying again).
		writeErrorWith(w, http.StatusUnprocessableEntity,
			"this copy of the video stops at {{time}}, before its end. Report a problem to get a complete copy",
			map[string]string{"time": clockTime(mi.CutOffMs)})
		return
	}
	burn := -1
	var styled *stream.StyledSub
	burnFile := ""
	if sub := r.URL.Query().Get("subtitle"); sub != "" {
		tracks := s.subtitleTracks(r.Context(), it)
		s.autoSync(r.Context(), currentUser(r).ID, it, tracks, sub)
		t, ok := subtitle.Find(tracks, sub)
		if !ok {
			writeError(w, http.StatusBadRequest, "no such subtitle track")
			return
		}
		// Text subtitles are drawn by the player; only pictures need burning
		// in, and ASS/SSA when the player asks for their styling drawn in
		// (styled=1) because it can't draw it itself.
		switch {
		case t.BurnIn && t.External:
			burnFile = t.Path
		case t.BurnIn:
			burn = t.Stream
		case t.Styled && r.URL.Query().Get("styled") == "1":
			if t.Found {
				if err := s.ensureFoundFile(r.Context(), it, t); err != nil {
					s.serverError(w, err)
					return
				}
			}
			path, n, err := s.Subtitles.StyledSource(it.Path, t)
			if err != nil {
				s.serverError(w, err)
				return
			}
			styled = &stream.StyledSub{Path: path, Stream: n}
		}
	}
	// audio picks one of the file's audio streams (its index among them, as
	// in the item's mediaInfo), for another language or a commentary.
	// Without it, the stream plays the track the item's trackPick names.
	var audio int
	if a := r.URL.Query().Get("audio"); a != "" {
		n, err := strconv.Atoi(a)
		if mi, _ := s.mediaInfo(r, it); err != nil || n < 0 || (mi != nil && n >= len(mi.Audio)) {
			writeError(w, http.StatusBadRequest, "no such audio track")
			return
		}
		audio = n
	} else {
		mi, _ := s.mediaInfo(r, it)
		audio = s.startAudio(r, it, mi)
	}
	// quality is auto (adaptive), original, or one quality step's id.
	steps, quality, err := s.hlsSteps(r, it, r.URL.Query().Get("quality"))
	if errors.Is(err, errBadQuality) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		s.serverError(w, err)
		return
	}
	// video and hdr say what the player decodes and its screen shows, so
	// a picture it can take (HEVC or AV1, 4K, HDR) is repackaged as it is.
	req := stream.Request{BurnSub: burn, BurnFile: burnFile, Styled: styled, Audio: audio, Plays: stream.ParsePlays(r.URL.Query().Get("video"), r.URL.Query().Get("hdr"))}
	// audioDelay moves the sound against the picture, in milliseconds, for lip sync.
	if d := r.URL.Query().Get("audioDelay"); d != "" {
		ms, err := strconv.Atoi(d)
		if err != nil || ms < -stream.MaxAudioDelayMs || ms > stream.MaxAudioDelayMs {
			writeError(w, http.StatusBadRequest, "audioDelay is milliseconds between -2000 and 2000")
			return
		}
		req.AudioDelayMs = ms
	}
	// voice=1 is Clear voice: dialogue brought forward, loud moments evened out.
	req.ClearVoice = r.URL.Query().Get("voice") == "1"
	// boost is Volume boost: off, auto (by how loud the title measured), or
	// dB to add. The sound ends in a limiter, so it never clips.
	if db, ok := s.boostDb(r, it, r.URL.Query().Get("boost")); ok {
		req.BoostDb = db
	} else {
		writeError(w, http.StatusBadRequest, "boost is off, auto, or 1 to 12 dB")
		return
	}
	if mi, _ := s.mediaInfo(r, it); mi != nil && len(mi.Video) > 0 {
		req.Picture = stream.Picture{Known: true, HDR: mi.Video[0].HDR, HDRBase: mi.Video[0].HDRBase, DVProfile: mi.Video[0].DVProfile}
		if req.Picture.HDR != "" {
			if req.ToneMap, err = s.toneMapping(r.Context()); err != nil {
				s.serverError(w, err)
				return
			}
		}
	}
	id, err := s.Transcoder.StartFor(r.Context(), currentUser(r).ID, it, start, req, steps...)
	if errors.Is(err, stream.ErrSuperseded) {
		// The player already asked for a newer position; it ignores this answer.
		writeError(w, http.StatusConflict, "replaced by a newer seek")
		return
	}
	if errors.Is(err, stream.ErrNoSpace) {
		// Said in the player in plain words; admins also get an alert.
		writeError(w, http.StatusInsufficientStorage, "the server is out of room to convert this video")
		return
	}
	if err != nil {
		s.Log.Error("transcode", "item", it.ID, "err", err)
		writeError(w, http.StatusInternalServerError, "couldn't start playback for this file")
		return
	}
	// Which device and app asked, so a stream that stops partway can be
	// traced to the player that was watching it.
	s.Log.Info("stream for player", "session", id, "item", it.ID, "user", currentUser(r).Username,
		"device", currentDevice(r), "userAgent", r.UserAgent())
	// audio says the server chose the track, so apps know it can.
	// quality is what the server made, which a cap or adaptive quality
	// being off can make different from what the player asked for.
	writeJSON(w, http.StatusOK, map[string]any{"url": "/api/v1/hls/" + id + "/" + stream.Playlist(steps), "startSec": start, "audio": audio, "quality": quality})
}

// subtitleTracks lists a video's subtitle tracks. Files scanned before
// Matinee looked for embedded subtitles are probed now, once.
func (s *Server) subtitleTracks(ctx context.Context, it store.Item) []subtitle.Track {
	var embedded []probe.Subtitle
	raw, ok, err := s.Store.SubtitleStreams(ctx, it.ID)
	if err != nil {
		s.Log.Warn("subtitle streams", "item", it.ID, "err", err)
	} else if ok {
		json.Unmarshal([]byte(raw), &embedded)
	} else if pr, err := slowfs.DoWithin(it.Path, 15*time.Second, func() (probe.Result, error) { return s.Scanner.Prober.Probe(ctx, it.Path) }); err == nil {
		embedded = pr.Subtitles
		b, _ := json.Marshal(pr.SubtitleList())
		if err := s.Store.SetSubtitleStreams(ctx, it.ID, string(b)); err != nil {
			s.Log.Warn("save subtitle streams", "item", it.ID, "err", err)
		}
	}
	tracks := subtitle.Embedded(embedded)
	// The subtitle files beside the video are left out while its network
	// share isn't answering, rather than holding up the title's page.
	if side, err := slowfs.Do(it.Path, func() ([]subtitle.Track, error) { return subtitle.Sidecars(it.Path), nil }); err == nil {
		tracks = append(tracks, side...)
	}
	u, _ := auth.UserFrom(ctx)
	tracks = append(tracks, s.foundTracks(ctx, u, it)...)
	s.applySyncs(ctx, it, tracks)
	return tracks
}

func (s *Server) subtitleFile(w http.ResponseWriter, r *http.Request) {
	it, ok := s.loadItem(w, r)
	if !ok {
		return
	}
	if !it.Playable || it.VideoCodec == "" {
		writeError(w, http.StatusBadRequest, "not a video")
		return
	}
	tracks := s.subtitleTracks(r.Context(), it)
	id, styled := strings.CutSuffix(r.PathValue("track"), ".ass")
	t, ok := subtitle.Find(tracks, strings.TrimSuffix(id, ".vtt"))
	if !ok {
		writeError(w, http.StatusNotFound, "no such subtitle track")
		return
	}
	if t.Found {
		if err := s.ensureFoundFile(r.Context(), it, t); err != nil {
			s.serverError(w, err)
			return
		}
	}
	// Someone is watching with these subtitles: line them up for next time
	// (the player picks up the new times once they're in).
	s.autoSync(r.Context(), currentUser(r).ID, it, tracks, t.ID)
	if styled {
		// The original ASS/SSA, for players that draw its styling themselves.
		s.Subtitles.ServeASS(w, r, it.Path, t)
		return
	}
	s.Subtitles.Serve(w, r, it.Path, t, tracks)
}

// itemFonts lists the fonts attached to a video, which its ASS subtitles use.
func (s *Server) itemFonts(w http.ResponseWriter, r *http.Request) {
	it, ok := s.loadItem(w, r)
	if !ok {
		return
	}
	if !it.Playable || it.VideoCodec == "" {
		writeError(w, http.StatusBadRequest, "not a video")
		return
	}
	fonts, err := s.Subtitles.Fonts(r.Context(), it.Path)
	if err != nil {
		s.Log.Warn("list fonts", "item", it.ID, "err", err)
		fonts = []subtitle.Font{}
	}
	writeJSON(w, http.StatusOK, fonts)
}

func (s *Server) itemFont(w http.ResponseWriter, r *http.Request) {
	it, ok := s.loadItem(w, r)
	if !ok {
		return
	}
	n, err := strconv.Atoi(r.PathValue("font"))
	if !it.Playable || it.VideoCodec == "" || err != nil {
		writeError(w, http.StatusNotFound, "no such font")
		return
	}
	fonts, err := s.Subtitles.Fonts(r.Context(), it.Path)
	if err != nil || n < 0 || n >= len(fonts) {
		writeError(w, http.StatusNotFound, "no such font")
		return
	}
	s.Subtitles.ServeFont(w, r, it.Path, fonts[n])
}

func (s *Server) hlsFile(w http.ResponseWriter, r *http.Request) {
	s.Transcoder.ServeFile(w, r, currentUser(r).ID, r.PathValue("session"), r.PathValue("file"))
}

// ---- web player ----

func (s *Server) webHandler() http.Handler {
	if s.Web == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write([]byte("<!doctype html><title>Matinee</title><p>The web player isn't built. Run <code>make web</code>, then rebuild the server.</p>"))
		})
	}
	files := http.FileServerFS(s.Web)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/")
		if p != "" {
			if f, err := s.Web.Open(p); err == nil {
				f.Close()
				if strings.HasPrefix(p, "assets/") {
					// Vite fingerprints asset names, so they never change.
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				files.ServeHTTP(w, r)
				return
			}
		}
		// Client-side routes all load the app shell.
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFileFS(w, r, s.Web, "index.html")
	})
}
