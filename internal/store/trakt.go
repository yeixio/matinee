package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Each person can connect their own Trakt account (see internal/trakt and
// api/trakt.go). trakt_accounts holds the sign-in; trakt_state what
// Matinee last knew was on the Trakt account, per title, so a sync can
// tell a change made here from one made on Trakt.

// TraktSignedOut is a TraktAccount's Error when the sign-in no longer
// works and the person needs to connect again.
const TraktSignedOut = "signed-out"

// TraktAccount is someone's Trakt sign-in and how they want it synced.
type TraktAccount struct {
	UserID       int64
	Username     string
	AccessToken  string
	RefreshToken string
	ExpiresAt    time.Time
	// ImportHistory brings watched history and ratings from Trakt, not
	// only to it. SyncWatchList keeps the watch list the same on both.
	ImportHistory bool
	SyncWatchList bool
	Activities    string // Trakt's last activities when last read, as JSON
	SyncedAt      time.Time
	Error         string
	ConnectedAt   time.Time
}

const traktCols = `user_id, username, access_token, refresh_token, expires_at, import_history, sync_watchlist,
	activities, synced_at, error, connected_at`

func scanTrakt(r scanner) (TraktAccount, error) {
	var a TraktAccount
	var exp, synced, connected int64
	err := r.Scan(&a.UserID, &a.Username, &a.AccessToken, &a.RefreshToken, &exp, &a.ImportHistory, &a.SyncWatchList,
		&a.Activities, &synced, &a.Error, &connected)
	if errors.Is(err, sql.ErrNoRows) {
		return a, ErrNotFound
	}
	a.ExpiresAt, a.ConnectedAt = time.Unix(exp, 0), time.Unix(connected, 0)
	if synced > 0 {
		a.SyncedAt = time.Unix(synced, 0)
	}
	return a, err
}

// TraktAccount is someone's Trakt sign-in, or ErrNotFound.
func (s *Store) TraktAccount(ctx context.Context, userID int64) (TraktAccount, error) {
	return scanTrakt(s.db.QueryRowContext(ctx, "SELECT "+traktCols+" FROM trakt_accounts WHERE user_id = ?", userID))
}

// TraktAccounts lists everyone who connected Trakt.
func (s *Store) TraktAccounts(ctx context.Context) ([]TraktAccount, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+traktCols+" FROM trakt_accounts ORDER BY user_id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TraktAccount
	for rows.Next() {
		a, err := scanTrakt(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ConnectTrakt saves a new sign-in for someone. Connecting again, even to
// another Trakt account, starts sync afresh, keeping their choices.
func (s *Store) ConnectTrakt(ctx context.Context, userID int64, username, access, refresh string, expires time.Time) error {
	t, err := s.db.BeginTx(ctx)
	if err != nil {
		return err
	}
	defer t.Rollback()
	if _, err := t.ExecContext(ctx, "DELETE FROM trakt_state WHERE user_id = ?", userID); err != nil {
		return err
	}
	if _, err := t.ExecContext(ctx, `
		INSERT INTO trakt_accounts (user_id, username, access_token, refresh_token, expires_at, connected_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (user_id) DO UPDATE SET username = excluded.username, access_token = excluded.access_token,
			refresh_token = excluded.refresh_token, expires_at = excluded.expires_at, connected_at = excluded.connected_at,
			activities = '', synced_at = 0, error = '', lease_until = 0`,
		userID, username, access, refresh, expires.Unix(), now()); err != nil {
		return err
	}
	return t.Commit()
}

// SetTraktToken saves a refreshed sign-in, unless another server already
// refreshed it (the refresh token isn't oldRefresh any more); it reports
// whether it saved.
func (s *Store) SetTraktToken(ctx context.Context, userID int64, oldRefresh, access, refresh string, expires time.Time) (bool, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE trakt_accounts SET access_token = ?, refresh_token = ?, expires_at = ?
		WHERE user_id = ? AND refresh_token = ?`, access, refresh, expires.Unix(), userID, oldRefresh)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// SetTraktOptions saves how someone wants Trakt synced. Turning bringing
// things from Trakt or the watch list on forgets what sync knew about
// them, so the next sync compares both sides afresh.
func (s *Store) SetTraktOptions(ctx context.Context, userID int64, importHistory, watchList bool) error {
	a, err := s.TraktAccount(ctx, userID)
	if err != nil {
		return err
	}
	t, err := s.db.BeginTx(ctx)
	if err != nil {
		return err
	}
	defer t.Rollback()
	var forget []string
	if importHistory && !a.ImportHistory {
		forget = append(forget, "watched", "rating")
	}
	if watchList && !a.SyncWatchList {
		forget = append(forget, "watchlist")
	}
	for _, what := range forget {
		if _, err := t.ExecContext(ctx, "DELETE FROM trakt_state WHERE user_id = ? AND what = ?", userID, what); err != nil {
			return err
		}
	}
	activities := a.Activities
	if len(forget) > 0 {
		activities = ""
	}
	if _, err := t.ExecContext(ctx, "UPDATE trakt_accounts SET import_history = ?, sync_watchlist = ?, activities = ? WHERE user_id = ?",
		b2i(importHistory), b2i(watchList), activities, userID); err != nil {
		return err
	}
	return t.Commit()
}

// SetTraktSynced records how a sync went: Trakt's last activities when it
// ended ("" keeps what was there), and why it failed ("" when it didn't).
func (s *Store) SetTraktSynced(ctx context.Context, userID int64, activities, syncErr string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE trakt_accounts SET
		activities = CASE WHEN ? = '' THEN activities ELSE ? END, error = ?,
		synced_at = CASE WHEN ? = '' THEN ? ELSE synced_at END
		WHERE user_id = ?`, activities, activities, syncErr, syncErr, now(), userID)
	return err
}

// SetTraktError records that something failed outside a sync, such as a
// sign-in that stopped working.
func (s *Store) SetTraktError(ctx context.Context, userID int64, msg string) error {
	_, err := s.db.ExecContext(ctx, "UPDATE trakt_accounts SET error = ? WHERE user_id = ?", msg, userID)
	return err
}

// DisconnectTrakt forgets someone's Trakt sign-in and what sync knew.
func (s *Store) DisconnectTrakt(ctx context.Context, userID int64) error {
	if _, err := s.db.ExecContext(ctx, "DELETE FROM trakt_state WHERE user_id = ?", userID); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, "DELETE FROM trakt_accounts WHERE user_id = ?", userID)
	return err
}

// ClaimTrakt lets one server at a time sync someone's account (several
// may share the database): it reports whether this one may, for d.
func (s *Store) ClaimTrakt(ctx context.Context, userID int64, d time.Duration) (bool, error) {
	n := now()
	res, err := s.db.ExecContext(ctx, "UPDATE trakt_accounts SET lease_until = ? WHERE user_id = ? AND lease_until <= ?",
		n+int64(d/time.Second), userID, n)
	if err != nil {
		return false, err
	}
	c, _ := res.RowsAffected()
	return c > 0, nil
}

// ReleaseTrakt lets other servers sync the account again.
func (s *Store) ReleaseTrakt(ctx context.Context, userID int64) error {
	_, err := s.db.ExecContext(ctx, "UPDATE trakt_accounts SET lease_until = 0 WHERE user_id = ?", userID)
	return err
}

// TraktMark is what is known about one title on one side.
type TraktMark struct {
	Value int   // the rating, or 1
	At    int64 // when, unix seconds
}

// TraktState is what sync last knew was on the Trakt account for one kind
// of thing ("watched", "rating" or "watchlist"), by title key.
func (s *Store) TraktState(ctx context.Context, userID int64, what string) (map[string]TraktMark, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT title, value, at FROM trakt_state WHERE user_id = ? AND what = ?", userID, what)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]TraktMark{}
	for rows.Next() {
		var k string
		var m TraktMark
		if err := rows.Scan(&k, &m.Value, &m.At); err != nil {
			return nil, err
		}
		out[k] = m
	}
	return out, rows.Err()
}

// SetTraktState replaces what sync knows for one kind of thing.
func (s *Store) SetTraktState(ctx context.Context, userID int64, what string, marks map[string]TraktMark) error {
	t, err := s.db.BeginTx(ctx)
	if err != nil {
		return err
	}
	defer t.Rollback()
	if _, err := t.ExecContext(ctx, "DELETE FROM trakt_state WHERE user_id = ? AND what = ?", userID, what); err != nil {
		return err
	}
	for k, m := range marks {
		if _, err := t.ExecContext(ctx, "INSERT INTO trakt_state (user_id, what, title, value, at) VALUES (?, ?, ?, ?, ?)",
			userID, what, k, m.Value, m.At); err != nil {
			return err
		}
	}
	return t.Commit()
}

// SetTraktMark records one thing sync now knows is on Trakt, such as a
// play scrobbled as it ended.
func (s *Store) SetTraktMark(ctx context.Context, userID int64, what, key string, m TraktMark) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO trakt_state (user_id, what, title, value, at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (user_id, what, title) DO UPDATE SET value = excluded.value, at = excluded.at`, userID, what, key, m.Value, m.At)
	return err
}

// TraktTitle is a movie, show, season or episode someone can see, with
// what they did with it, for sync.
type TraktTitle struct {
	ID         int64
	Kind       string
	Key        string // see TraktKey
	Played     bool
	PositionMs int64
	ProgressAt int64 // when progress last changed; 0 for none
	Rating     int   // 0 for none
	RatedAt    int64
	Listed     bool
	ListedAt   int64 // unix seconds
}

// TraktKey names a title the way sync matches it on Trakt: by its TMDB
// id, and a season's or episode's show's id and their numbers.
func TraktKey(kind string, tmdb int64, season, episode int) string {
	switch kind {
	case "movie":
		return fmt.Sprintf("m:%d", tmdb)
	case "show":
		return fmt.Sprintf("s:%d", tmdb)
	case "season":
		return fmt.Sprintf("s:%d:%d", tmdb, season)
	case "episode":
		return fmt.Sprintf("s:%d:%d:%d", tmdb, season, episode)
	}
	return ""
}

// TraktTitles lists the movies, shows, seasons and episodes someone can
// see that can be matched on Trakt (they have a TMDB id, or their show
// has), with their progress, rating and watch list place.
func (s *Store) TraktTitles(ctx context.Context, userID int64) ([]TraktTitle, error) {
	return s.traktTitles(ctx, userID, "")
}

// TraktTitle is one item as TraktTitles lists it, or ErrNotFound when it
// can't be matched on Trakt or isn't for this person.
func (s *Store) TraktTitle(ctx context.Context, userID, itemID int64) (TraktTitle, error) {
	itemID, err := s.primaryID(ctx, itemID)
	if err != nil {
		return TraktTitle{}, err
	}
	out, err := s.traktTitles(ctx, userID, " AND i.id = ?", itemID)
	if err == nil && len(out) == 0 {
		err = ErrNotFound
	}
	if err != nil {
		return TraktTitle{}, err
	}
	return out[0], nil
}

func (s *Store) traktTitles(ctx context.Context, userID int64, and string, args ...any) ([]TraktTitle, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT i.id, i.kind, i.tmdb_id, pa.tmdb_id, gp.tmdb_id, i.index_number, pa.index_number, i.tmdb_season, i.tmdb_episode,
			COALESCE(p.played, 0), COALESCE(p.position_ms, 0), COALESCE(p.updated_at, 0),
			COALESCE(r.rating, 0), COALESCE(r.rated_at, 0), COALESCE(w.added_at, 0)
		FROM (SELECT CAST(? AS BIGINT) AS id) me CROSS JOIN items i
		LEFT JOIN items pa ON pa.id = i.parent_id
		LEFT JOIN items gp ON gp.id = pa.parent_id
		LEFT JOIN progress p ON p.item_id = i.id AND p.user_id = me.id
		LEFT JOIN ratings r ON r.item_id = i.id AND r.user_id = me.id
		LEFT JOIN watchlist w ON w.item_id = i.id AND w.user_id = me.id
		WHERE i.kind IN ('movie', 'show', 'season', 'episode') AND i.version_of IS NULL AND i.file_part_of IS NULL`+visibleToMe+and,
		append([]any{userID}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TraktTitle
	for rows.Next() {
		var t TraktTitle
		var tmdb, parentTMDB, grandTMDB, idx, parentIdx, tmdbSeason, tmdbEpisode sql.NullInt64
		var played int
		var listedMs int64
		if err := rows.Scan(&t.ID, &t.Kind, &tmdb, &parentTMDB, &grandTMDB, &idx, &parentIdx, &tmdbSeason, &tmdbEpisode,
			&played, &t.PositionMs, &t.ProgressAt, &t.Rating, &t.RatedAt, &listedMs); err != nil {
			return nil, err
		}
		t.Played, t.Listed, t.ListedAt = played != 0, listedMs > 0, listedMs/1000
		switch t.Kind {
		case "movie", "show":
			if tmdb.Valid && tmdb.Int64 > 0 {
				t.Key = TraktKey(t.Kind, tmdb.Int64, 0, 0)
			}
		case "season":
			if parentTMDB.Valid && parentTMDB.Int64 > 0 && idx.Valid {
				t.Key = TraktKey(t.Kind, parentTMDB.Int64, int(idx.Int64), 0)
			}
		case "episode":
			season, episode := parentIdx, idx
			if tmdbSeason.Valid && tmdbEpisode.Valid {
				season, episode = tmdbSeason, tmdbEpisode
			}
			if grandTMDB.Valid && grandTMDB.Int64 > 0 && season.Valid && episode.Valid {
				t.Key = TraktKey(t.Kind, grandTMDB.Int64, int(season.Int64), int(episode.Int64))
			}
		}
		if t.Key != "" {
			out = append(out, t)
		}
	}
	return out, rows.Err()
}
