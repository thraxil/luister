package main

// A small client for the MusicBrainz web service
// (https://musicbrainz.org/doc/MusicBrainz_API). It keeps to about one
// request a second, and waits and retries when MusicBrainz answers 503,
// which it does routinely when it's busy, or another server error.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"time"
)

const musicBrainzBase = "https://musicbrainz.org/ws/2"

type MusicBrainz struct {
	// Base is the web service root, without a trailing slash.
	Base string
	// UserAgent identifies the app and a contact, as MusicBrainz asks.
	UserAgent string
	pacer
	// Retries is how many times a 503 is retried before giving up.
	Retries int
	Client  *http.Client
}

// NewMusicBrainz returns a client for the real web service. contact is the
// email address or URL MusicBrainz can use to reach whoever runs it.
func NewMusicBrainz(contact string) *MusicBrainz {
	return &MusicBrainz{
		Base:      musicBrainzBase,
		UserAgent: "luister ( " + contact + " )",
		pacer:     pacer{Gap: 1100 * time.Millisecond},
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

// mbRecording is a recording as a search or a lookup returns it.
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

// Recording looks up a recording with its artists. MusicBrainz follows ids
// of recordings since merged into others.
func (mb *MusicBrainz) Recording(ctx context.Context, id string) (mbRecording, error) {
	var out mbRecording
	params := url.Values{"inc": {"artist-credits"}}
	err := mb.get(ctx, "/recording/"+url.PathEscape(id), params, &out)
	return out, err
}

func (mb *MusicBrainz) get(ctx context.Context, path string, params url.Values, out any) error {
	params.Set("fmt", "json")
	u := mb.Base + path + "?" + params.Encode()
	resp, body, err := mb.do(ctx, mb.Client, mb.Retries, func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", mb.UserAgent)
		req.Header.Set("Accept", "application/json")
		return req, nil
	})
	if err != nil {
		return err
	}
	switch resp.StatusCode {
	case http.StatusOK:
		return json.Unmarshal(body, out)
	case http.StatusNotFound:
		return ErrNotFound
	}
	return fmt.Errorf("musicbrainz %s: %s", path, resp.Status)
}
