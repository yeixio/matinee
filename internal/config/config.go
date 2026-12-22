// Package config loads server settings from flags and environment variables.
package config

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/yeixio/matinee/internal/connect"
)

// DefaultTMDBKey is the project's own TMDB key, linked into official builds with
// -ldflags "-X github.com/yeixio/matinee/internal/config.DefaultTMDBKey=...", so
// posters work without users registering a key. MATINEE_TMDB_KEY overrides it.
var DefaultTMDBKey = ""

type Config struct {
	Addr          string        // HTTP listen address
	DataDir       string        // SQLite database (when used), image cache and transcode scratch space
	FFmpegPath    string        // ffmpeg binary
	FFprobePath   string        // ffprobe binary
	ScanInterval  time.Duration // periodic library rescan; 0 disables it
	WatchPoll     time.Duration // how often folders on network shares are checked for new files, until an admin picks
	TMDBKey       string        // themoviedb.org API key or read token; empty disables online metadata
	OMDbKey       string        // omdbapi.com API key for IMDb, Rotten Tomatoes and Metacritic scores; a key saved in Settings wins
	RatingCountry string        // whose age ratings to use, such as US or GB
	DatabaseURL   string        // postgres:// URL; empty uses SQLite in DataDir
	MediaRoot     string        // where the folder picker starts when adding a library
	MusicBrainz   bool          // look up artists and albums on MusicBrainz (no key needed)
	OpenLibrary   bool          // look up audiobook covers and author photos on Open Library (no key needed)
	Wikidata      bool          // look up movies' and shows' awards on Wikidata (no key needed)
	Wikipedia     bool          // look up games' summaries on Wikipedia and genres on Wikidata (no key needed)
	Discovery     bool          // announce the server on the local network so the apps find it
	ServerName    string        // the name the apps show for this server
	PublicURL     string        // the address the apps should connect to; empty uses this host's IP and port
	HomeAddr      string        // a second listen address only for the home network; empty means Addr serves both
	RemoteAddr    string        // HTTPS listen address for remote access (internal/remote); empty means the server doesn't offer it
	ConnectURL    string        // the service the apps find this server through when its address changes (internal/connect); empty for none
	BillingURL    string        // where that service's subscription is bought; empty for a service that needs none
	Plugins       bool          // run plugins (internal/plugin)
	// TraktClientID and TraktClientSecret are the Trakt app people connect
	// their Trakt accounts through; an app saved in Settings wins.
	TraktClientID, TraktClientSecret string
	// PodcastsHomeNetwork lets podcast feeds and episodes come from the home
	// network too, not only the internet.
	PodcastsHomeNetwork bool
	PluginCatalog       string // where the list of official plugins is; empty for none
	// On SIGTERM the server first tells players it's restarting and waits
	// DrainDelay (so a load balancer stops sending it requests), then gives
	// requests in flight up to ShutdownTimeout to finish.
	DrainDelay      time.Duration
	ShutdownTimeout time.Duration
	// CacheLimit is how much the volume the data folder is on may hold, when
	// that's less than its disk (a Kubernetes emptyDir's sizeLimit); 0 for
	// none. Transcodes keep within it (see stream.SpaceLimit).
	CacheLimit int64
	// GamesDir has matinee-game-runner and its emulators (cores/); "" for
	// a server that doesn't play games. GamesPort is the UDP port games
	// stream through, 0 for any; GamesPublicIPs the addresses players
	// reach it at, when the server can't see its own.
	GamesDir       string
	GamesPort      int
	GamesPublicIPs []string
	// GameHost is a game host's address (cmd/matinee-gamehost), where PC
	// games are played, and GameHostToken what it asks for.
	GameHost, GameHostToken string
	// PSRemote is matinee-psremote (games/psremote), which plays a
	// PlayStation on the home network; "" when this install hasn't it.
	PSRemote string
	// PCRemote is matinee-pcremote (games/pcremote), which plays a gaming
	// PC running Sunshine on the home network; "" when this install
	// hasn't it.
	PCRemote string
}

// GameSaveDir has games' saves, a folder per person.
func (c Config) GameSaveDir() string { return filepath.Join(c.DataDir, "games", "saves") }

// GameSystemDir has BIOS files the emulators that need one look for.
func (c Config) GameSystemDir() string { return filepath.Join(c.DataDir, "games", "system") }

// GameCoreDir has the emulators an admin added themselves.
func (c Config) GameCoreDir() string { return filepath.Join(c.DataDir, "games", "cores") }

// GameWorkDir has games unpacked from zips while they're played.
func (c Config) GameWorkDir() string { return filepath.Join(c.DataDir, "games", "playing") }

// Database is what store.Open takes: the PostgreSQL URL, or the SQLite file.
func (c Config) Database() string {
	if c.DatabaseURL != "" {
		return c.DatabaseURL
	}
	return filepath.Join(c.DataDir, "matinee.db")
}

func (c Config) TranscodeDir() string { return filepath.Join(c.DataDir, "transcode") }
func (c Config) ImageDir() string     { return filepath.Join(c.DataDir, "images") }
func (c Config) SubtitleDir() string  { return filepath.Join(c.DataDir, "subtitles") }
func (c Config) LevelsDir() string    { return filepath.Join(c.DataDir, "levels") }

// LogDir keeps each run's log (internal/health), so the log from before a
// crash or a restart can still be read.
func (c Config) LogDir() string { return filepath.Join(c.DataDir, "logs") }

// BackupDir holds copies of a SQLite database (internal/backup).
func (c Config) BackupDir() string { return filepath.Join(c.DataDir, "backups") }

// LyricsDir keeps what LRCLIB said about songs (internal/lyrics).
func (c Config) LyricsDir() string   { return filepath.Join(c.DataDir, "lyrics") }
func (c Config) DownloadDir() string { return filepath.Join(c.DataDir, "downloads") }

// ThumbnailDir holds the seek bar's pictures of each video (internal/thumbs).
func (c Config) ThumbnailDir() string { return filepath.Join(c.DataDir, "thumbnails") }
func (c Config) RemoteDir() string    { return filepath.Join(c.DataDir, "remote") }

// PluginDir holds installed plugins and what they keep (internal/plugin).
func (c Config) PluginDir() string { return filepath.Join(c.DataDir, "plugins") }

// ThemeDir holds an admin's own theme files (docs/themes.md).
func (c Config) ThemeDir() string { return filepath.Join(c.DataDir, "themes") }

// Load reads flags, falling back to MATINEE_* environment variables, then defaults.
func Load(args []string) (Config, error) {
	fs := flag.NewFlagSet("matinee", flag.ContinueOnError)
	c := Config{}
	fs.StringVar(&c.Addr, "addr", env("MATINEE_ADDR", ":7171"), "HTTP listen address")
	fs.StringVar(&c.DataDir, "data", env("MATINEE_DATA_DIR", "./data"), "data directory")
	fs.StringVar(&c.FFmpegPath, "ffmpeg", env("MATINEE_FFMPEG", "ffmpeg"), "path to ffmpeg")
	fs.StringVar(&c.FFprobePath, "ffprobe", env("MATINEE_FFPROBE", "ffprobe"), "path to ffprobe")
	fs.StringVar(&c.DatabaseURL, "database-url", env("MATINEE_DATABASE_URL", ""), "PostgreSQL URL (postgres://...); default is SQLite in the data directory")
	fs.StringVar(&c.TMDBKey, "tmdb-key", env("MATINEE_TMDB_KEY", DefaultTMDBKey), "themoviedb.org API key for posters and descriptions")
	fs.StringVar(&c.OMDbKey, "omdb-key", env("MATINEE_OMDB_KEY", ""), "omdbapi.com API key for IMDb, Rotten Tomatoes and Metacritic scores")
	fs.StringVar(&c.TraktClientID, "trakt-client-id", env("MATINEE_TRAKT_CLIENT_ID", ""), "client ID of the Trakt app people connect their Trakt accounts through")
	fs.StringVar(&c.TraktClientSecret, "trakt-client-secret", env("MATINEE_TRAKT_CLIENT_SECRET", ""), "client secret of that Trakt app")
	fs.StringVar(&c.RatingCountry, "rating-country", env("MATINEE_RATING_COUNTRY", "US"), "country whose age ratings kids profiles go by, such as US, GB or DE")
	fs.StringVar(&c.MediaRoot, "media-root", env("MATINEE_MEDIA_ROOT", "/"), "folder the library picker starts in")
	fs.BoolVar(&c.Wikidata, "wikidata", env("MATINEE_WIKIDATA", "true") != "false", "look up awards on wikidata.org")
	fs.BoolVar(&c.Wikipedia, "wikipedia", env("MATINEE_WIKIPEDIA", "true") != "false", "look up games' summaries on wikipedia.org and genres on wikidata.org")
	fs.BoolVar(&c.MusicBrainz, "musicbrainz", env("MATINEE_MUSICBRAINZ", "true") != "false", "look up artists and albums on musicbrainz.org")
	fs.BoolVar(&c.OpenLibrary, "openlibrary", env("MATINEE_OPENLIBRARY", "true") != "false", "look up audiobook covers and author photos on openlibrary.org")
	fs.BoolVar(&c.Discovery, "discovery", env("MATINEE_DISCOVERY", "true") != "false", "announce this server on the local network so the apps find it")
	fs.StringVar(&c.ServerName, "server-name", env("MATINEE_SERVER_NAME", "Matinee"), "the name the apps show for this server")
	fs.StringVar(&c.PublicURL, "public-url", env("MATINEE_PUBLIC_URL", ""), "the address the apps should connect to, such as https://matinee.example.com")
	fs.StringVar(&c.HomeAddr, "home-addr", env("MATINEE_HOME_ADDR", ""), "listen address for the home network alone, when the main one sits behind a proxy (see the README)")
	fs.StringVar(&c.RemoteAddr, "remote-addr", env("MATINEE_REMOTE_ADDR", ":7443"), "HTTPS listen address for remote access, which an admin turns on in Settings; off to not offer it")
	fs.StringVar(&c.ConnectURL, "connect-url", env("MATINEE_CONNECT_URL", connect.DefaultURL), "service that tells the apps this server's current address while remote access is on (it never carries media); off for none")
	fs.StringVar(&c.BillingURL, "billing-url", env("MATINEE_BILLING_URL", ""), "where the connect service's subscription is bought; defaults to yeix.io for the Matinee project's service, off for none")
	fs.BoolVar(&c.Plugins, "plugins", env("MATINEE_PLUGINS", "true") != "false", "let admins install plugins in Settings")
	fs.BoolVar(&c.PodcastsHomeNetwork, "podcasts-home-network", env("MATINEE_PODCASTS_HOME_NETWORK", "false") == "true", "let podcast feeds and radio stations come from addresses on the home network too (off: only from the internet)")
	fs.StringVar(&c.PluginCatalog, "plugin-catalog", env("MATINEE_PLUGIN_CATALOG", "https://matinee.yeix.io/plugins.json"), "list of official plugins Settings offers; off for none")
	fs.StringVar(&c.GamesDir, "games-dir", env("MATINEE_GAMES_DIR", defaultGamesDir()), "folder with matinee-game-runner and its emulators; off to not play games")
	fs.IntVar(&c.GamesPort, "games-port", envInt("MATINEE_GAMES_PORT", 7173), "UDP port games stream to players through; 0 for any")
	gamesIPs := fs.String("games-public-ip", env("MATINEE_GAMES_PUBLIC_IP", ""), "addresses players reach the games port at, comma separated, when the server can't see its own (behind NAT)")
	fs.StringVar(&c.GameHost, "game-host", env("MATINEE_GAME_HOST", ""), "address of a game host that plays PC games, such as http://steam:7174 (preview)")
	fs.StringVar(&c.GameHostToken, "game-host-token", env("MATINEE_GAME_HOST_TOKEN", ""), "the game host's token")
	fs.StringVar(&c.PCRemote, "pcremote", env("MATINEE_PCREMOTE", defaultBridge("pcremote")), "path of matinee-pcremote, which plays Steam on a gaming PC running Sunshine; off to not offer it")
	fs.StringVar(&c.PSRemote, "psremote", env("MATINEE_PSREMOTE", defaultPSRemote()), "path of matinee-psremote, which plays a PlayStation on the home network; off to not offer it")
	interval := fs.String("scan-interval", env("MATINEE_SCAN_INTERVAL", "6h"), "how often every library is rescanned in full until an admin picks in Settings, 0 to disable")
	drainDelay := fs.String("drain-delay", env("MATINEE_DRAIN_DELAY", "0s"), "on shutdown, how long to keep serving after telling players the server is restarting (the Helm chart uses 5s)")
	shutdownTimeout := fs.String("shutdown-timeout", env("MATINEE_SHUTDOWN_TIMEOUT", "10s"), "on shutdown, how long requests in flight get to finish")
	cacheLimit := fs.String("cache-limit", env("MATINEE_CACHE_LIMIT", ""), "how much the data folder's volume may hold when less than its disk, such as 50Gi (the Helm chart sets its cache.sizeLimit); transcodes keep within it")
	watchPoll := fs.String("watch-poll-interval", env("MATINEE_WATCH_POLL_INTERVAL", "2m"), "how often folders on network shares are checked for new files until an admin picks in Settings")
	if err := fs.Parse(args); err != nil {
		return c, err
	}
	d, err := time.ParseDuration(*interval)
	if err != nil {
		return c, fmt.Errorf("scan-interval: %w", err)
	}
	c.ScanInterval = d
	if c.RemoteAddr == "off" {
		c.RemoteAddr = ""
	}
	if c.GamesDir == "off" {
		c.GamesDir = ""
	}
	for _, ip := range strings.Split(*gamesIPs, ",") {
		if ip = strings.TrimSpace(ip); ip != "" {
			c.GamesPublicIPs = append(c.GamesPublicIPs, ip)
		}
	}
	if c.PluginCatalog == "off" {
		c.PluginCatalog = ""
	}
	if c.ConnectURL == "off" {
		c.ConnectURL = ""
	}
	switch {
	case c.BillingURL == "off" || c.ConnectURL == "":
		c.BillingURL = ""
	case c.BillingURL == "" && c.ConnectURL == connect.DefaultURL:
		c.BillingURL = connect.DefaultBillingURL
	}
	if c.WatchPoll, err = time.ParseDuration(*watchPoll); err != nil || c.WatchPoll < time.Second {
		return c, fmt.Errorf("watch-poll-interval: want a duration of at least 1s, like 30s")
	}
	if c.DrainDelay, err = time.ParseDuration(*drainDelay); err != nil || c.DrainDelay < 0 {
		return c, fmt.Errorf("drain-delay: want a duration, like 5s")
	}
	if c.ShutdownTimeout, err = time.ParseDuration(*shutdownTimeout); err != nil || c.ShutdownTimeout < 0 {
		return c, fmt.Errorf("shutdown-timeout: want a duration, like 10s")
	}
	if c.CacheLimit, err = ParseSize(*cacheLimit); err != nil {
		return c, fmt.Errorf("cache-limit: %w", err)
	}
	if err := os.MkdirAll(c.TranscodeDir(), 0o755); err != nil {
		return c, fmt.Errorf("create data dir: %w", err)
	}
	return c, nil
}

func envInt(key string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(key)); err == nil {
		return v
	}
	return def
}

// defaultGamesDir is where the image and the packages put the game runner:
// /usr/lib/matinee/games, games next to the matinee binary, or the Mac
// app's Contents/Resources/games.
func defaultGamesDir() string {
	for _, d := range []string{"/usr/lib/matinee/games", exeDir("games"), exeDir(filepath.Join("..", "Resources", "games"))} {
		if d == "" {
			continue
		}
		if _, err := os.Stat(GameRunner(d)); err == nil {
			return d
		}
	}
	return ""
}

// defaultPSRemote is where the image puts matinee-psremote.
func defaultPSRemote() string { return defaultBridge("psremote") }

// defaultBridge is where the image puts matinee-<name>, or beside the
// server.
func defaultBridge(name string) string {
	for _, p := range []string{"/usr/lib/matinee/" + name + "/matinee-" + name, exeDir("matinee-" + name)} {
		if p == "" {
			continue
		}
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}

// GameRunner is the path of matinee-game-runner in a games folder
// (matinee-game-runner.exe on Windows).
func GameRunner(gamesDir string) string {
	name := "matinee-game-runner"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(gamesDir, name)
}

func exeDir(name string) string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Join(filepath.Dir(exe), name)
}

func env(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

// ParseSize reads a size such as 50Gi, 45G, 500Mi or 1073741824 (bytes),
// as Kubernetes writes them; "" is 0.
func ParseSize(s string) (int64, error) {
	if s == "" {
		return 0, nil
	}
	units := []struct {
		suffix string
		mult   float64
	}{{"Ki", 1 << 10}, {"Mi", 1 << 20}, {"Gi", 1 << 30}, {"Ti", 1 << 40}, {"k", 1e3}, {"K", 1e3}, {"M", 1e6}, {"G", 1e9}, {"T", 1e12}}
	mult, num := 1.0, s
	for _, u := range units {
		if len(s) > len(u.suffix) && s[len(s)-len(u.suffix):] == u.suffix {
			mult, num = u.mult, s[:len(s)-len(u.suffix)]
			break
		}
	}
	v, err := strconv.ParseFloat(num, 64)
	if err != nil || v < 0 {
		return 0, fmt.Errorf("want a size such as 50Gi or 45G, not %q", s)
	}
	return int64(v * mult), nil
}
