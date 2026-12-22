package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/yeixio/matinee/internal/probe"
)

// Item is anything browsable: a playable file or a container of other items.
type Item struct {
	ID          int64    `json:"id"`
	LibraryID   int64    `json:"libraryId"`
	ParentID    *int64   `json:"parentId,omitempty"`
	Kind        string   `json:"kind"`
	Title       string   `json:"title"`
	Year        *int     `json:"year,omitempty"`
	IndexNumber *int     `json:"index,omitempty"`
	DiscNumber  *int     `json:"disc,omitempty"`
	DurationMs  *int64   `json:"durationMs,omitempty"`
	Container   string   `json:"container,omitempty"`
	VideoCodec  string   `json:"videoCodec,omitempty"`
	AudioCodec  string   `json:"audioCodec,omitempty"`
	Width       *int     `json:"width,omitempty"`
	Height      *int     `json:"height,omitempty"`
	AddedAt     int64    `json:"addedAt"`
	Playable    bool     `json:"playable"`
	ChildCount  int      `json:"childCount,omitempty"`
	PositionMs  int64    `json:"positionMs,omitempty"`
	Played      bool     `json:"played,omitempty"`
	Overview    string   `json:"overview,omitempty"`
	Rating      *float64 `json:"rating,omitempty"`
	// MyRating is the person's own rating, 1 to 10 (half stars out of
	// five); nil when they haven't rated it.
	MyRating  *int `json:"myRating,omitempty"`
	HasPoster bool `json:"hasPoster"`
	// PosterTag changes with a cover an admin picked, for clients to add
	// to the image URL as ?v= so they don't show the old one from a cache.
	PosterTag   string `json:"posterTag,omitempty"`
	HasBackdrop bool   `json:"hasBackdrop"`
	// For episodes: the show's title and season number, for cards outside the show's pages.
	ShowTitle   string `json:"showTitle,omitempty"`
	SeasonIndex *int   `json:"seasonIndex,omitempty"`
	showID      int64
	// For albums and tracks: who made it, and for tracks the album it's
	// on (the album's id is ParentID), so a player can say what's playing.
	// A track on a soundtrack or compilation names its own artist, with
	// that artist's id only when the library has a page for them. The
	// scanner sets Artist on a track only when it isn't the album's.
	Artist   string `json:"artist,omitempty"`
	ArtistID *int64 `json:"artistId,omitempty"`
	Album    string `json:"album,omitempty"`
	// RecordLabel is the label an album, or a song's album, came out on.
	RecordLabel string `json:"recordLabel,omitempty"`
	// VersionOf is the item a file is another version of: the same movie
	// or episode in another file, such as a 4K copy or an extended cut.
	// Lists show only that item, and watched marks, places to resume from,
	// ratings and watch lists are kept on it for every version. See
	// GroupVersions.
	VersionOf *int64 `json:"versionOf,omitempty"`
	// Edition is the cut a version's file name names, such as "Director's Cut".
	Edition string `json:"edition,omitempty"`
	// Parts are the files of a movie that comes in parts (CD1, CD2), in
	// order, the movie's own first; absent for a movie in one file. See
	// GroupParts.
	Parts []FilePart `json:"parts,omitempty"`
	// LockedFields are the details an admin edited by hand, which no
	// lookup changes; LocalFields the ones an .nfo file next to it set.
	LockedFields []string `json:"lockedFields,omitempty"`
	LocalFields  []string `json:"localFields,omitempty"`
	// For books and their parts: who wrote it, and for a part the book's
	// title (the book's id is ParentID). Books also name their narrators
	// and their place in a series, such as 2 or 2.5.
	Author      string   `json:"author,omitempty"`
	AuthorID    *int64   `json:"authorId,omitempty"`
	Book        string   `json:"book,omitempty"`
	Narrators   []string `json:"narrators,omitempty"`
	Series      string   `json:"series,omitempty"`
	SeriesIndex *float64 `json:"seriesIndex,omitempty"`
	// For podcasts and their episodes: who makes the show, and for an
	// episode the show's title (the show's id is ParentID) and the day it
	// came out, as 2006-01-02.
	Podcast     string `json:"podcast,omitempty"`
	Released    string `json:"released,omitempty"`
	OnWatchList bool   `json:"onWatchList,omitempty"`
	// Genres of a movie or show, from its online match.
	Genres []string `json:"genres,omitempty"`
	// MediaTags sums up what the background analysis found, such as 4k,
	// hdr, dolby-vision, atmos or 5.1 (see probe.MediaInfo.Tags). Shows get
	// every tag any of their episodes has. Empty until analyzed.
	MediaTags []string `json:"mediaTags,omitempty"`
	// Gapless says an album's songs play straight into each other, with no
	// gap between them, as on a DJ mix or a live album; tracks say it of
	// their album. Players then play the album's songs as one continuous
	// stream (see Server.startGapless). GaplessChoice is the household's
	// own choice for an album, nil when Matinee decides; GaplessFound says
	// Matinee found the songs run into each other (see internal/gapless).
	Gapless       bool  `json:"gapless,omitempty"`
	GaplessChoice *bool `json:"gaplessChoice,omitempty"`
	GaplessFound  bool  `json:"gaplessFound,omitempty"`

	Poster   string `json:"-"`
	Backdrop string `json:"-"`
	TMDBID   *int64 `json:"-"`
	MetaAt   int64  `json:"-"` // 0 until online metadata was looked up
	// Pending is true while an online lookup for the item is still to come.
	Pending bool   `json:"pending,omitempty"`
	Path    string `json:"-"`
	Size    int64  `json:"-"`
	Mtime   int64  `json:"-"`
	// SubtitleStreams is the probed embedded subtitle streams as JSON, only
	// set when upserting a file. See Store.SubtitleStreams.
	SubtitleStreams string `json:"-"`
	// Chapters are a file's own marked chapters, only set when upserting a
	// file. See Store.Book.
	Chapters []probe.Chapter `json:"-"`

	// Facts are labelled lines a plugin found for an item of a kind it
	// adds, such as Manufacturer: Namco, shown on its page.
	Facts []Fact `json:"facts,omitempty"`
	// PluginData is what a plugin keeps with an item of a kind it adds, as
	// JSON, for the plugin's player.
	PluginData json.RawMessage `json:"pluginData,omitempty"`
	// Absolute is an episode's number counted from the show's first, when
	// its file is named that way, only set when upserting a file;
	// AbsoluteCompact says it might be a season and episode run together,
	// as 104. See absolute.go.
	Absolute        *int `json:"-"`
	AbsoluteCompact bool `json:"-"`
	// Details are applied with ApplyMetadata after a scan files the item,
	// when the library kind already knows them (a plugin's kinds can).
	Details *Metadata `json:"-"`
}

// Fact is one labelled line about an item.
type Fact struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// FactPlatform labels the system a game is for, such as Super Nintendo
// (gamelib.FactSystem); games are filtered by it.
const FactPlatform = "system"

// itemCols selects an item plus the given user's progress and whether it's
// on their watch list. The user id is the first bind argument.
const itemCols = `
	i.id, i.library_id, i.parent_id, i.kind, i.title, i.year, i.index_number, i.disc_number,
	i.duration_ms, COALESCE(i.container, ''), COALESCE(i.video_codec, ''), COALESCE(i.audio_codec, ''),
	i.width, i.height, i.added_at, COALESCE(i.path, ''), COALESCE(i.size, 0), COALESCE(i.mtime, 0),
	(SELECT COUNT(*) FROM items c WHERE c.parent_id = i.id AND c.version_of IS NULL),
	COALESCE(p.position_ms, 0), COALESCE(p.played, 0),
	COALESCE(i.overview, ''), i.rating, COALESCE(i.poster, ''), COALESCE(i.backdrop, ''), i.tmdb_id, COALESCE(i.meta_at, 0),
	CASE WHEN i.kind = 'episode' THEN (SELECT COALESCE(sh.title, '') FROM items se JOIN items sh ON sh.id = se.parent_id WHERE se.id = i.parent_id) ELSE '' END,
	CASE WHEN i.kind = 'episode' THEN (SELECT se.index_number FROM items se WHERE se.id = i.parent_id) END,
	EXISTS (SELECT 1 FROM watchlist wl WHERE wl.user_id = me.id AND wl.item_id = COALESCE(i.version_of, i.id)),
	COALESCE(i.media_tags, ''),
	COALESCE(i.genres, ''),
	CASE WHEN i.kind = 'episode' THEN (SELECT se.parent_id FROM items se WHERE se.id = i.parent_id) END,
	COALESCE(i.facts, ''), COALESCE(i.plugin_data, ''),
	CASE WHEN i.kind = 'podcast' THEN (SELECT pc.author FROM podcasts pc WHERE pc.item_id = i.id)
		WHEN i.kind = 'podcastEpisode' THEN (SELECT pc.author FROM podcasts pc WHERE pc.item_id = i.parent_id)
		WHEN i.kind IN ('album', 'book') THEN (SELECT ar.title FROM items ar WHERE ar.id = i.parent_id)
		WHEN i.track_artist IS NOT NULL THEN i.track_artist
		WHEN i.kind IN ('track', 'part') THEN (SELECT ar.title FROM items al JOIN items ar ON ar.id = al.parent_id WHERE al.id = i.parent_id) END,
	CASE WHEN i.kind IN ('album', 'book') THEN i.parent_id
		WHEN i.track_artist IS NOT NULL THEN (SELECT MIN(ar.id) FROM items ar
			WHERE ar.library_id = i.library_id AND ar.kind = 'artist' AND ar.parent_id IS NULL AND ar.title = i.track_artist)
		WHEN i.kind IN ('track', 'part') THEN (SELECT al.parent_id FROM items al WHERE al.id = i.parent_id) END,
	CASE WHEN i.kind IN ('track', 'part', 'podcastEpisode') THEN (SELECT al.title FROM items al WHERE al.id = i.parent_id) END,
	COALESCE(i.narrators, ''), COALESCE(i.series, ''), i.series_index,
	CASE WHEN i.kind = 'podcastEpisode' THEN COALESCE(i.released, '') ELSE '' END,
	(SELECT r.rating FROM ratings r WHERE r.user_id = me.id AND r.item_id = COALESCE(i.version_of, i.id)),
	CASE WHEN i.kind = 'album' THEN COALESCE(i.gapless, i.gapless_found, 0)
		WHEN i.kind = 'track' THEN (SELECT COALESCE(al.gapless, al.gapless_found, 0) FROM items al WHERE al.id = i.parent_id) ELSE 0 END,
	CASE WHEN i.kind = 'album' THEN i.gapless END,
	CASE WHEN i.kind = 'album' THEN COALESCE(i.gapless_found, 0) ELSE 0 END,
	CASE WHEN i.kind = 'album' THEN COALESCE(i.label, '')
		WHEN i.kind = 'track' THEN (SELECT COALESCE(al.label, '') FROM items al WHERE al.id = i.parent_id) ELSE '' END,
	i.version_of, COALESCE(i.edition, ''), COALESCE(i.locked_fields, ''), COALESCE(i.nfo_fields, '')`

const itemFrom = ` FROM (SELECT CAST(? AS BIGINT) AS id) me CROSS JOIN items i LEFT JOIN progress p ON p.item_id = COALESCE(i.version_of, i.id) AND p.user_id = me.id`

type scanner interface{ Scan(...any) error }

func scanItem(r scanner) (Item, error) {
	var it Item
	var parent sql.NullInt64
	var year, idx, disc, w, h sql.NullInt64
	var dur, tmdb sql.NullInt64
	var rating sql.NullFloat64
	var seasonIdx sql.NullInt64
	var showTitle sql.NullString
	var showID sql.NullInt64
	var tags, genres, facts, data string
	var artist, album sql.NullString
	var artistID sql.NullInt64
	var narrators string
	var seriesIdx sql.NullFloat64
	var mine sql.NullInt64
	var gaplessChoice sql.NullInt64
	var versionOf sql.NullInt64
	var locked, local string
	err := r.Scan(&it.ID, &it.LibraryID, &parent, &it.Kind, &it.Title, &year, &idx, &disc,
		&dur, &it.Container, &it.VideoCodec, &it.AudioCodec, &w, &h, &it.AddedAt, &it.Path, &it.Size, &it.Mtime,
		&it.ChildCount, &it.PositionMs, &it.Played,
		&it.Overview, &rating, &it.Poster, &it.Backdrop, &tmdb, &it.MetaAt,
		&showTitle, &seasonIdx, &it.OnWatchList, &tags, &genres, &showID, &facts, &data,
		&artist, &artistID, &album, &narrators, &it.Series, &seriesIdx, &it.Released, &mine,
		&it.Gapless, &gaplessChoice, &it.GaplessFound, &it.RecordLabel, &versionOf, &it.Edition, &locked, &local)
	if err != nil {
		return it, err
	}
	if locked != "" {
		it.LockedFields = strings.Split(locked, ",")
	}
	if local != "" {
		it.LocalFields = strings.Split(local, ",")
	}
	if parent.Valid {
		it.ParentID = &parent.Int64
	}
	it.Year, it.IndexNumber, it.DiscNumber = intPtr(year), intPtr(idx), intPtr(disc)
	it.Width, it.Height = intPtr(w), intPtr(h)
	if dur.Valid {
		it.DurationMs = &dur.Int64
	}
	if rating.Valid {
		it.Rating = &rating.Float64
	}
	it.MyRating = intPtr(mine)
	if gaplessChoice.Valid {
		on := gaplessChoice.Int64 != 0
		it.GaplessChoice = &on
	}
	if tmdb.Valid {
		it.TMDBID = &tmdb.Int64
	}
	if versionOf.Valid {
		it.VersionOf = &versionOf.Int64
	}
	it.ShowTitle, it.SeasonIndex, it.showID = showTitle.String, intPtr(seasonIdx), showID.Int64
	switch it.Kind {
	case "podcast", "podcastEpisode":
		it.Author, it.Podcast = artist.String, album.String
	case "book", "part":
		it.Author, it.Book = artist.String, album.String
		if artistID.Valid {
			it.AuthorID = &artistID.Int64
		}
	default:
		it.Artist, it.Album = artist.String, album.String
		if artistID.Valid {
			it.ArtistID = &artistID.Int64
		}
	}
	it.Narrators = decodeGenres(narrators)
	if seriesIdx.Valid {
		it.SeriesIndex = &seriesIdx.Float64
	}
	it.Genres = decodeGenres(genres)
	// A radio station plays from its stream, not a file (see stations.go).
	it.Playable = it.Path != "" || it.Kind == "station"
	it.MediaTags = splitTags(tags)
	it.HasPoster, it.HasBackdrop = it.Poster != "", it.Backdrop != ""
	it.PosterTag = chosenTag(it.Poster)
	if facts != "" {
		json.Unmarshal([]byte(facts), &it.Facts)
	}
	if data != "" {
		it.PluginData = json.RawMessage(data)
	}
	return it, nil
}

func intPtr(n sql.NullInt64) *int {
	if !n.Valid {
		return nil
	}
	v := int(n.Int64)
	return &v
}

func (s *Store) queryItems(ctx context.Context, where, order string, args ...any) ([]Item, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+itemCols+itemFrom+" WHERE ("+where+") AND i.version_of IS NULL AND i.file_part_of IS NULL"+visibleToMe+" ORDER BY "+order, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Item{}
	for rows.Next() {
		it, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		s.markPending(&it)
		out = append(out, it)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Done with the rows before asking for translations: SQLite in tests has one connection.
	rows.Close()
	if err := s.fillParts(ctx, out); err != nil {
		return nil, err
	}
	return out, s.localize(ctx, out)
}

// Item returns one item with the user's progress, or ErrNotFound when it's
// not for them (see visibleToMe). User 0 sees everything.
func (s *Store) Item(ctx context.Context, userID, id int64) (Item, error) {
	it, err := scanItem(s.db.QueryRowContext(ctx, "SELECT "+itemCols+itemFrom+" WHERE i.id = ?"+visibleToMe, userID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return it, ErrNotFound
	}
	if err != nil {
		return it, err
	}
	s.markPending(&it)
	one := []Item{it}
	if err := s.fillParts(ctx, one); err != nil {
		return it, err
	}
	err = s.localize(ctx, one)
	return one[0], err
}

// SetMetadataKinds says which item kinds an online provider looks up, so
// those items can show as pending until their lookup is done.
func (s *Store) SetMetadataKinds(kinds ...string) {
	m := map[string]bool{}
	for _, k := range kinds {
		m[k] = true
	}
	s.metaKinds.Store(&m)
}

func (s *Store) markPending(it *Item) {
	if m := s.metaKinds.Load(); m != nil && it.MetaAt == 0 {
		it.Pending = (*m)[it.Kind]
	}
}

// TopLevel lists a library's root items: movies, shows or artists.
func (s *Store) TopLevel(ctx context.Context, userID, libraryID int64) ([]Item, error) {
	items, err := s.queryItems(ctx, "i.library_id = ? AND i.parent_id IS NULL AND i.kind <> 'station'", "i.sort_title", userID, libraryID)
	if err != nil {
		return nil, err
	}
	return items, s.fillContainerTags(ctx, items)
}

// Children lists seasons of a show, episodes of a season, albums of an
// artist, tracks of an album, books of an author, parts of a book or
// episodes of a podcast.
func (s *Store) Children(ctx context.Context, userID, parentID int64) ([]Item, error) {
	// An author's books go series by series, each in reading order.
	// A podcast's episodes go newest first.
	items, err := s.queryItems(ctx, "i.parent_id = ?",
		"COALESCE((SELECT -pe.published FROM podcast_episodes pe WHERE pe.item_id = i.id), 0), COALESCE(i.disc_number, 0), COALESCE(i.index_number, 0), COALESCE(i.series, ''), COALESCE(i.series_index, 0), i.sort_title", userID, parentID)
	if err != nil {
		return nil, err
	}
	return items, s.fillContainerTags(ctx, items)
}

// Tracks lists every track under an artist or album, in order: albums
// oldest first, then by disc and track. For a track, it's its album's.
func (s *Store) Tracks(ctx context.Context, userID, id int64) ([]Item, error) {
	return s.queryItems(ctx, `i.kind = 'track' AND (i.parent_id = ? OR i.parent_id IN (SELECT a.id FROM items a WHERE a.parent_id = ?)
		OR i.parent_id = (SELECT t.parent_id FROM items t WHERE t.id = ? AND t.kind = 'track'))`,
		`(SELECT COALESCE(al.year, 0) FROM items al WHERE al.id = i.parent_id), (SELECT al.sort_title FROM items al WHERE al.id = i.parent_id),
		i.parent_id, COALESCE(i.disc_number, 0), COALESCE(i.index_number, 0), i.sort_title`,
		userID, id, id, id)
}

// Search matches titles by word prefix, e.g. "star wa" finds "Star Wars",
// and the movies and shows of cast members matched the same way, e.g.
// "keanu" finds what Keanu Reeves is in. Titles named like the search
// come first.
func (s *Store) Search(ctx context.Context, userID int64, q string, limit int) ([]Item, error) {
	words := searchWords(q)
	if len(words) == 0 {
		return []Item{}, nil
	}
	// Titles also match in the language people see them in, word by word.
	translated, targs := "FALSE", []any{}
	if lang := translating(ctx); lang != "" {
		var like []string
		for _, w := range words {
			like = append(like, `t.search LIKE ? ESCAPE '\'`)
			targs = append(targs, "%"+likeEscape(w)+"%")
		}
		translated = "i.id IN (SELECT t.item_id FROM item_translations t WHERE t.language = ? AND " + strings.Join(like, " AND ") + ")"
		targs = append([]any{lang}, targs...)
	}
	named := "(i.id IN (SELECT rowid FROM items_fts WHERE items_fts MATCH ?) OR " + translated + ")"
	match := `"` + strings.Join(words, `"* "`) + `"*`
	if s.db.dialect == postgres {
		named = "(to_tsvector('simple', i.title) @@ to_tsquery('simple', ?) OR " + translated + ")"
		match = strings.Join(words, ":* & ") + ":*"
	}
	nargs := append([]any{match}, targs...)
	// A season's cast counts toward its show.
	names, pargs := personNamed("pe.name", words)
	cast := `i.id IN (SELECT CASE WHEN ci.kind = 'season' THEN ci.parent_id ELSE ci.id END
		FROM credits c JOIN people pe ON pe.id = c.person_id JOIN items ci ON ci.id = c.item_id
		WHERE c.kind = 'cast' AND ` + names + `)`
	where := "(" + named + " OR " + cast + ") AND i.kind NOT IN ('season', 'part', 'podcastEpisode')"
	order := "CASE WHEN " + named + " THEN 0 ELSE 1 END, i.sort_title LIMIT ?"
	args := append([]any{userID}, nargs...)
	args = append(args, pargs...)
	args = append(args, nargs...)
	return s.queryItems(ctx, where, order, append(args, limit)...)
}

// searchWords are a search's words, lowercase: letters and digits only, so
// user input can't change the query syntax.
func searchWords(q string) []string {
	return strings.FieldsFunc(strings.ToLower(q), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// personNamed matches a name column whose words start with each of words,
// as FilterPeople does: "tom ha" matches Tom Hanks.
func personNamed(col string, words []string) (string, []any) {
	var conds []string
	var args []any
	for _, w := range words {
		conds = append(conds, `(LOWER(`+col+`) LIKE ? ESCAPE '\' OR LOWER(`+col+`) LIKE ? ESCAPE '\')`)
		args = append(args, likeEscape(w)+"%", "% "+likeEscape(w)+"%")
	}
	return strings.Join(conds, " AND "), args
}

// SearchPeople finds cast members of titles the user may see by name, as
// Search does, in the most titles first. Guest parts count toward their
// show.
func (s *Store) SearchPeople(ctx context.Context, userID int64, q string, limit int) ([]FilterPerson, error) {
	words := searchWords(q)
	out := []FilterPerson{}
	if len(words) == 0 {
		return out, nil
	}
	names, args := personNamed("pe.name", words)
	rows, err := s.db.QueryContext(ctx, `
		SELECT pe.id, pe.name, pe.photo IS NOT NULL AND pe.photo <> '', COUNT(DISTINCT COALESCE(sh.id, se.id, i.id)) AS n
		FROM (SELECT CAST(? AS BIGINT) AS id) me
		CROSS JOIN credits c
		JOIN people pe ON pe.id = c.person_id
		JOIN items i ON i.id = c.item_id
		LEFT JOIN items se ON se.id = i.parent_id
		LEFT JOIN items sh ON sh.id = se.parent_id
		WHERE c.kind IN ('cast', 'guest') AND `+names+visibleToMe+`
		GROUP BY pe.id, pe.name, pe.photo
		ORDER BY n DESC, pe.name LIMIT ?`, append(append([]any{userID}, args...), limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p FilterPerson
		var photo sql.NullBool
		if err := rows.Scan(&p.ID, &p.Name, &photo, &p.Count); err != nil {
			return nil, err
		}
		p.HasPhoto = photo.Bool
		out = append(out, p)
	}
	return out, rows.Err()
}

// RecentlyAdded lists the newest movies, albums, books and shows. A show counts as
// new when an episode is, so a fresh season doesn't fill the row with episodes.
// With hideWatched, movies the user has watched are left out, and so are shows
// with no newly added episode they haven't seen (see unseenRecent).
func (s *Store) RecentlyAdded(ctx context.Context, userID int64, limit int, hideWatched bool) ([]Item, error) {
	where := "i.kind IN ('movie', 'show', 'album', 'book')"
	if hideWatched {
		where += unseenRecent
	}
	return s.queryItems(ctx, where, `
		CASE WHEN i.kind = 'show' THEN (
			SELECT MAX(e.added_at) FROM items se JOIN items e ON e.parent_id = se.id WHERE se.parent_id = i.id
		) ELSE i.added_at END DESC, i.id DESC LIMIT ?`, userID, limit)
}

// unseenRecent leaves watched titles out of Recently added: a movie the
// user has watched, and a show whose newly added episodes (those that came
// within two weeks of its newest, so a season that arrived over a few days
// is new as a whole) they've all watched. Albums, books
// and podcasts are left alone.
const unseenRecent = ` AND NOT (i.kind = 'movie' AND COALESCE(p.played, 0) = 1)
	AND NOT (i.kind = 'show' AND NOT EXISTS (
		SELECT 1 FROM items ns JOIN items ne ON ne.parent_id = ns.id
		LEFT JOIN progress np ON np.item_id = ne.id AND np.user_id = me.id
		WHERE ns.parent_id = i.id AND ne.kind = 'episode' AND ne.version_of IS NULL AND ne.file_part_of IS NULL
			AND COALESCE(np.played, 0) = 0
			AND ne.added_at >= (SELECT MAX(le.added_at) FROM items ls JOIN items le ON le.parent_id = ls.id WHERE ls.parent_id = i.id) - 1209600))`

// RecentlyAddedKinds are the kinds Home splits Recently added into, in the
// order its rows come: movies, TV shows, albums, audiobooks and podcasts.
var RecentlyAddedKinds = []string{"movie", "show", "album", "book", "podcast"}

// RecentlyAddedOf lists the newest titles of one kind (see
// RecentlyAddedKinds). Shows count as new when an episode is, as in
// RecentlyAdded, and hideWatched leaves out what the user has watched the
// same way.
func (s *Store) RecentlyAddedOf(ctx context.Context, userID int64, kind string, limit int, hideWatched bool) ([]Item, error) {
	if !slices.Contains(RecentlyAddedKinds, kind) {
		return nil, ErrNotFound
	}
	where := "i.kind = ?"
	if hideWatched {
		where += unseenRecent
	}
	order := "i.added_at DESC, i.id DESC LIMIT ?"
	if kind == "show" {
		order = `(SELECT MAX(e.added_at) FROM items se JOIN items e ON e.parent_id = se.id WHERE se.parent_id = i.id) DESC, i.id DESC LIMIT ?`
	}
	return s.queryItems(ctx, where, order, userID, kind, limit)
}

// ContinueWatching lists videos the user started but didn't finish, leaving
// out the ones they took off the row.
func (s *Store) ContinueWatching(ctx context.Context, userID int64, limit int) ([]Item, error) {
	return s.queryItems(ctx, "p.played = 0 AND p.position_ms > 0 AND p.hidden = 0 AND i.kind IN ('movie', 'episode')",
		"p.updated_at DESC LIMIT ?", userID, limit)
}

// HideFromContinueWatching takes an item off the user's Continue Watching
// row. Its place is kept, so its page still offers to resume, and playing it
// again brings it back.
func (s *Store) HideFromContinueWatching(ctx context.Context, userID, itemID int64) error {
	itemID, err := s.primaryID(ctx, itemID)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, "UPDATE progress SET hidden = 1, updated_at = ? WHERE user_id = ? AND item_id = ?",
		now(), userID, itemID)
	return err
}

// SetProgress saves where the user is in an item. Any progress brings an
// item back to Continue Watching.
func (s *Store) SetProgress(ctx context.Context, userID, itemID, positionMs int64, played bool) error {
	itemID, err := s.primaryID(ctx, itemID)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO progress (user_id, item_id, position_ms, played, updated_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (user_id, item_id) DO UPDATE SET
			position_ms = excluded.position_ms, played = excluded.played, updated_at = excluded.updated_at, hidden = 0`,
		userID, itemID, positionMs, b2i(played), now())
	return err
}

// ---- scanner support ----

// FileStat returns the stored size and mtime for a file path, or ErrNotFound.
func (s *Store) FileStat(ctx context.Context, path string) (id, size, mtime int64, err error) {
	err = s.db.QueryRowContext(ctx, "SELECT id, COALESCE(size, 0), COALESCE(mtime, 0) FROM items WHERE path = ?", path).
		Scan(&id, &size, &mtime)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return
}

// EnsureContainer finds or creates a show, season, artist or album and returns its id.
func (s *Store) EnsureContainer(ctx context.Context, libraryID int64, parentID *int64, kind, title string, index, year *int) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, `
		SELECT id FROM items
		WHERE path IS NULL AND library_id = ? AND kind = ? AND COALESCE(parent_id, 0) = COALESCE(?, 0)
		  AND title = ? AND COALESCE(index_number, -1) = COALESCE(?, -1)`,
		libraryID, kind, parentID, title, index).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	err = s.db.QueryRowContext(ctx, `
		INSERT INTO items (library_id, parent_id, kind, title, sort_title, year, index_number, added_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
		libraryID, parentID, kind, title, SortTitle(title), year, index, now()).Scan(&id)
	return id, err
}

// EnsureShow finds or creates a TV show by its title, keeping apart shows
// that share a name but not a year or a TMDB id, as "Doctor Who (1963)"
// and "Doctor Who (2005)" do. year and tmdbID are what the show's folder
// name says, 0 when it says nothing. A show whose year or id isn't known
// yet takes the first folder that names one.
func (s *Store) EnsureShow(ctx context.Context, libraryID int64, title string, year int, tmdbID int64) (int64, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, COALESCE(year, 0), COALESCE(tmdb_id, 0) FROM items
		WHERE path IS NULL AND library_id = ? AND kind = 'show' AND parent_id IS NULL
		  AND (title = ? OR tmdb_id = ?)
		ORDER BY id`, libraryID, title, nullInt64(tmdbID))
	if err != nil {
		return 0, err
	}
	type show struct {
		id, tmdb int64
		year     int
	}
	var found []show
	for rows.Next() {
		var c show
		if err := rows.Scan(&c.id, &c.year, &c.tmdb); err != nil {
			rows.Close()
			return 0, err
		}
		found = append(found, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	// Best: the same id; then the same year; then one not yet told apart.
	best, rank := int64(0), 0
	for _, c := range found {
		r := 0
		switch {
		case tmdbID != 0 && c.tmdb == tmdbID:
			r = 4
		case tmdbID != 0 && c.tmdb != 0:
			continue // another show of the same name
		case year != 0 && c.year == year:
			r = 3
		case year != 0 && c.year != 0:
			continue
		case year == 0 && tmdbID == 0:
			r = 2
		default:
			r = 1
		}
		if r > rank {
			best, rank = c.id, r
		}
	}
	if best != 0 {
		if year != 0 {
			if _, err := s.db.ExecContext(ctx, "UPDATE items SET year = ? WHERE id = ? AND year IS NULL", year, best); err != nil {
				return 0, err
			}
		}
		if tmdbID != 0 {
			// A show without a match takes the folder's id and is looked up
			// again by it, unless an admin cleared its match by hand.
			res, err := s.db.ExecContext(ctx, `UPDATE items SET tmdb_id = ?, meta_at = NULL
				WHERE id = ? AND tmdb_id IS NULL AND match_locked = 0`, tmdbID, best)
			if err != nil {
				return 0, err
			}
			if n, _ := res.RowsAffected(); n > 0 {
				// Its seasons and episodes found nothing without it; look again.
				if _, err := s.db.ExecContext(ctx, `UPDATE items SET meta_at = NULL WHERE tmdb_id IS NULL AND (parent_id = ?
					OR parent_id IN (SELECT id FROM items WHERE parent_id = ?))`, best, best); err != nil {
					return 0, err
				}
			}
		}
		return best, nil
	}
	var id int64
	err = s.db.QueryRowContext(ctx, `
		INSERT INTO items (library_id, kind, title, sort_title, year, tmdb_id, added_at)
		VALUES (?, 'show', ?, ?, ?, ?, ?) RETURNING id`,
		libraryID, title, SortTitle(title), nullInt(year), nullInt64(tmdbID), now()).Scan(&id)
	return id, err
}

// PruneEmpty deletes a library's shows, seasons, artists and albums left
// with nothing in them, such as a show whose episodes a scan filed under
// another show.
func (s *Store) PruneEmpty(ctx context.Context, libraryID int64) error {
	return pruneEmpty(ctx, s.db, libraryID)
}

// UpsertFile inserts or updates a playable item keyed by its path. The
// scanner only calls it for new or changed files, so an update drops what
// the background analysis knew about the old file.
func (s *Store) UpsertFile(ctx context.Context, it Item) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, `
		INSERT INTO items (library_id, parent_id, kind, title, sort_title, year, index_number, disc_number,
			path, size, mtime, duration_ms, container, video_codec, audio_codec, width, height, poster, backdrop, subtitle_streams,
			facts, plugin_data, chapters, track_artist, absolute_number, absolute_compact, added_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (path) DO UPDATE SET
			library_id = excluded.library_id, kind = excluded.kind,
			parent_id = CASE WHEN `+keptPlace+` THEN items.parent_id ELSE excluded.parent_id END,
			index_number = CASE WHEN `+keptPlace+` THEN items.index_number ELSE excluded.index_number END,
			tmdb_season = CASE WHEN `+keptPlace+` THEN items.tmdb_season END,
			tmdb_episode = CASE WHEN `+keptPlace+` THEN items.tmdb_episode END,
			placed_order = CASE WHEN `+keptPlace+` THEN items.placed_order ELSE '' END,
			absolute_number = excluded.absolute_number, absolute_compact = excluded.absolute_compact,
			title = CASE WHEN `+keptFromScan(FieldTitle)+` THEN items.title ELSE excluded.title END,
			sort_title = CASE WHEN `+keptFromScan(FieldTitle)+` THEN items.sort_title ELSE excluded.sort_title END,
			year = CASE WHEN `+keptFromScan(FieldYear)+` THEN items.year ELSE excluded.year END,
			disc_number = excluded.disc_number,
			size = excluded.size, mtime = excluded.mtime, duration_ms = excluded.duration_ms,
			container = excluded.container, video_codec = excluded.video_codec, audio_codec = excluded.audio_codec,
			width = excluded.width, height = excluded.height, subtitle_streams = excluded.subtitle_streams,
			facts = excluded.facts, plugin_data = excluded.plugin_data, chapters = excluded.chapters,
			track_artist = excluded.track_artist,
			media_info = NULL, media_tags = NULL, -- the file changed; analyzed again soon
			poster = CASE WHEN items.poster LIKE 'chosen:%' THEN items.poster ELSE COALESCE(excluded.poster, items.poster) END,
			backdrop = COALESCE(excluded.backdrop, items.backdrop)
		RETURNING id`,
		it.LibraryID, it.ParentID, it.Kind, it.Title, SortTitle(it.Title), it.Year, it.IndexNumber, it.DiscNumber,
		it.Path, it.Size, it.Mtime, it.DurationMs, nullStr(it.Container), nullStr(it.VideoCodec), nullStr(it.AudioCodec),
		it.Width, it.Height, nullStr(it.Poster), nullStr(it.Backdrop), nullStr(it.SubtitleStreams),
		nullJSON(it.Facts), nullStr(string(it.PluginData)), nullJSON(it.Chapters), trackArtist(it), it.Absolute, boolInt(it.AbsoluteCompact), now()).Scan(&id)
	return id, err
}

// FileUnder returns the path of one file under a show or season, so callers
// can find the folder it lives in. It returns "" when there's none.
func (s *Store) FileUnder(ctx context.Context, id int64) (string, error) {
	var p string
	err := s.db.QueryRowContext(ctx, `
		SELECT path FROM items
		WHERE path IS NOT NULL AND (parent_id = ? OR parent_id IN (SELECT id FROM items WHERE parent_id = ?))
		ORDER BY path LIMIT 1`, id, id).Scan(&p)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return p, err
}

// SubtitleStreams returns a file's embedded subtitle streams as stored by the
// scanner, as JSON. ok is false for files scanned before Matinee looked for them.
func (s *Store) SubtitleStreams(ctx context.Context, id int64) (streams string, ok bool, err error) {
	var v sql.NullString
	err = s.db.QueryRowContext(ctx, "SELECT subtitle_streams FROM items WHERE id = ?", id).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return v.String, v.Valid, err
}

// SetSubtitleStreams records a file's embedded subtitle streams as JSON.
func (s *Store) SetSubtitleStreams(ctx context.Context, id int64, streams string) error {
	_, err := s.db.ExecContext(ctx, "UPDATE items SET subtitle_streams = ? WHERE id = ?", streams, id)
	return err
}

// SetArt records artwork found on disk. Local art wins over anything fetched
// online, since a file next to the media is the user's own choice, and a
// cover an admin picked wins over both.
func (s *Store) SetArt(ctx context.Context, id int64, poster, backdrop string) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE items SET poster = CASE WHEN poster LIKE 'chosen:%' THEN poster ELSE COALESCE(?, poster) END,
			backdrop = COALESCE(?, backdrop) WHERE id = ?`,
		nullStr(poster), nullStr(backdrop), id)
	return err
}

// artRetry is how long an album or book without a cover waits before it
// is looked up online again.
const artRetry = 30 * 24 * time.Hour

// NeedsMetadata lists a library's items of the given kinds not yet looked
// up online, or albums and books without a cover looked up over artRetry ago, shows before seasons and episodes so those can use the show's
// match, and items without artwork before those looked up again.
func (s *Store) NeedsMetadata(ctx context.Context, libraryID int64, kinds []string) ([]Item, error) {
	if len(kinds) == 0 {
		return nil, nil
	}
	in := strings.TrimSuffix(strings.Repeat("?, ", len(kinds)), ", ")
	args := []any{0, libraryID}
	for _, k := range kinds {
		args = append(args, k)
	}
	// Albums and books still without a cover are looked up again now and
	// then, since the online databases keep growing.
	args = append(args, now()-int64(artRetry/time.Second))
	return s.queryItems(ctx, "i.library_id = ? AND i.kind IN ("+in+") AND (i.meta_at IS NULL OR i.poster IS NULL AND i.kind IN ('album', 'book') AND i.meta_at < ?)",
		"CASE i.kind WHEN 'show' THEN 0 WHEN 'season' THEN 1 ELSE 2 END, CASE WHEN i.poster IS NULL THEN 0 ELSE 1 END, i.id", args...)
}

// Metadata is what an online provider knows about an item.
type Metadata struct {
	TMDBID int64
	MBID   string // MusicBrainz id, for artists and albums
	// Title is only applied to episodes whose file names carry none, named
	// "Episode 4" or, for daily shows, "Mar 15, 2024".
	Title    string
	Overview string
	Year     int
	Rating   float64
	Poster   string // URL
	Backdrop string // URL
	// Genres of a movie or show; nil when the provider doesn't say.
	Genres []string
	// Facts are labelled lines from a plugin; nil keeps what the item has.
	Facts []Fact
}

// ApplyMetadata stores a provider match (nil for no match) without
// overwriting local artwork or the year from the file name. Artwork from
// an earlier lookup gives way to the new match's.
func (s *Store) ApplyMetadata(ctx context.Context, id int64, m *Metadata) error {
	if m == nil {
		_, err := s.db.ExecContext(ctx, "UPDATE items SET meta_at = ? WHERE id = ?", now(), id)
		return err
	}
	return applyMetadata(ctx, s.db, id, m)
}

func applyMetadata(ctx context.Context, e execer, id int64, m *Metadata) error {
	_, err := e.ExecContext(ctx, `
		UPDATE items SET
			tmdb_id = ?, mbid = ?,
			overview = CASE WHEN `+keptFromOnline(FieldOverview)+` THEN overview ELSE COALESCE(?, overview) END,
			rating = CASE WHEN `+keptFromOnline(FieldRating)+` THEN rating ELSE ? END,
			year = COALESCE(year, ?),
			poster = CASE WHEN `+keptFromOnline(FieldPoster)+` THEN poster
				WHEN poster IS NULL OR poster LIKE 'http%' THEN COALESCE(?, poster) ELSE poster END,
			backdrop = CASE WHEN `+keptFromOnline(FieldBackdrop)+` THEN backdrop
				WHEN backdrop IS NULL OR backdrop LIKE 'http%' THEN COALESCE(?, backdrop) ELSE backdrop END,
			genres = CASE WHEN `+keptFromOnline(FieldGenres)+` THEN genres ELSE COALESCE(?, genres) END, facts = COALESCE(?, facts),
			title = CASE WHEN kind = 'episode' AND ? != '' AND NOT `+keptFromOnline(FieldTitle)+` AND (title LIKE 'Episode %'
				OR title LIKE '___ _, ____' OR title LIKE '___ __, ____') THEN ? ELSE title END,
			meta_at = ?, details_at = NULL
		WHERE id = ?`,
		nullInt64(m.TMDBID), nullStr(m.MBID), nullStr(m.Overview), nullFloat(m.Rating), nullInt(m.Year), nullStr(m.Poster), nullStr(m.Backdrop),
		encodeGenres(m.Genres), nullJSON(m.Facts),
		m.Title, m.Title, now(), id)
	return err
}

// nullJSON encodes v as JSON, or NULL when it's empty.
func nullJSON[T any](v []T) any {
	if len(v) == 0 {
		return nil
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func nullInt(n int) any {
	if n == 0 {
		return nil
	}
	return n
}

func nullInt64(n int64) any {
	if n == 0 {
		return nil
	}
	return n
}

func nullFloat(f float64) any {
	if f == 0 {
		return nil
	}
	return f
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// Watched is a movie or show someone played lately, for recommendations.
type Watched struct {
	ItemID int64
	Kind   string // movie or show
	Title  string
	TMDBID int
}

// RecentlyWatched lists the movies and shows with a TMDB id that the user
// played lately, newest first. Watching an episode counts for its show.
func (s *Store) RecentlyWatched(ctx context.Context, userID int64, limit int) ([]Watched, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT t.id, t.kind, t.title, t.tmdb_id FROM (
			SELECT CASE WHEN i.kind = 'episode' THEN se.parent_id ELSE i.id END AS tid, MAX(p.updated_at) AS at
			FROM progress p JOIN items i ON i.id = p.item_id LEFT JOIN items se ON se.id = i.parent_id
			WHERE p.user_id = ? AND i.kind IN ('movie', 'episode') AND (p.played = 1 OR p.position_ms > 0)
			GROUP BY CASE WHEN i.kind = 'episode' THEN se.parent_id ELSE i.id END
		) r JOIN items t ON t.id = r.tid
		WHERE t.kind IN ('movie', 'show') AND t.tmdb_id IS NOT NULL AND t.tmdb_id > 0
		ORDER BY r.at DESC, t.id DESC LIMIT ?`, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Watched
	for rows.Next() {
		var w Watched
		if err := rows.Scan(&w.ItemID, &w.Kind, &w.Title, &w.TMDBID); err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}
