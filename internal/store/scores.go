package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// Scores are what critics and audiences gave a movie or show on the sites
// people know them from. They're looked up by IMDb id (see
// metadata.FetchScores); a site with no score is left out.
type Scores struct {
	// IMDb is the IMDb user rating out of 10, such as 8.8, from IMDbVotes votes.
	IMDb      float64 `json:"imdb,omitempty"`
	IMDbVotes int64   `json:"imdbVotes,omitempty"`
	// RottenTomatoes is the Tomatometer: the percentage of critics' reviews
	// that are positive.
	RottenTomatoes *int `json:"rottenTomatoes,omitempty"`
	// Metacritic is the Metascore, a weighted average of critics' reviews
	// out of 100.
	Metacritic *int `json:"metacritic,omitempty"`
}

// Empty says there's no score at all.
func (s Scores) Empty() bool {
	return s.IMDb == 0 && s.RottenTomatoes == nil && s.Metacritic == nil
}

// ScoreTitle is a movie or show to look scores up for.
type ScoreTitle struct {
	ID       int64
	Title    string
	IMDbID   string
	Released string // YYYY-MM-DD, or ""
	LookedAt int64  // Unix seconds; 0 when never looked up
	// Same is the IMDb id the last lookup used; a title matched again to
	// another film is looked up again at once.
	Same string
}

// ScoreTitles lists a library's movies and shows that have an IMDb id, with
// when their scores were last looked up. The caller decides which are due.
func (s *Store) ScoreTitles(ctx context.Context, libraryID int64) ([]ScoreTitle, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT i.id, i.title, i.details, COALESCE(sc.imdb_id, ''), COALESCE(sc.looked_at, 0)
		FROM items i LEFT JOIN item_scores sc ON sc.item_id = i.id
		WHERE i.library_id = ? AND i.kind IN ('movie', 'show') AND i.details IS NOT NULL
			AND i.version_of IS NULL AND i.file_part_of IS NULL
		ORDER BY i.id`, libraryID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ScoreTitle
	for rows.Next() {
		var t ScoreTitle
		var js sql.NullString
		if err := rows.Scan(&t.ID, &t.Title, &js, &t.Same, &t.LookedAt); err != nil {
			return nil, err
		}
		var d Details
		if js.String == "" || json.Unmarshal([]byte(js.String), &d) != nil || d.IMDbID == "" {
			continue
		}
		t.IMDbID, t.Released = d.IMDbID, d.ReleaseDate
		out = append(out, t)
	}
	return out, rows.Err()
}

// SetScores records a title's scores, looked up by imdbID now; empty
// scores record that the sites had none.
func (s *Store) SetScores(ctx context.Context, itemID int64, imdbID string, sc Scores) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO item_scores (item_id, imdb_id, imdb_rating, imdb_votes, rotten_tomatoes, metacritic, looked_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (item_id) DO UPDATE SET imdb_id = excluded.imdb_id, imdb_rating = excluded.imdb_rating,
			imdb_votes = excluded.imdb_votes, rotten_tomatoes = excluded.rotten_tomatoes,
			metacritic = excluded.metacritic, looked_at = excluded.looked_at`,
		itemID, imdbID, nullInt(int(sc.IMDb*10+0.5)), nullInt64(sc.IMDbVotes), orNull(sc.RottenTomatoes), orNull(sc.Metacritic), now())
	return err
}

// ItemScores returns a title's scores, or nil when none are known.
func (s *Store) ItemScores(ctx context.Context, itemID int64) (*Scores, error) {
	var imdb, votes, rt, mc sql.NullInt64
	err := s.db.QueryRowContext(ctx,
		"SELECT imdb_rating, imdb_votes, rotten_tomatoes, metacritic FROM item_scores WHERE item_id = ?", itemID).
		Scan(&imdb, &votes, &rt, &mc)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	sc := Scores{IMDb: float64(imdb.Int64) / 10, IMDbVotes: votes.Int64}
	if rt.Valid {
		n := int(rt.Int64)
		sc.RottenTomatoes = &n
	}
	if mc.Valid {
		n := int(mc.Int64)
		sc.Metacritic = &n
	}
	if sc.Empty() {
		return nil, nil
	}
	return &sc, nil
}

// orNull is n, or NULL for nil.
func orNull(n *int) any {
	if n == nil {
		return nil
	}
	return *n
}
