package main

// A small client for the MusicBrainz web service
// (https://musicbrainz.org/doc/MusicBrainz_API). It keeps to about one
// request a second, and waits and retries when MusicBrainz answers 503,
// which it does routinely when it's busy, or another server error.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"sync"
	"time"
)

const musicBrainzBase = "https://musicbrainz.org/ws/2"

type MusicBrainz struct {
	// Base is the web service root, without a trailing slash.
	Base string
	// UserAgent identifies the app and a contact, as MusicBrainz asks.
	UserAgent string
	// Gap is the least time between the start of two requests.
	Gap time.Duration
	// Retries is how many times a 503 is retried before giving up.
	Retries int
	Client  *http.Client

	mu   sync.Mutex
	last time.Time
	// sleep is time.Sleep, or a fake in tests.
	sleep func(context.Context, time.Duration) error
}

// NewMusicBrainz returns a client for the real web service. contact is the
// email address or URL MusicBrainz can use to reach whoever runs it.
func NewMusicBrainz(contact string) *MusicBrainz {
	return &MusicBrainz{
		Base:      musicBrainzBase,
		UserAgent: "luister ( " + contact + " )",
		Gap:       1100 * time.Millisecond,
		Retries:   8,
		Client:    &http.Client{Timeout: 30 * time.Second},
	}
}

type mbArtistCredit struct {
	Name       string `json:"name"`
	JoinPhrase string `json:"joinphrase"`
	Artist     struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"artist"`
}

// mbCreditName is an artist credit as it's written, eg. "A feat. B".
func mbCreditName(credits []mbArtistCredit) string {
	s := ""
	for _, c := range credits {
		s += c.Name + c.JoinPhrase
	}
	return s
}

type mbReleaseGroup struct {
	ID               string `json:"id"`
	Title            string `json:"title"`
	FirstReleaseDate string `json:"first-release-date"`
	PrimaryType      string `json:"primary-type"`
}

// mbRelease is a release as a search returns it (no tracks) or as a lookup
// with inc=recordings+release-groups+artist-credits returns it.
type mbRelease struct {
	ID           string           `json:"id"`
	Score        int              `json:"score"`
	Title        string           `json:"title"`
	Date         string           `json:"date"`
	ArtistCredit []mbArtistCredit `json:"artist-credit"`
	ReleaseGroup mbReleaseGroup   `json:"release-group"`
	TrackCount   int              `json:"track-count"`
	Media        []struct {
		Position   int `json:"position"`
		TrackCount int `json:"track-count"`
		Tracks     []struct {
			Position  int    `json:"position"`
			Title     string `json:"title"`
			Recording struct {
				ID string `json:"id"`
			} `json:"recording"`
		} `json:"tracks"`
	} `json:"media"`
}

var luceneSpecial = regexp.MustCompile(`([+\-&|!(){}\[\]^"~*?:\\/])`)

func luceneEscape(s string) string {
	return luceneSpecial.ReplaceAllString(s, `\$1`)
}

// SearchReleases finds releases by album title and artist name, best
// matches first.
func (mb *MusicBrainz) SearchReleases(ctx context.Context, artist, album string, limit int) ([]mbRelease, error) {
	q := fmt.Sprintf(`release:"%s" AND artist:"%s"`, luceneEscape(album), luceneEscape(artist))
	var out struct {
		Releases []mbRelease `json:"releases"`
	}
	params := url.Values{"query": {q}, "limit": {strconv.Itoa(limit)}}
	err := mb.get(ctx, "/release/", params, &out)
	return out.Releases, err
}

// Release looks up a release with its tracks, release group and artists.
func (mb *MusicBrainz) Release(ctx context.Context, id string) (mbRelease, error) {
	var out mbRelease
	params := url.Values{"inc": {"recordings release-groups artist-credits"}}
	err := mb.get(ctx, "/release/"+url.PathEscape(id), params, &out)
	return out, err
}

// mbRecording is a recording as a search returns it.
type mbRecording struct {
	ID           string           `json:"id"`
	Score        int              `json:"score"`
	Title        string           `json:"title"`
	ArtistCredit []mbArtistCredit `json:"artist-credit"`
	// FirstReleaseDate is the date of the first release it's on.
	FirstReleaseDate string `json:"first-release-date"`
	Video            bool   `json:"video"`
}

// SearchRecordings finds recordings by title and artist name, best matches
// first.
func (mb *MusicBrainz) SearchRecordings(ctx context.Context, artist, title string, limit int) ([]mbRecording, error) {
	q := fmt.Sprintf(`recording:"%s" AND artist:"%s"`, luceneEscape(title), luceneEscape(artist))
	var out struct {
		Recordings []mbRecording `json:"recordings"`
	}
	params := url.Values{"query": {q}, "limit": {strconv.Itoa(limit)}}
	err := mb.get(ctx, "/recording/", params, &out)
	return out.Recordings, err
}

func (mb *MusicBrainz) get(ctx context.Context, path string, params url.Values, out any) error {
	params.Set("fmt", "json")
	u := mb.Base + path + "?" + params.Encode()
	backoff := 2 * time.Second
	for attempt := 0; ; attempt++ {
		if err := mb.wait(ctx); err != nil {
			return err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return err
		}
		req.Header.Set("User-Agent", mb.UserAgent)
		req.Header.Set("Accept", "application/json")
		resp, err := mb.Client.Do(req)
		if err != nil {
			return err
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		_ = resp.Body.Close()
		if err != nil {
			return err
		}
		switch {
		case resp.StatusCode == http.StatusOK:
			return json.Unmarshal(body, out)
		case retryable(resp.StatusCode) && attempt < mb.Retries:
			delay := backoff
			if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && s >= 0 {
				delay = time.Duration(s) * time.Second
			}
			backoff = min(backoff*2, time.Minute)
			if err := mb.pause(ctx, delay); err != nil {
				return err
			}
		case resp.StatusCode == http.StatusNotFound:
			return ErrNotFound
		default:
			return fmt.Errorf("musicbrainz %s: %s", path, resp.Status)
		}
	}
}

// retryable says whether a response is worth trying again: 503 is how
// MusicBrainz says it's busy, and the other server errors come and go.
func retryable(status int) bool {
	switch status {
	case http.StatusInternalServerError, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

// wait holds a request back until Gap has passed since the last one.
func (mb *MusicBrainz) wait(ctx context.Context) error {
	mb.mu.Lock()
	defer mb.mu.Unlock()
	if d := time.Until(mb.last.Add(mb.Gap)); d > 0 {
		if err := mb.pause(ctx, d); err != nil {
			return err
		}
	}
	mb.last = time.Now()
	return nil
}

func (mb *MusicBrainz) pause(ctx context.Context, d time.Duration) error {
	if mb.sleep != nil {
		return mb.sleep(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
