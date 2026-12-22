// Package store keeps all server state in a single SQLite database.
package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib"
	_ "modernc.org/sqlite"
)

//go:embed schema_sqlite.sql
var schemaSQLite string

//go:embed schema_postgres.sql
var schemaPostgres string

var ErrNotFound = errors.New("not found")

type Store struct {
	db        *db
	metaKinds atomic.Pointer[map[string]bool]
}

// Open connects to the database. A postgres:// URL uses PostgreSQL, which
// suits Kubernetes and network storage; anything else is a SQLite file path
// (":memory:" in tests).
func Open(dsn string) (*Store, error) { return OpenWith(dsn, Options{}) }

// OpenWith is Open with options.
func OpenWith(dsn string, o Options) (*Store, error) {
	var d *db
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		conn, err := sql.Open("pgx", withoutJIT(dsn))
		if err != nil {
			return nil, err
		}
		conn.SetMaxOpenConns(20)
		if err := waitUntilReady(context.Background(), conn, o.Wait, o.Waiting); err != nil {
			conn.Close()
			return nil, err
		}
		d = &db{DB: conn, dialect: postgres}
	} else {
		conn, err := sql.Open("sqlite", "file:"+dsn+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)")
		if err != nil {
			return nil, err
		}
		if dsn == ":memory:" {
			// Each connection to :memory: is its own database, so keep exactly one.
			conn.SetMaxOpenConns(1)
		}
		d = &db{DB: conn, dialect: sqlite}
	}
	s := &Store{db: d}
	if o.BeforeMigrate != nil {
		if from := s.schemaVersion(context.Background()); from >= 1 && from < SchemaTarget() {
			if err := o.BeforeMigrate(s, from, SchemaTarget()); err != nil {
				d.Close()
				return nil, fmt.Errorf("before migrating: %w", err)
			}
		}
	}
	if err := s.migrate(); err != nil {
		d.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	if err := s.backfillFilters(context.Background()); err != nil {
		d.Close()
		return nil, fmt.Errorf("backfill filters: %w", err)
	}
	if err := s.repairNames(context.Background()); err != nil {
		d.Close()
		return nil, fmt.Errorf("repair names: %w", err)
	}
	if err := s.groupNotifications(context.Background()); err != nil {
		d.Close()
		return nil, fmt.Errorf("group notifications: %w", err)
	}
	if err := s.AddStarterCollections(context.Background()); err != nil {
		d.Close()
		return nil, fmt.Errorf("starter collections: %w", err)
	}
	return s, nil
}

// waitUntilReady pings conn until it answers or wait has passed, waiting a
// little longer after each failure (1s, 2s, 4s, up to 10s, or 30s when it
// waits forever). A PostgreSQL server that restarts with Matinee, such as
// both pods being replaced at once on Kubernetes, takes a few seconds to take
// connections, and giving up at once made the server exit and crash-loop.
// A negative wait keeps trying until the database answers, except for an
// answer no retry changes, such as a wrong password (see permanent).
func waitUntilReady(ctx context.Context, conn *sql.DB, wait time.Duration, waiting func(error, time.Duration)) error {
	forever := wait < 0
	deadline := time.Now().Add(wait)
	longest := 10 * time.Second
	if forever {
		longest = 30 * time.Second
	}
	delay := time.Second
	for {
		pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		err := conn.PingContext(pingCtx)
		cancel()
		if err == nil {
			return nil
		}
		if permanent(err) {
			return err
		}
		left := time.Until(deadline)
		if !forever {
			if left <= 0 {
				if wait > 0 {
					return fmt.Errorf("the database didn't answer for %s: %w", wait.Round(time.Second), err)
				}
				return err
			}
			delay = min(delay, left)
		}
		if waiting != nil {
			waiting(err, delay)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
		delay = min(delay*2, longest)
	}
}

// permanent says whether PostgreSQL answered in a way that trying again won't
// change: the password or user is wrong, or the database doesn't exist. A
// server that's down, starting or unreachable isn't permanent.
func permanent(err error) bool {
	var pg *pgconn.PgError
	if !errors.As(err, &pg) {
		return false
	}
	switch pg.Code {
	case "28P01", // invalid_password
		"28000", // invalid_authorization_specification
		"3D000": // invalid_catalog_name (no such database)
		return true
	}
	return false
}

// withoutJIT turns off PostgreSQL's JIT compiler for Matinee's connections,
// unless the URL says otherwise. Library filters are quick queries the
// planner thinks are costly, and compiling them took far longer than
// running them.
func withoutJIT(dsn string) string {
	u, err := url.Parse(dsn)
	if err != nil {
		return dsn
	}
	q := u.Query()
	if q.Has("jit") {
		return dsn
	}
	q.Set("jit", "off")
	u.RawQuery = q.Encode()
	return u.String()
}

func (s *Store) Close() error { return s.db.Close() }

// Ping checks the database is reachable, for readiness probes.
func (s *Store) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }

func (s *Store) migrate() error {
	ctx := context.Background()
	t, err := s.db.BeginTx(ctx)
	if err != nil {
		return err
	}
	defer t.Rollback()
	if err := migrateIn(ctx, t, s.db.dialect); err != nil {
		return err
	}
	return t.Commit()
}

// migrateIn makes Matinee's tables, or brings them up to date, in t (which
// the caller commits).
func migrateIn(ctx context.Context, t *tx, d dialect) error {
	schema := schemaSQLite
	if d == postgres {
		schema = schemaPostgres
		// Several pods may start at once; only one migrates.
		if _, err := t.ExecContext(ctx, "SELECT pg_advisory_xact_lock(7171)"); err != nil {
			return err
		}
	}
	if _, err := t.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS schema_version (version INTEGER NOT NULL)"); err != nil {
		return err
	}
	var version int
	if err := t.QueryRowContext(ctx, "SELECT COALESCE(MAX(version), 0) FROM schema_version").Scan(&version); err != nil {
		return err
	}
	if version < 1 {
		if _, err := t.ExecContext(ctx, schema); err != nil {
			return err
		}
		version = 1
	}
	if version > len(migrations) {
		return nil // up to date, or made by a newer Matinee
	}
	// Later changes, in order. Each runs once on databases made before it.
	for _, m := range migrations[version-1:] {
		if _, err := t.ExecContext(ctx, m); err != nil {
			return err
		}
		version++
	}
	if _, err := t.ExecContext(ctx, "DELETE FROM schema_version"); err != nil {
		return err
	}
	_, err := t.ExecContext(ctx, "INSERT INTO schema_version (version) VALUES (?)", version)
	return err
}

// migrations take the schema from version 1 (the schema files) upward. They
// must work on both SQLite and PostgreSQL.
var migrations = []string{
	// 2: embedded subtitle streams as JSON; NULL until the file is probed for them.
	"ALTER TABLE items ADD COLUMN subtitle_streams TEXT",
	// 3: scans now leave out files with nothing to play. Files listed before
	// that ffprobe couldn't read get probed again on the next scan.
	`UPDATE items SET mtime = 0 WHERE path IS NOT NULL AND (
		(kind = 'track' AND COALESCE(audio_codec, '') = '') OR
		(kind IN ('movie', 'episode') AND COALESCE(video_codec, '') = ''))`,
	// 4: MusicBrainz ids for artists and albums.
	"ALTER TABLE items ADD COLUMN mbid TEXT",
	// 5–8: sessions say which device they belong to, so people can see and sign out their devices.
	"ALTER TABLE sessions ADD COLUMN device_name TEXT NOT NULL DEFAULT ''",
	"ALTER TABLE sessions ADD COLUMN platform TEXT NOT NULL DEFAULT ''",
	"ALTER TABLE sessions ADD COLUMN created_at BIGINT NOT NULL DEFAULT 0",
	"ALTER TABLE sessions ADD COLUMN last_seen_at BIGINT NOT NULL DEFAULT 0",
	// 9: pending sign-ins from devices that show a code (see devices.go).
	`CREATE TABLE device_codes (
		device_code TEXT PRIMARY KEY,
		user_code   TEXT NOT NULL UNIQUE,
		device_name TEXT NOT NULL,
		platform    TEXT NOT NULL,
		user_id     BIGINT REFERENCES users(id) ON DELETE CASCADE,
		denied      INTEGER NOT NULL DEFAULT 0,
		expires_at  BIGINT NOT NULL
	)`,
	// 10–11: downloads for offline playback (see downloads.go).
	`CREATE TABLE downloads (
		id           TEXT PRIMARY KEY,
		user_id      BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		device_id    TEXT NOT NULL,
		item_id      BIGINT NOT NULL REFERENCES items(id) ON DELETE CASCADE,
		quality      TEXT NOT NULL,
		subtitle     TEXT NOT NULL DEFAULT '',
		state        TEXT NOT NULL,
		progress     INTEGER NOT NULL DEFAULT 0,
		error        TEXT NOT NULL DEFAULT '',
		attempts     INTEGER NOT NULL DEFAULT 0,
		not_before   BIGINT NOT NULL DEFAULT 0,
		file         TEXT NOT NULL,
		source_size  BIGINT NOT NULL DEFAULT 0,
		source_mtime BIGINT NOT NULL DEFAULT 0,
		size         BIGINT NOT NULL DEFAULT 0,
		sha256       TEXT NOT NULL DEFAULT '',
		md5          TEXT NOT NULL DEFAULT '',
		mime_type    TEXT NOT NULL DEFAULT '',
		created_at   BIGINT NOT NULL,
		updated_at   BIGINT NOT NULL,
		finished_at  BIGINT NOT NULL DEFAULT 0,
		UNIQUE (device_id, item_id)
	)`,
	"CREATE INDEX downloads_file ON downloads(file)",
	// 12: server-wide settings an admin changes in the app (see settings.go).
	"CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL)",
	// 13: the shared account that devices on the home network use without
	// signing in. It has no password and isn't listed with the others.
	"ALTER TABLE users ADD COLUMN guest INTEGER NOT NULL DEFAULT 0",
	// 14: each person's watch list (see watchlist.go).
	`CREATE TABLE watchlist (
		user_id  BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		item_id  BIGINT NOT NULL REFERENCES items(id) ON DELETE CASCADE,
		added_at BIGINT NOT NULL, -- milliseconds
		PRIMARY KEY (user_id, item_id)
	)`,
	// 15: items someone took out of Continue Watching, until they play them again.
	"ALTER TABLE progress ADD COLUMN hidden INTEGER NOT NULL DEFAULT 0",
	// 16–19: titles people ask for, and problems they report (see requests.go).
	`CREATE TABLE requests (
		id                 TEXT PRIMARY KEY,
		user_id            BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		kind               TEXT NOT NULL,
		tmdb_id            BIGINT NOT NULL DEFAULT 0,
		tvdb_id            BIGINT NOT NULL DEFAULT 0,
		title              TEXT NOT NULL,
		year               INTEGER NOT NULL DEFAULT 0,
		poster             TEXT NOT NULL DEFAULT '',
		quality_profile_id INTEGER NOT NULL DEFAULT 0,
		state              TEXT NOT NULL,
		error              TEXT NOT NULL DEFAULT '',
		created_at         BIGINT NOT NULL,
		updated_at         BIGINT NOT NULL
	)`,
	`CREATE TABLE issues (
		id          TEXT PRIMARY KEY,
		user_id     BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		item_id     BIGINT NOT NULL REFERENCES items(id) ON DELETE CASCADE,
		kind        TEXT NOT NULL,
		note        TEXT NOT NULL DEFAULT '',
		resolved    INTEGER NOT NULL DEFAULT 0,
		resolution  TEXT NOT NULL DEFAULT '',
		created_at  BIGINT NOT NULL,
		resolved_at BIGINT NOT NULL DEFAULT 0
	)`,
	"CREATE INDEX issues_item ON issues(item_id)",
	// Requests are matched to the libraries by TMDB id.
	"CREATE INDEX items_tmdb ON items(kind, tmdb_id)",
	// 21–23: what the background analysis found in each file (see mediainfo.go).
	"ALTER TABLE items ADD COLUMN media_info TEXT",
	"ALTER TABLE items ADD COLUMN media_tags TEXT",
	"ALTER TABLE items ADD COLUMN media_key TEXT",
	// 24: genres of movies and shows, for the home screen's genre rows (see genres.go).
	"ALTER TABLE items ADD COLUMN genres TEXT",
	// 25–31: cast, crew and the longer details of movies and shows, and what
	// titles have in common for finding related ones (see details.go).
	"ALTER TABLE items ADD COLUMN details TEXT",
	"ALTER TABLE items ADD COLUMN details_at BIGINT",
	`CREATE TABLE people (
		id         BIGINT PRIMARY KEY, -- TMDB person id
		name       TEXT NOT NULL,
		photo      TEXT,
		bio        TEXT,
		birthday   TEXT,
		deathday   TEXT,
		birthplace TEXT,
		known_for  TEXT,
		info_at    BIGINT
	)`,
	`CREATE TABLE credits (
		item_id    BIGINT NOT NULL REFERENCES items(id) ON DELETE CASCADE,
		person_id  BIGINT NOT NULL REFERENCES people(id),
		kind       TEXT NOT NULL, -- cast, guest or crew
		role       TEXT NOT NULL, -- character or job
		department TEXT NOT NULL DEFAULT '',
		episodes   INTEGER NOT NULL DEFAULT 0,
		ord        INTEGER NOT NULL,
		PRIMARY KEY (item_id, ord)
	)`,
	"CREATE INDEX credits_person ON credits(person_id)",
	`CREATE TABLE item_terms (
		item_id BIGINT NOT NULL REFERENCES items(id) ON DELETE CASCADE,
		kind    TEXT NOT NULL, -- genre, keyword, collection or rec
		term    TEXT NOT NULL,
		PRIMARY KEY (item_id, kind, term)
	)`,
	"CREATE INDEX item_terms_term ON item_terms(kind, term)",
	// 32: release date (first air date for shows, air date for episodes),
	// for filtering and sorting by it (see filter.go).
	"ALTER TABLE items ADD COLUMN released TEXT",
	// 33–37: profiles, which are users without a password that belong to an
	// account, and kids mode (see profiles.go).
	"ALTER TABLE users ADD COLUMN parent_id BIGINT REFERENCES users(id) ON DELETE CASCADE",
	"ALTER TABLE users ADD COLUMN display_name TEXT NOT NULL DEFAULT ''",
	"ALTER TABLE users ADD COLUMN pin_hash TEXT NOT NULL DEFAULT ''",
	"ALTER TABLE users ADD COLUMN kids_level INTEGER NOT NULL DEFAULT 0",
	"ALTER TABLE users ADD COLUMN avatar TEXT NOT NULL DEFAULT ''",
	// 38–39: which profile a device is watching as. Home sessions belong to
	// the home network's guest account and stop working away from home.
	"ALTER TABLE sessions ADD COLUMN profile_id BIGINT REFERENCES users(id) ON DELETE SET NULL",
	"ALTER TABLE sessions ADD COLUMN home_only INTEGER NOT NULL DEFAULT 0",
	// 40: the age rating's level (see the rating package); NULL when unknown.
	// Seasons and episodes go by their show's.
	"ALTER TABLE items ADD COLUMN rating_level INTEGER",
	// 41: the libraries a kids profile can see: everything in them ('all') or
	// only titles rated for it ('rated').
	`CREATE TABLE profile_libraries (
		user_id    BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		library_id BIGINT NOT NULL REFERENCES libraries(id) ON DELETE CASCADE,
		mode       TEXT NOT NULL,
		PRIMARY KEY (user_id, library_id)
	)`,
	// 42–44: collections, smart (a saved filter) and manual (see collections.go).
	`CREATE TABLE collections (
		id          TEXT PRIMARY KEY,
		name        TEXT NOT NULL,
		kind        TEXT NOT NULL, -- smart or manual
		user_id     BIGINT REFERENCES users(id) ON DELETE CASCADE, -- NULL: shared
		filter      TEXT, -- a smart collection's ItemFilter as JSON
		sort        TEXT NOT NULL DEFAULT '',
		sort_order  TEXT NOT NULL DEFAULT '',
		pin_home    INTEGER NOT NULL DEFAULT 0,
		pin_library BIGINT REFERENCES libraries(id) ON DELETE SET NULL,
		starter     TEXT NOT NULL DEFAULT '',
		created_at  BIGINT NOT NULL, -- milliseconds
		updated_at  BIGINT NOT NULL
	)`,
	`CREATE TABLE collection_items (
		collection_id TEXT NOT NULL REFERENCES collections(id) ON DELETE CASCADE,
		item_id       BIGINT NOT NULL REFERENCES items(id) ON DELETE CASCADE,
		position      INTEGER NOT NULL,
		PRIMARY KEY (collection_id, item_id)
	)`,
	"CREATE INDEX collection_items_item ON collection_items(item_id)",
	// 45–46: titles, descriptions and taglines in other languages (see
	// translations.go), and when a title's were last looked up.
	`CREATE TABLE item_translations (
		item_id  BIGINT NOT NULL REFERENCES items(id) ON DELETE CASCADE,
		language TEXT NOT NULL, -- an i18n language, such as de or pt-BR
		title    TEXT NOT NULL DEFAULT '',
		overview TEXT NOT NULL DEFAULT '',
		tagline  TEXT NOT NULL DEFAULT '',
		search   TEXT NOT NULL DEFAULT '', -- the title in lower case, which SQLite's LOWER can't do beyond ASCII
		PRIMARY KEY (item_id, language)
	)`,
	"ALTER TABLE items ADD COLUMN translations_at BIGINT",
	// 47–49: plugins (internal/plugin). An item of a kind a plugin adds
	// keeps the plugin's facts and data, and a plugin's player keeps things
	// such as saved games per person.
	"ALTER TABLE items ADD COLUMN facts TEXT", // JSON list of {label, value}
	"ALTER TABLE items ADD COLUMN plugin_data TEXT",
	`CREATE TABLE plugin_storage (
		plugin_id  TEXT NOT NULL,
		user_id    BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		key        TEXT NOT NULL,
		value      BYTEA NOT NULL, -- a BLOB in SQLite
		updated_at BIGINT NOT NULL, -- milliseconds
		PRIMARY KEY (plugin_id, user_id, key)
	)`,
	// 50–53: audiobooks (see books.go). A file's own chapters, and a book's
	// narrators and place in a series.
	"ALTER TABLE items ADD COLUMN chapters TEXT",  // JSON list of probe.Chapter
	"ALTER TABLE items ADD COLUMN narrators TEXT", // |Name|Name|, like genres
	"ALTER TABLE items ADD COLUMN series TEXT",
	"ALTER TABLE items ADD COLUMN series_index REAL",
	// 54: a track's own artist, kept when it isn't the album's, such as
	// each artist on a soundtrack or compilation (see music.go).
	"ALTER TABLE items ADD COLUMN track_artist TEXT",
	// 55–58: playlists of songs, each person's own (see playlists.go). A
	// song can be on one more than once, so each place has its own id.
	`CREATE TABLE playlists (
		id         TEXT PRIMARY KEY,
		user_id    BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		name       TEXT NOT NULL,
		created_at BIGINT NOT NULL, -- milliseconds
		updated_at BIGINT NOT NULL
	)`,
	`CREATE TABLE playlist_items (
		id          TEXT PRIMARY KEY,
		playlist_id TEXT NOT NULL REFERENCES playlists(id) ON DELETE CASCADE,
		item_id     BIGINT NOT NULL REFERENCES items(id) ON DELETE CASCADE,
		position    INTEGER NOT NULL,
		added_at    BIGINT NOT NULL -- milliseconds
	)`,
	"CREATE INDEX playlist_items_playlist ON playlist_items(playlist_id, position)",
	"CREATE INDEX playlist_items_item ON playlist_items(item_id)",
	// 59–62: the MusicBrainz release and release group an album's files are
	// tagged with, whether its files' tags have been read for them, and a
	// fresh look online for every album still without a cover (see art.go).
	"ALTER TABLE items ADD COLUMN mb_release TEXT",
	"ALTER TABLE items ADD COLUMN mb_group TEXT",
	"ALTER TABLE items ADD COLUMN tags_read INTEGER NOT NULL DEFAULT 0",
	"UPDATE items SET meta_at = NULL WHERE kind = 'album' AND poster IS NULL",
	// 63–66: podcasts (see podcasts.go). A show's feed, each episode's id in
	// it, and the shows each person follows.
	`CREATE TABLE podcasts (
		item_id       BIGINT PRIMARY KEY REFERENCES items(id) ON DELETE CASCADE,
		feed_url      TEXT NOT NULL,
		link          TEXT NOT NULL DEFAULT '',
		author        TEXT NOT NULL DEFAULT '',
		language      TEXT NOT NULL DEFAULT '',
		etag          TEXT NOT NULL DEFAULT '',
		last_modified TEXT NOT NULL DEFAULT '',
		refreshed_at  BIGINT NOT NULL DEFAULT 0,
		error         TEXT NOT NULL DEFAULT ''
	)`,
	`CREATE TABLE podcast_episodes (
		item_id      BIGINT PRIMARY KEY REFERENCES items(id) ON DELETE CASCADE,
		podcast_id   BIGINT NOT NULL REFERENCES items(id) ON DELETE CASCADE,
		guid         TEXT NOT NULL,
		published    BIGINT NOT NULL DEFAULT 0, -- Unix seconds; 0 when the feed doesn't say
		mime_type    TEXT NOT NULL DEFAULT '',
		link         TEXT NOT NULL DEFAULT '',
		episode_type TEXT NOT NULL DEFAULT 'full', -- full, trailer or bonus
		UNIQUE (podcast_id, guid)
	)`,
	"CREATE INDEX podcast_episodes_published ON podcast_episodes(published)",
	`CREATE TABLE podcast_follows (
		user_id     BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		item_id     BIGINT NOT NULL REFERENCES items(id) ON DELETE CASCADE,
		followed_at BIGINT NOT NULL, -- milliseconds
		PRIMARY KEY (user_id, item_id)
	)`,
	// 67: covers an admin picked or uploaded for an album or book (see
	// images.go), kept here so they outlive the image cache.
	`CREATE TABLE item_images (
		item_id      BIGINT PRIMARY KEY REFERENCES items(id) ON DELETE CASCADE,
		data         BYTEA NOT NULL, -- a BLOB in SQLite
		content_type TEXT NOT NULL,
		source       TEXT NOT NULL DEFAULT '', -- where it came from: a URL, or "upload"
		created_at   BIGINT NOT NULL
	)`,
	// 68: each person's own star ratings (see ratings.go).
	`CREATE TABLE ratings (
		user_id  BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		item_id  BIGINT NOT NULL REFERENCES items(id) ON DELETE CASCADE,
		rating   INTEGER NOT NULL, -- 1 to 10: half stars out of five
		rated_at BIGINT NOT NULL,
		PRIMARY KEY (user_id, item_id)
	)`,
	// 69–70: subtitles found online for a video (see foundsubs.go), kept
	// here rather than next to the video, whose folder may be read-only.
	`CREATE TABLE found_subtitles (
		id         TEXT PRIMARY KEY,
		item_id    BIGINT NOT NULL REFERENCES items(id) ON DELETE CASCADE,
		language   TEXT NOT NULL DEFAULT '', -- ISO 639-1, such as en
		label      TEXT NOT NULL DEFAULT '', -- such as "Portuguese (Brazil)"
		release    TEXT NOT NULL DEFAULT '', -- the release it was made for
		sdh        INTEGER NOT NULL DEFAULT 0,
		forced     INTEGER NOT NULL DEFAULT 0,
		source     TEXT NOT NULL, -- where it came from, such as opensubtitles:<file id>
		data       BYTEA NOT NULL, -- the subtitle file; a BLOB in SQLite
		format     TEXT NOT NULL, -- srt or vtt
		added_by   BIGINT NOT NULL DEFAULT 0, -- the user who added it
		added_at   BIGINT NOT NULL
	)`,
	"CREATE INDEX found_subtitles_item ON found_subtitles(item_id)",
	// 71: where each episode's intro is, found by matching the audio of a
	// season's episodes (see intros.go and internal/intro).
	`CREATE TABLE intros (
		item_id   BIGINT PRIMARY KEY REFERENCES items(id) ON DELETE CASCADE,
		start_ms  BIGINT NOT NULL DEFAULT 0, -- both 0 when none was found
		end_ms    BIGINT NOT NULL DEFAULT 0,
		file_key  TEXT NOT NULL, -- the file and detector version looked at, see MediaKey
		looked_at BIGINT NOT NULL
	)`,
	// 72–75: friends (see friends.go). A friend account sees only the
	// libraries it was given, and so do its profiles. Invites are links an
	// admin sends; each one makes one friend account.
	"ALTER TABLE users ADD COLUMN friend INTEGER NOT NULL DEFAULT 0",
	`CREATE TABLE friend_libraries (
		user_id    BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		library_id BIGINT NOT NULL REFERENCES libraries(id) ON DELETE CASCADE,
		PRIMARY KEY (user_id, library_id)
	)`,
	`CREATE TABLE invites (
		code       TEXT PRIMARY KEY,
		name       TEXT NOT NULL DEFAULT '', -- who it's for, as the admin wrote it
		libraries  TEXT NOT NULL DEFAULT '[]', -- library ids, as JSON
		created_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
		created_at BIGINT NOT NULL,
		expires_at BIGINT NOT NULL,
		used_by    BIGINT REFERENCES users(id) ON DELETE SET NULL,
		used_at    BIGINT
	)`,
	"CREATE INDEX invites_created ON invites(created_at)",
	// 76: the seek bar's preview pictures of each video (see thumbnails.go
	// and internal/thumbs). The pictures are files in the data folder; this
	// says how they're laid out.
	`CREATE TABLE thumbnails (
		item_id     BIGINT PRIMARY KEY REFERENCES items(id) ON DELETE CASCADE,
		file_key    TEXT NOT NULL, -- the file and generator version they show, see MediaKey
		interval_ms BIGINT NOT NULL DEFAULT 0, -- one picture every this often
		width       INTEGER NOT NULL DEFAULT 0, -- of one picture
		height      INTEGER NOT NULL DEFAULT 0,
		across      INTEGER NOT NULL DEFAULT 0, -- pictures across one sheet
		down        INTEGER NOT NULL DEFAULT 0,
		count       INTEGER NOT NULL DEFAULT 0, -- 0 when the file couldn't be read
		made_at     BIGINT NOT NULL
	)`,
	// 77: a TV set up from a phone (see PairedDeviceCode) names its code by
	// the hash of a secret it showed in a QR code, so the phone can find it.
	"ALTER TABLE device_codes ADD COLUMN pair_hash TEXT",
	// 78, 79: each person's downloads for a show they follow (see
	// PodcastDownloads): whether their phones fetch new episodes by
	// themselves, and how many of the newest to keep.
	"ALTER TABLE podcast_follows ADD COLUMN auto_download INTEGER NOT NULL DEFAULT 0",
	"ALTER TABLE podcast_follows ADD COLUMN keep_episodes INTEGER NOT NULL DEFAULT 3",
	// 80–82: albums that play without gaps between songs (see gapless.go):
	// the household's choice (NULL leaves it to Matinee, 1 on, 0 off), what
	// Matinee found by listening (NULL until it has), and which files it
	// listened to.
	"ALTER TABLE items ADD COLUMN gapless INTEGER",
	"ALTER TABLE items ADD COLUMN gapless_found INTEGER",
	"ALTER TABLE items ADD COLUMN gapless_key TEXT",
	// 83: where the end credits of each episode and movie start, found by
	// matching the audio of a season's episodes or by the picture going
	// dark (see endcredits.go and internal/credits).
	`CREATE TABLE end_credits (
		item_id   BIGINT PRIMARY KEY REFERENCES items(id) ON DELETE CASCADE,
		start_ms  BIGINT NOT NULL DEFAULT 0, -- 0 when none were found
		end_ms    BIGINT NOT NULL DEFAULT 0, -- 0 when they run to the end
		source    TEXT NOT NULL DEFAULT '', -- chapters, audio or video
		file_key  TEXT NOT NULL, -- the file and detector version looked at, see MediaKey
		looked_at BIGINT NOT NULL
	)`,
	// 84–86: an album's record label, from its files' tags, and whether its
	// files were read for one (albums scanned before Matinee kept labels are
	// read once; see labels.go).
	"ALTER TABLE items ADD COLUMN label TEXT",
	"ALTER TABLE items ADD COLUMN label_read INTEGER NOT NULL DEFAULT 0",
	"CREATE INDEX items_label ON items(library_id, label)",
	// 87: a radio station's stream; stations are items of kind station at
	// the top of a music library, with no file (see stations.go).
	"ALTER TABLE items ADD COLUMN stream_url TEXT",
	// 88–92: live TV (see livetv.go): playlists of channels an admin added,
	// their channels, and what's on them from each playlist's guide.
	`CREATE TABLE live_sources (
		id           TEXT PRIMARY KEY,
		name         TEXT NOT NULL,
		playlist_url TEXT NOT NULL DEFAULT '', -- empty for iptv-org's lists
		iptv_org     TEXT, -- the countries, categories and languages picked from iptv-org, as JSON; NULL for a playlist
		guide_url    TEXT NOT NULL DEFAULT '',
		created_at   BIGINT NOT NULL,
		refreshed_at BIGINT NOT NULL DEFAULT 0,
		error        TEXT NOT NULL DEFAULT '', -- why the last refresh failed
		guide_at     BIGINT NOT NULL DEFAULT 0,
		guide_error  TEXT NOT NULL DEFAULT ''
	)`,
	`CREATE TABLE live_channels (
		id         TEXT PRIMARY KEY, -- from the source and stream, so it outlives refreshes
		source_id  TEXT NOT NULL REFERENCES live_sources(id) ON DELETE CASCADE,
		position   INTEGER NOT NULL, -- its place in the playlist
		name       TEXT NOT NULL,
		number     TEXT NOT NULL DEFAULT '',
		guide_id   TEXT NOT NULL DEFAULT '',
		logo       TEXT NOT NULL DEFAULT '',
		categories TEXT NOT NULL DEFAULT '', -- the playlist's groups, separated by ;
		stream_url TEXT NOT NULL,
		user_agent TEXT NOT NULL DEFAULT '',
		referrer   TEXT NOT NULL DEFAULT '',
		hidden     INTEGER NOT NULL DEFAULT 0, -- an admin hid it
		fails      INTEGER NOT NULL DEFAULT 0, -- checks failed in a row
		broken     INTEGER NOT NULL DEFAULT 0, -- failed enough checks to be hidden
		checked_at BIGINT NOT NULL DEFAULT 0
	)`,
	"CREATE INDEX live_channels_source ON live_channels(source_id, position)",
	`CREATE TABLE live_programs (
		channel_id  TEXT NOT NULL REFERENCES live_channels(id) ON DELETE CASCADE,
		start_at    BIGINT NOT NULL, -- Unix seconds
		stop_at     BIGINT NOT NULL,
		title       TEXT NOT NULL,
		subtitle    TEXT NOT NULL DEFAULT '',
		description TEXT NOT NULL DEFAULT '',
		category    TEXT NOT NULL DEFAULT '',
		image       TEXT NOT NULL DEFAULT '',
		PRIMARY KEY (channel_id, start_at)
	)`,
	"CREATE INDEX live_programs_stop ON live_programs(stop_at)",
	// 93: an admin picked (or cleared) a movie's or show's online match by
	// hand, so lookups leave it alone (see match.go).
	"ALTER TABLE items ADD COLUMN match_locked INTEGER NOT NULL DEFAULT 0",
	// 94-96: several files of one movie or episode are versions of one
	// item (see versions.go).
	"ALTER TABLE items ADD COLUMN version_of BIGINT REFERENCES items(id) ON DELETE SET NULL",
	"ALTER TABLE items ADD COLUMN edition TEXT",
	"CREATE INDEX items_version_of ON items(version_of)",
	// 97: subtitles lined up with the audio (see subsyncs.go).
	`CREATE TABLE subtitle_syncs (
		item_id    BIGINT NOT NULL REFERENCES items(id) ON DELETE CASCADE,
		track      TEXT NOT NULL,
		file_key   TEXT NOT NULL, -- the subtitle file and the video as they were synced
		state      TEXT NOT NULL, -- synced, inSync, unsure, failed or off
		offset_ms  BIGINT NOT NULL DEFAULT 0,
		rate       DOUBLE PRECISION NOT NULL DEFAULT 1,
		score      DOUBLE PRECISION NOT NULL DEFAULT 0,
		reference  TEXT NOT NULL DEFAULT '', -- audio, or subtitles inside the video
		auto       INTEGER NOT NULL DEFAULT 1, -- done without anyone asking
		updated_at BIGINT NOT NULL,
		PRIMARY KEY (item_id, track)
	)`,
	// 98-99: what people are told about, such as Box Office starting or
	// finishing what they asked for (see notifications.go).
	`CREATE TABLE notifications (
		id         TEXT PRIMARY KEY,
		user_id    BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		source     TEXT NOT NULL, -- where it came from, unique per person, such as boxoffice:<id>:<n>
		event      TEXT NOT NULL,
		level      TEXT NOT NULL DEFAULT 'info',
		title      TEXT NOT NULL,
		body       TEXT NOT NULL DEFAULT '',
		kind       TEXT NOT NULL DEFAULT '', -- movie or show, when it's about a title
		tmdb_id    BIGINT NOT NULL DEFAULT 0,
		tvdb_id    BIGINT NOT NULL DEFAULT 0,
		poster     TEXT NOT NULL DEFAULT '',
		created_at BIGINT NOT NULL,
		read_at    BIGINT NOT NULL DEFAULT 0,
		UNIQUE (user_id, source)
	)`,
	"CREATE INDEX notifications_user ON notifications(user_id, created_at)",
	// 100-103: the same notification again (such as a disk that's still
	// nearly full) adds to the one already there, counted in repeats, in
	// place of another (see notifications.go).
	"ALTER TABLE notifications ADD COLUMN group_key TEXT NOT NULL DEFAULT ''",
	"ALTER TABLE notifications ADD COLUMN repeats INTEGER NOT NULL DEFAULT 1",
	"ALTER TABLE notifications ADD COLUMN first_at BIGINT NOT NULL DEFAULT 0",
	"CREATE INDEX notifications_grouping ON notifications(user_id, group_key)",
	// 104: a radio station an admin added from the home network, such as an
	// Air-Mixer output; the server may reach it there (see stations.go).
	"ALTER TABLE items ADD COLUMN stream_home INTEGER NOT NULL DEFAULT 0",
	// 105-111: with Box Office, a request can be for another edition of a
	// movie, or a better or replacement copy of a title in a library, not
	// only a title to add (see requests.go); and anyone can ask to be told
	// when a title on its way arrives (notify_me).
	"ALTER TABLE requests ADD COLUMN ask TEXT NOT NULL DEFAULT ''",
	"ALTER TABLE requests ADD COLUMN edition TEXT NOT NULL DEFAULT ''",
	"ALTER TABLE requests ADD COLUMN mode TEXT NOT NULL DEFAULT ''",
	"ALTER TABLE requests ADD COLUMN reason TEXT NOT NULL DEFAULT ''",
	"ALTER TABLE requests ADD COLUMN season INTEGER NOT NULL DEFAULT 0",
	"ALTER TABLE requests ADD COLUMN episode INTEGER NOT NULL DEFAULT 0",
	`CREATE TABLE notify_me (
		user_id    BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		kind       TEXT NOT NULL,
		tmdb_id    BIGINT NOT NULL DEFAULT 0,
		tvdb_id    BIGINT NOT NULL DEFAULT 0,
		created_at BIGINT NOT NULL,
		PRIMARY KEY (user_id, kind, tmdb_id, tvdb_id)
	)`,
	// 112: a request filed with Box Office, which decides it on its
	// Requests page: its id there (see boxoffice_requests.go in api).
	"ALTER TABLE requests ADD COLUMN boxoffice_id BIGINT NOT NULL DEFAULT 0",
	// 113–114: ids in folder and file names, like {tmdb-949}, now pin a
	// match and keep same-named shows apart. Files named with them are
	// filed again on the next scan, and their movies looked up again by id.
	`UPDATE items SET mtime = 0 WHERE path IS NOT NULL AND kind IN ('movie', 'episode')
		AND (LOWER(path) LIKE '%tmdb%' OR LOWER(path) LIKE '%tvdb%' OR LOWER(path) LIKE '%imdb%')`,
	`UPDATE items SET meta_at = NULL WHERE path IS NOT NULL AND kind = 'movie' AND match_locked = 0
		AND (LOWER(path) LIKE '%tmdb%' OR LOWER(path) LIKE '%imdb%')`,
	// 115–116: shows of the same name can be two shows now (see
	// EnsureShow), so a show's title no longer has to be unique.
	"DROP INDEX items_container_key",
	`CREATE UNIQUE INDEX items_container_key ON items(library_id, kind, COALESCE(parent_id, 0), title, COALESCE(index_number, -1))
		WHERE path IS NULL AND kind <> 'show'`,
	// 117–119: a movie in parts (CD1, CD2) is one movie: its other parts
	// point to its first (see fileparts.go).
	"ALTER TABLE items ADD COLUMN file_part_of BIGINT REFERENCES items(id) ON DELETE SET NULL",
	"ALTER TABLE items ADD COLUMN file_part INTEGER",
	"CREATE INDEX items_file_part_of ON items(file_part_of)",
	// 120–121: a first part named "Heat CD1" was titled so; it's filed
	// again, without the part in its title, and looked up again by that.
	`UPDATE items SET mtime = 0 WHERE kind = 'movie' AND path IS NOT NULL AND (
		LOWER(path) LIKE '%cd1%' OR LOWER(path) LIKE '%cd_1%' OR LOWER(path) LIKE '%dvd1%' OR LOWER(path) LIKE '%dvd_1%' OR LOWER(path) LIKE '%disc1%' OR LOWER(path) LIKE '%disc_1%' OR LOWER(path) LIKE '%disk1%' OR LOWER(path) LIKE '%disk_1%' OR LOWER(path) LIKE '%part1%' OR LOWER(path) LIKE '%part_1%' OR LOWER(path) LIKE '%pt1%' OR LOWER(path) LIKE '%pt_1%')`,
	`UPDATE items SET meta_at = NULL WHERE kind = 'movie' AND path IS NOT NULL AND tmdb_id IS NULL AND match_locked = 0 AND (
		LOWER(path) LIKE '%cd1%' OR LOWER(path) LIKE '%cd_1%' OR LOWER(path) LIKE '%dvd1%' OR LOWER(path) LIKE '%dvd_1%' OR LOWER(path) LIKE '%disc1%' OR LOWER(path) LIKE '%disc_1%' OR LOWER(path) LIKE '%disk1%' OR LOWER(path) LIKE '%disk_1%' OR LOWER(path) LIKE '%part1%' OR LOWER(path) LIKE '%part_1%' OR LOWER(path) LIKE '%pt1%' OR LOWER(path) LIKE '%pt_1%')`,
	// 122: episodes named without S01E01 ("Season 2/04 - Title.mkv") or by
	// air date are understood now. Before, they were filed as specials;
	// those are filed again on the next scan.
	`UPDATE items SET mtime = 0 WHERE kind = 'episode' AND path IS NOT NULL
		AND parent_id IN (SELECT id FROM items WHERE kind = 'season' AND index_number = 0)`,
	// 123–126: details from .nfo files and details admins edit by hand
	// (see localmeta.go), and where each library's details come from first.
	"ALTER TABLE items ADD COLUMN locked_fields TEXT NOT NULL DEFAULT ''",
	"ALTER TABLE items ADD COLUMN nfo_fields TEXT NOT NULL DEFAULT ''",
	"ALTER TABLE items ADD COLUMN nfo_hash TEXT NOT NULL DEFAULT ''",
	"ALTER TABLE libraries ADD COLUMN metadata_mode TEXT NOT NULL DEFAULT ''",
	// 127–132: problems reported with a copy that Box Office fixes by
	// itself: what was reported and the language wanted go with the request
	// for another copy, and the issue keeps that request and the file it
	// was about, to close once another file is in (see requests.go).
	"ALTER TABLE requests ADD COLUMN problem TEXT NOT NULL DEFAULT ''",
	"ALTER TABLE requests ADD COLUMN language TEXT NOT NULL DEFAULT ''",
	"ALTER TABLE issues ADD COLUMN language TEXT NOT NULL DEFAULT ''",
	"ALTER TABLE issues ADD COLUMN request_id TEXT NOT NULL DEFAULT ''",
	"ALTER TABLE issues ADD COLUMN file_key TEXT NOT NULL DEFAULT ''",
	"ALTER TABLE requests ADD COLUMN file_name TEXT NOT NULL DEFAULT ''",
	// 133: the sound and subtitle tracks each person picked for a title,
	// played again next time (see trackchoices.go).
	`CREATE TABLE track_choices (
		user_id           BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		item_id           BIGINT NOT NULL REFERENCES items(id) ON DELETE CASCADE,
		audio             INTEGER NOT NULL DEFAULT -1, -- index among the audio streams; -1 when not picked
		audio_language    TEXT NOT NULL DEFAULT '',
		audio_kind        TEXT NOT NULL DEFAULT '', -- commentary or descriptive, else ''
		subtitle          TEXT NOT NULL DEFAULT '', -- a track id, off, or '' when not picked
		subtitle_language TEXT NOT NULL DEFAULT '',
		subtitle_kind     TEXT NOT NULL DEFAULT '', -- forced or sdh, else ''
		updated_at        BIGINT NOT NULL,
		PRIMARY KEY (user_id, item_id)
	)`,
	// 134: how many times a file's share stopped answering while a
	// background job read it (see stalls.go).
	`CREATE TABLE share_stalls (
		item_id  BIGINT PRIMARY KEY REFERENCES items(id) ON DELETE CASCADE,
		file_key TEXT NOT NULL, -- the file's size and mtime, see MediaKey
		count    INTEGER NOT NULL,
		last_at  BIGINT NOT NULL
	)`,
	// 135: forget videos set aside as unreadable before the background
	// jobs could tell a damaged file from a share that dropped while it was
	// read. Most were fine; they get their previews made again, and the
	// damaged ones are set aside again.
	"DELETE FROM thumbnails WHERE count = 0",
	// 136: .nfo files' cast and crew are read now; read every file again.
	"UPDATE items SET nfo_hash = '' WHERE nfo_hash <> ''",
	// 137–143: episodes named by their number from the show's first
	// ("Show - 0123"), and the order each show's are put in seasons by
	// (see absolute.go). Before, they were filed as specials; those are
	// filed again on the next scan.
	"ALTER TABLE items ADD COLUMN absolute_number INTEGER",
	"ALTER TABLE items ADD COLUMN absolute_compact INTEGER NOT NULL DEFAULT 0",
	"ALTER TABLE items ADD COLUMN placed_order TEXT NOT NULL DEFAULT ''",
	"ALTER TABLE items ADD COLUMN tmdb_season INTEGER",
	"ALTER TABLE items ADD COLUMN tmdb_episode INTEGER",
	"ALTER TABLE items ADD COLUMN episode_order TEXT NOT NULL DEFAULT ''",
	`UPDATE items SET mtime = 0 WHERE kind = 'episode' AND path IS NOT NULL
		AND parent_id IN (SELECT id FROM items WHERE kind = 'season' AND index_number = 0)`,
	// 144: games' box art is looked for harder (pictures beside them, and
	// libretro's for another region or a name written differently); every
	// game in a Games library is filed again on the next scan.
	`UPDATE items SET mtime = 0 WHERE kind = 'game' AND path IS NOT NULL
		AND library_id IN (SELECT id FROM libraries WHERE kind = 'games')`,
	// 145: the Games library plays arcade games itself, so the Arcade
	// plugin's libraries become Games libraries.
	"UPDATE libraries SET kind = 'games' WHERE kind = 'arcade'",
	// 146: Games libraries file arcade sets, more systems' games, each
	// game's other versions under it and its backdrop; every game is filed
	// again on the next scan.
	`UPDATE items SET mtime = 0 WHERE kind = 'game' AND path IS NOT NULL
		AND library_id IN (SELECT id FROM libraries WHERE kind = 'games')`,
	// 147: episodes of shows numbered by year without being daily (Horizon's
	// S2009E03) are found by title or place in the year now; those that
	// found nothing are looked up again.
	`UPDATE items SET meta_at = NULL WHERE kind = 'episode' AND tmdb_id IS NULL AND index_number < 100
		AND parent_id IN (SELECT id FROM items WHERE kind = 'season' AND index_number >= 1900)`,
	// 148: movies' and shows' scores on IMDb, Rotten Tomatoes and
	// Metacritic, looked up by IMDb id once an admin enters an OMDb key
	// (see scores.go). A row with no scores means none were found.
	`CREATE TABLE item_scores (
		item_id         BIGINT PRIMARY KEY REFERENCES items(id) ON DELETE CASCADE,
		imdb_id         TEXT NOT NULL, -- the id they were looked up by
		imdb_rating     INTEGER, -- tenths: 88 is 8.8 out of 10
		imdb_votes      BIGINT,
		rotten_tomatoes INTEGER, -- Tomatometer, percent
		metacritic      INTEGER, -- Metascore, out of 100
		looked_at       BIGINT NOT NULL
	)`,
	// 149–150: how loud each video is, measured in the background so Volume
	// boost's Auto can bring quiet ones up (see loudness.go), and the boost
	// each person picked for a title, played again next time.
	`CREATE TABLE loudness (
		item_id     BIGINT PRIMARY KEY REFERENCES items(id) ON DELETE CASCADE,
		file_key    TEXT NOT NULL, -- the file and meter version measured, see MediaKey
		lufs        DOUBLE PRECISION, -- integrated loudness; NULL when the sound couldn't be measured
		measured_at BIGINT NOT NULL
	)`,
	"ALTER TABLE track_choices ADD COLUMN boost TEXT NOT NULL DEFAULT ''",
	// 151–152: each person's Trakt sign-in, and what Matinee last knew was
	// on their Trakt account, so sync can tell which side changed (see
	// trakt.go).
	`CREATE TABLE trakt_accounts (
		user_id        BIGINT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
		username       TEXT NOT NULL DEFAULT '',
		access_token   TEXT NOT NULL,
		refresh_token  TEXT NOT NULL,
		expires_at     BIGINT NOT NULL,
		import_history INTEGER NOT NULL DEFAULT 1, -- bring watched history and ratings from Trakt
		sync_watchlist INTEGER NOT NULL DEFAULT 1, -- keep the watch list the same on both
		activities     TEXT NOT NULL DEFAULT '', -- Trakt's last activities when last read, as JSON
		synced_at      BIGINT NOT NULL DEFAULT 0,
		error          TEXT NOT NULL DEFAULT '', -- why the last sync failed; signed-out when it needs connecting again
		lease_until    BIGINT NOT NULL DEFAULT 0, -- a server syncing this account holds it until then
		connected_at   BIGINT NOT NULL
	)`,
	`CREATE TABLE trakt_state (
		user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		what    TEXT NOT NULL, -- watched, rating or watchlist
		title   TEXT NOT NULL, -- m:<tmdb> for a movie; s:<tmdb>[:<season>[:<episode>]] for a show, season or episode
		value   INTEGER NOT NULL, -- the rating; 1 for watched and watchlist
		at      BIGINT NOT NULL, -- when it was last watched, rated or listed
		PRIMARY KEY (user_id, what, title)
	)`,
}

func now() int64 { return time.Now().Unix() }

// SortTitle drops a leading article so "The Matrix" sorts under M.
func SortTitle(title string) string {
	t := strings.ToLower(strings.TrimSpace(title))
	for _, a := range []string{"the ", "a ", "an "} {
		if strings.HasPrefix(t, a) && len(t) > len(a) {
			return t[len(a):]
		}
	}
	return t
}

// ---- users and sessions ----

type User struct {
	ID       int64  `json:"id"`
	Username string `json:"username"` // a profile's name, for profiles
	IsAdmin  bool   `json:"isAdmin"`
	// Guest is the home network's shared account (see HomeGuest), or one of its profiles.
	Guest bool `json:"guest,omitempty"`
	// AccountID is the account a profile belongs to; 0 for accounts.
	AccountID int64 `json:"accountId,omitempty"`
	// KidsLevel limits a kids profile to titles rated up to it (see the
	// rating package); 0 for everyone else.
	KidsLevel int    `json:"kidsLevel,omitempty"`
	Avatar    string `json:"avatar,omitempty"` // a colour name the apps know, such as coral
	HasPIN    bool   `json:"hasPin,omitempty"`
	// Friend is an account made from an invite, or one of its profiles: it
	// sees only the libraries it was given (see friends.go).
	Friend  bool `json:"friend,omitempty"`
	hash    string
	pinHash string
}

func (u User) PasswordHash() string { return u.hash }
func (u User) PINHash() string      { return u.pinHash }

// Account is the id of the account a user is, or belongs to as a profile.
func (u User) Account() int64 {
	if u.AccountID != 0 {
		return u.AccountID
	}
	return u.ID
}

// userCols selects a user for scanUser; u is the users table.
const userCols = `u.id, u.username, u.is_admin, u.password_hash, u.guest, COALESCE(u.parent_id, 0),
	u.display_name, u.pin_hash, u.kids_level, u.avatar,
	COALESCE((SELECT a.guest FROM users a WHERE a.id = u.parent_id), 0),
	COALESCE((SELECT a.friend FROM users a WHERE a.id = u.parent_id), u.friend)`

func scanUserRow(r scanner, extra ...any) (User, error) {
	var u User
	var parentGuest bool
	var display string
	err := r.Scan(append([]any{&u.ID, &u.Username, &u.IsAdmin, &u.hash, &u.Guest, &u.AccountID,
		&display, &u.pinHash, &u.KidsLevel, &u.Avatar, &parentGuest, &u.Friend}, extra...)...)
	if err != nil {
		return u, err
	}
	u.HasPIN = u.pinHash != ""
	switch {
	case u.AccountID != 0:
		u.Username, u.IsAdmin, u.Guest = display, false, parentGuest
	case u.Guest:
		u.Username = "Home"
	}
	return u, nil
}

func (s *Store) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM users WHERE guest = 0 AND parent_id IS NULL").Scan(&n)
	return n, err
}

func (s *Store) CreateUser(ctx context.Context, username, passwordHash string, admin bool) (User, error) {
	var id int64
	err := s.db.QueryRowContext(ctx,
		"INSERT INTO users (username, password_hash, is_admin, created_at) VALUES (?, ?, ?, ?) RETURNING id",
		username, passwordHash, b2i(admin), now()).Scan(&id)
	if err != nil {
		return User{}, err
	}
	return User{ID: id, Username: username, IsAdmin: admin, hash: passwordHash}, nil
}

// Users lists the accounts people sign in with, leaving out the home
// network's guest account and profiles.
func (s *Store) Users(ctx context.Context) ([]User, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+userCols+" FROM users u WHERE u.guest = 0 AND u.parent_id IS NULL ORDER BY u.username")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []User
	for rows.Next() {
		u, err := scanUserRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Store) UserByName(ctx context.Context, username string) (User, error) {
	return s.scanUser(s.db.QueryRowContext(ctx,
		"SELECT "+userCols+" FROM users u WHERE lower(u.username) = lower(?) AND u.guest = 0 AND u.parent_id IS NULL", username))
}

// UserByID returns an account people sign in to: not the guest account, and
// not a profile.
func (s *Store) UserByID(ctx context.Context, id int64) (User, error) {
	return s.scanUser(s.db.QueryRowContext(ctx,
		"SELECT "+userCols+" FROM users u WHERE u.id = ? AND u.guest = 0 AND u.parent_id IS NULL", id))
}

// Viewer returns anyone who can watch: an account, the guest account or a profile.
func (s *Store) Viewer(ctx context.Context, id int64) (User, error) {
	return s.scanUser(s.db.QueryRowContext(ctx, "SELECT "+userCols+" FROM users u WHERE u.id = ?", id))
}

// ErrLastAdmin means a change would leave the server with no admin.
var ErrLastAdmin = errors.New("the server needs at least one admin")

// otherAdmins is true when an account other than the one given is an admin.
// Changes to admins check it in the same statement as the change.
const otherAdmins = "EXISTS (SELECT 1 FROM users o WHERE o.is_admin = 1 AND o.guest = 0 AND o.id <> ?)"

func (s *Store) SetPassword(ctx context.Context, userID int64, passwordHash string) error {
	res, err := s.db.ExecContext(ctx, "UPDATE users SET password_hash = ? WHERE id = ? AND guest = 0 AND parent_id IS NULL", passwordHash, userID)
	return oneRow(res, err)
}

// SetAdmin makes an account an admin or not. The last admin stays one.
func (s *Store) SetAdmin(ctx context.Context, userID int64, admin bool) error {
	if _, err := s.UserByID(ctx, userID); err != nil {
		return err
	}
	q := "UPDATE users SET is_admin = ? WHERE id = ? AND guest = 0"
	args := []any{b2i(admin), userID}
	if !admin {
		q += " AND (is_admin = 0 OR " + otherAdmins + ")"
		args = append(args, userID)
	}
	res, err := s.db.ExecContext(ctx, q, args...)
	if err := oneRow(res, err); errors.Is(err, ErrNotFound) {
		return ErrLastAdmin
	} else if err != nil {
		return err
	}
	return nil
}

// DeleteUser removes an account and everything that belongs to it: sessions,
// watch history, watch list, downloads, requests and settings. The last admin
// can't be removed.
func (s *Store) DeleteUser(ctx context.Context, userID int64) error {
	if _, err := s.UserByID(ctx, userID); err != nil {
		return err
	}
	t, err := s.db.BeginTx(ctx)
	if err != nil {
		return err
	}
	defer t.Rollback()
	// The other tables follow with ON DELETE CASCADE; per-user settings are
	// keys like "theme:user:<id>".
	if _, err := t.ExecContext(ctx, "DELETE FROM settings WHERE key LIKE ?", "%:user:"+strconv.FormatInt(userID, 10)); err != nil {
		return err
	}
	// Its profiles' too.
	if _, err := t.ExecContext(ctx, `DELETE FROM settings WHERE EXISTS (
		SELECT 1 FROM users u WHERE u.parent_id = ? AND settings.key LIKE '%:user:' || CAST(u.id AS TEXT))`, userID); err != nil {
		return err
	}
	res, err := t.ExecContext(ctx, "DELETE FROM users WHERE id = ? AND guest = 0 AND (is_admin = 0 OR "+otherAdmins+")", userID, userID)
	if err := oneRow(res, err); errors.Is(err, ErrNotFound) {
		return ErrLastAdmin
	} else if err != nil {
		return err
	}
	return t.Commit()
}

// DeleteOtherSessions signs a user out everywhere but the session keep
// ("" signs them out everywhere). Those devices' downloads go with them.
func (s *Store) DeleteOtherSessions(ctx context.Context, userID int64, keep string) error {
	rows, err := s.db.QueryContext(ctx, "SELECT token FROM sessions WHERE user_id = ? AND token <> ?", userID, keep)
	if err != nil {
		return err
	}
	var tokens []string
	for rows.Next() {
		var token string
		if err := rows.Scan(&token); err != nil {
			rows.Close()
			return err
		}
		tokens = append(tokens, token)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, token := range tokens {
		if err := s.DeleteSession(ctx, token); err != nil {
			return err
		}
	}
	return nil
}

// oneRow turns an update that matched nothing into ErrNotFound.
func oneRow(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) scanUser(row *sql.Row) (User, error) {
	u, err := scanUserRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return u, ErrNotFound
	}
	return u, err
}

// Device names the app or browser a session belongs to.
type Device struct {
	Name     string
	Platform string // ios, android, web, tv…
}

func (s *Store) CreateSession(ctx context.Context, userID int64, ttl time.Duration, dev Device) (string, error) {
	return s.createSession(ctx, userID, 0, false, ttl, dev)
}

// CreateHomeSession starts a session for a device at home that picked one of
// the guest account's profiles. It only works from the home network.
func (s *Store) CreateHomeSession(ctx context.Context, guestID, profileID int64, ttl time.Duration, dev Device) (string, error) {
	return s.createSession(ctx, guestID, profileID, true, ttl, dev)
}

func (s *Store) createSession(ctx context.Context, userID, profileID int64, homeOnly bool, ttl time.Duration, dev Device) (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	token := hex.EncodeToString(b)
	_, err := s.db.ExecContext(ctx, `INSERT INTO sessions (token, user_id, expires_at, device_name, platform, created_at, last_seen_at, profile_id, home_only)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		token, userID, time.Now().Add(ttl).Unix(), dev.Name, dev.Platform, now(), now(), nullInt64(profileID), b2i(homeOnly))
	return token, err
}

// seenEvery is how stale last_seen_at may get, so requests don't each write to the database.
const seenEvery = 5 * 60

// SessionUser returns who a session watches as: the profile it picked, or
// else its account. homeOnly is true for sessions that only work at home.
func (s *Store) SessionUser(ctx context.Context, token string) (u User, homeOnly bool, err error) {
	var seen int64
	u, err = scanUserRow(s.db.QueryRowContext(ctx, `
		SELECT `+userCols+`, s.last_seen_at, s.home_only
		FROM sessions s JOIN users u ON u.id = COALESCE(s.profile_id, s.user_id)
		WHERE s.token = ? AND s.expires_at > ?`, token, now()), &seen, &homeOnly)
	if errors.Is(err, sql.ErrNoRows) {
		return u, false, ErrNotFound
	}
	if err != nil {
		return u, false, err
	}
	if now()-seen > seenEvery {
		// A device in use stays signed in: its session runs out a whole
		// SessionTTL after it was last used, not after it signed in, so
		// something always on, like a TV or Home Assistant, never has to
		// sign in again.
		s.db.ExecContext(ctx, `UPDATE sessions SET last_seen_at = ?,
			expires_at = CASE WHEN last_seen_at > 0 THEN expires_at + (? - last_seen_at) ELSE expires_at END
			WHERE token = ?`, now(), now(), token)
	}
	return u, homeOnly, nil
}

// SetSessionProfile switches the profile a session watches as; 0 goes back
// to the account itself.
func (s *Store) SetSessionProfile(ctx context.Context, token string, profileID int64) error {
	_, err := s.db.ExecContext(ctx, "UPDATE sessions SET profile_id = ? WHERE token = ?", nullInt64(profileID), token)
	return err
}

// DeleteSession signs a device out. Its downloads go with it.
func (s *Store) DeleteSession(ctx context.Context, token string) error {
	if _, err := s.db.ExecContext(ctx, "DELETE FROM downloads WHERE device_id = ?", SessionID(token)); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, "DELETE FROM sessions WHERE token = ?", token)
	return err
}

// ---- libraries ----

type Library struct {
	ID    int64    `json:"id"`
	Name  string   `json:"name"`
	Kind  string   `json:"kind"` // movies, tv or music
	Paths []string `json:"paths"`
	// MetadataMode says where movies' and shows' details come from first:
	// PreferLocal, PreferOnline or LocalOnly.
	MetadataMode string `json:"metadataMode"`
}

func (s *Store) CreateLibrary(ctx context.Context, name, kind string, paths []string) (Library, error) {
	tx, err := s.db.BeginTx(ctx)
	if err != nil {
		return Library{}, err
	}
	defer tx.Rollback()
	var id int64
	err = tx.QueryRowContext(ctx, "INSERT INTO libraries (name, kind, created_at) VALUES (?, ?, ?) RETURNING id", name, kind, now()).Scan(&id)
	if err != nil {
		return Library{}, err
	}
	for _, p := range paths {
		if _, err := tx.ExecContext(ctx, "INSERT INTO library_paths (library_id, path) VALUES (?, ?) ON CONFLICT DO NOTHING", id, p); err != nil {
			return Library{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Library{}, err
	}
	return Library{ID: id, Name: name, Kind: kind, Paths: paths}, nil
}

// LibraryCount is how big a library is: its titles (movies, shows,
// artists) and its files.
type LibraryCount struct{ Titles, Files int }

// LibraryCounts counts every library's titles and files.
func (s *Store) LibraryCounts(ctx context.Context) (map[int64]LibraryCount, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT library_id,
		SUM(CASE WHEN parent_id IS NULL THEN 1 ELSE 0 END),
		SUM(CASE WHEN path IS NOT NULL AND path <> '' THEN 1 ELSE 0 END)
		FROM items WHERE version_of IS NULL AND file_part_of IS NULL GROUP BY library_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]LibraryCount{}
	for rows.Next() {
		var id int64
		var c LibraryCount
		if err := rows.Scan(&id, &c.Titles, &c.Files); err != nil {
			return nil, err
		}
		out[id] = c
	}
	return out, rows.Err()
}

func (s *Store) Libraries(ctx context.Context) ([]Library, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, name, kind, metadata_mode FROM libraries ORDER BY name")
	if err != nil {
		return nil, err
	}
	out := []Library{}
	byID := map[int64]int{}
	for rows.Next() {
		l := Library{Paths: []string{}}
		if err := rows.Scan(&l.ID, &l.Name, &l.Kind, &l.MetadataMode); err != nil {
			rows.Close()
			return nil, err
		}
		byID[l.ID] = len(out)
		out = append(out, l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	prows, err := s.db.QueryContext(ctx, "SELECT library_id, path FROM library_paths ORDER BY path")
	if err != nil {
		return nil, err
	}
	defer prows.Close()
	for prows.Next() {
		var id int64
		var p string
		if err := prows.Scan(&id, &p); err != nil {
			return nil, err
		}
		if i, ok := byID[id]; ok {
			out[i].Paths = append(out[i].Paths, p)
		}
	}
	return out, prows.Err()
}

func (s *Store) Library(ctx context.Context, id int64) (Library, error) {
	libs, err := s.Libraries(ctx)
	if err != nil {
		return Library{}, err
	}
	for _, l := range libs {
		if l.ID == id {
			return l, nil
		}
	}
	return Library{}, ErrNotFound
}

func (s *Store) DeleteLibrary(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, "DELETE FROM libraries WHERE id = ?", id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
