package metadata

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/yeixio/matinee/internal/store"
)

// OMDb looks up the scores a movie or show has on IMDb, Rotten Tomatoes and
// Metacritic, by its IMDb id, at omdbapi.com. It needs a key, which an
// admin gets from omdbapi.com and enters in Settings; a free key allows
// 1,000 lookups a day.
type OMDb struct {
	// Key returns the key in use, or "" for none.
	Key    func(ctx context.Context) (string, error)
	Base   string // https://www.omdbapi.com/; tests point it elsewhere
	Client *http.Client
}

// OMDbBaseURL is OMDb's API; the docs' screenshot server links in a
// stand-in with -ldflags "-X .../metadata.OMDbBaseURL=...".
var OMDbBaseURL = "https://www.omdbapi.com/"

func NewOMDb(key func(ctx context.Context) (string, error)) *OMDb {
	return &OMDb{Key: key, Base: OMDbBaseURL, Client: &http.Client{Timeout: 15 * time.Second}}
}

var (
	// ErrOMDbBadKey means OMDb turned the key down.
	ErrOMDbBadKey = errors.New("omdb: the API key was turned down")
	// ErrOMDbLimit means the key has used up its lookups for today.
	ErrOMDbLimit = errors.New("omdb: the key's daily limit is reached")
)

// omdbTitle is the part of OMDb's answer Matinee uses. Values it doesn't
// have are "N/A".
type omdbTitle struct {
	Response   string `json:"Response"`
	Error      string `json:"Error"`
	IMDbRating string `json:"imdbRating"`
	IMDbVotes  string `json:"imdbVotes"`
	Metascore  string `json:"Metascore"`
	Ratings    []struct {
		Source string `json:"Source"`
		Value  string `json:"Value"`
	} `json:"Ratings"`
}

// Scores looks up a title's scores; empty Scores when OMDb knows none,
// ErrNoKey when there's no key.
func (o *OMDb) Scores(ctx context.Context, imdbID string) (store.Scores, error) {
	key, err := o.Key(ctx)
	if err != nil {
		return store.Scores{}, err
	}
	return o.ScoresWith(ctx, key, imdbID)
}

// ScoresWith looks up a title's scores with the given key, such as one an
// admin is about to save.
func (o *OMDb) ScoresWith(ctx context.Context, key, imdbID string) (store.Scores, error) {
	if key == "" {
		return store.Scores{}, ErrNoKey
	}
	req, err := http.NewRequestWithContext(ctx, "GET", o.Base+"?"+url.Values{"i": {imdbID}, "apikey": {key}}.Encode(), nil)
	if err != nil {
		return store.Scores{}, err
	}
	req.Header.Set("Accept", "application/json")
	res, err := o.Client.Do(req)
	if err != nil {
		// The URL has the key in it; don't log it.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return store.Scores{}, fmt.Errorf("omdb: %w", err)
	}
	defer res.Body.Close()
	var t omdbTitle
	if err := json.NewDecoder(res.Body).Decode(&t); err != nil && res.StatusCode == http.StatusOK {
		return store.Scores{}, fmt.Errorf("omdb: %w", err)
	}
	switch {
	case strings.Contains(strings.ToLower(t.Error), "limit"):
		return store.Scores{}, ErrOMDbLimit
	case res.StatusCode == http.StatusUnauthorized:
		return store.Scores{}, ErrOMDbBadKey
	case res.StatusCode != http.StatusOK:
		return store.Scores{}, fmt.Errorf("omdb: HTTP %d", res.StatusCode)
	case t.Response != "True":
		// Not found, or an id OMDb doesn't know.
		return store.Scores{}, nil
	}
	return t.scores(), nil
}

func (t omdbTitle) scores() store.Scores {
	var sc store.Scores
	if r, err := strconv.ParseFloat(t.IMDbRating, 64); err == nil && r > 0 && r <= 10 {
		sc.IMDb = r
		sc.IMDbVotes, _ = strconv.ParseInt(strings.ReplaceAll(t.IMDbVotes, ",", ""), 10, 64)
	}
	if n, ok := whole(t.Metascore, ""); ok {
		sc.Metacritic = &n
	}
	for _, r := range t.Ratings {
		switch r.Source {
		case "Rotten Tomatoes":
			if n, ok := whole(r.Value, "%"); ok {
				sc.RottenTomatoes = &n
			}
		case "Metacritic":
			if n, ok := whole(r.Value, "/100"); ok && sc.Metacritic == nil {
				sc.Metacritic = &n
			}
		case "Internet Movie Database":
			if sc.IMDb == 0 {
				if r, err := strconv.ParseFloat(strings.TrimSuffix(r.Value, "/10"), 64); err == nil && r > 0 && r <= 10 {
					sc.IMDb = r
				}
			}
		}
	}
	return sc
}

// whole reads a score from 0 to 100 written with suffix, such as "87%".
func whole(s, suffix string) (int, bool) {
	n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimSpace(s), suffix))
	return n, err == nil && n >= 0 && n <= 100
}
