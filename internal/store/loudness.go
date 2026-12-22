package store

import (
	"context"
	"database/sql"
	"errors"
)

// Loudness: how loud each video's sound is, measured in the background
// (internal/loudness) so Volume boost's Auto brings quiet titles up and
// leaves loud ones alone. file_key is MediaKey for the meter's version and
// the file's size and mtime, so a replaced file is measured again.

// LoudnessFile is a video the meter may measure.
type LoudnessFile struct {
	ID         int64
	Title      string
	Path       string
	Size       int64
	Mtime      int64
	DurationMs int64
	// MediaInfo is the media analysis' JSON (see probe.MediaInfo), which
	// says which sound track plays by default; "" before it's analyzed.
	MediaInfo string
	Key       string // file_key as stored, "" when never measured
}

const loudnessVideos = "i.kind IN ('movie', 'episode') AND i.path IS NOT NULL AND COALESCE(i.video_codec, '') <> ''"

// LoudnessFiles lists videos with ids above afterID, in id order, with the
// key they were last measured at.
func (s *Store) LoudnessFiles(ctx context.Context, afterID int64, limit int) ([]LoudnessFile, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT i.id, i.title, i.path, COALESCE(i.size, 0), COALESCE(i.mtime, 0), COALESCE(i.duration_ms, 0),
			COALESCE(i.media_info, ''), COALESCE(l.file_key, '')
		FROM items i LEFT JOIN loudness l ON l.item_id = i.id
		WHERE `+loudnessVideos+` AND i.id > ? ORDER BY i.id LIMIT ?`, afterID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LoudnessFile
	for rows.Next() {
		var f LoudnessFile
		if err := rows.Scan(&f.ID, &f.Title, &f.Path, &f.Size, &f.Mtime, &f.DurationMs, &f.MediaInfo, &f.Key); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// SetLoudness records how loud a video is, in LUFS; nil says its sound
// couldn't be measured, so it isn't tried again until the file changes.
func (s *Store) SetLoudness(ctx context.Context, itemID int64, lufs *float64, key string) error {
	var v any
	if lufs != nil {
		v = *lufs
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO loudness (item_id, file_key, lufs, measured_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (item_id) DO UPDATE SET file_key = excluded.file_key, lufs = excluded.lufs, measured_at = excluded.measured_at`,
		itemID, key, v, now())
	return err
}

// ItemLoudness returns how loud a video is, measured from the file as it
// is now by this version of the meter. ok is false when it isn't known.
func (s *Store) ItemLoudness(ctx context.Context, itemID int64, version int) (lufs float64, ok bool, err error) {
	var key string
	var v sql.NullFloat64
	var size, mtime int64
	err = s.db.QueryRowContext(ctx, `
		SELECT l.file_key, l.lufs, COALESCE(i.size, 0), COALESCE(i.mtime, 0)
		FROM loudness l JOIN items i ON i.id = l.item_id WHERE l.item_id = ?`, itemID).
		Scan(&key, &v, &size, &mtime)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil || key != MediaKey(version, size, mtime) || !v.Valid {
		return 0, false, err
	}
	return v.Float64, true, nil
}
