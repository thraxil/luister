package main

// A small client for AcoustID (https://acoustid.org/webservice), which finds
// the MusicBrainz recordings an audio fingerprint belongs to.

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
)

const acoustIDBase = "https://api.acoustid.org/v2"

type AcoustID struct {
	// Base is the web service root, without a trailing slash.
	Base string
	// AppKey identifies the application, and UserKey who is using it.
	// AcoustID requires a user key for lookups from 1 January 2027.
	AppKey, UserKey string
	pacer
	// Retries is how many times a request refused as too many is retried.
	Retries int
	Client  *http.Client
}

// NewAcoustID returns a client for the real web service, keeping under the
// 3 requests a second it allows.
func NewAcoustID(appKey, userKey string) *AcoustID {
	return &AcoustID{
		Base: acoustIDBase, AppKey: appKey, UserKey: userKey,
		pacer: pacer{Gap: 400 * time.Millisecond}, Retries: 8,
		Client: &http.Client{Timeout: 30 * time.Second},
	}
}

// errAcoustIDRefused is when AcoustID won't answer us at all, because of the
// API keys. Trying other songs won't help.
var errAcoustIDRefused = errors.New("AcoustID refused the request; check LUISTER_ACOUSTID_KEY and LUISTER_ACOUSTID_USER_KEY")

// errBadFingerprint is when AcoustID can't use a fingerprint.
var errBadFingerprint = errors.New("AcoustID can't use the fingerprint")

// acoustIDRecording is a MusicBrainz recording as AcoustID describes it.
// Only the id is always there.
type acoustIDRecording struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Artists []struct {
		ID         string `json:"id"`
		Name       string `json:"name"`
		JoinPhrase string `json:"joinphrase"`
	} `json:"artists"`
	// Sources is how many submissions link the audio to the recording.
	Sources int `json:"sources"`
}

// credits is the recording's artists as MusicBrainz would give them.
func (r acoustIDRecording) credits() []mbArtistCredit {
	out := make([]mbArtistCredit, len(r.Artists))
	for i, a := range r.Artists {
		out[i].Name, out[i].JoinPhrase = a.Name, a.JoinPhrase
		out[i].Artist.ID, out[i].Artist.Name = a.ID, a.Name
	}
	return out
}

// acoustIDResult is a cluster of fingerprints like the one looked up.
type acoustIDResult struct {
	ID string `json:"id"`
	// Score is how alike they are, from 0 to 1.
	Score      float64             `json:"score"`
	Recordings []acoustIDRecording `json:"recordings"`
}

// Lookup finds what an audio fingerprint is of.
func (a *AcoustID) Lookup(ctx context.Context, fp audioFingerprint) ([]acoustIDResult, error) {
	form := url.Values{
		"format":      {"json"},
		"meta":        {"recordings sources"},
		"duration":    {strconv.Itoa(int(fp.Duration))},
		"fingerprint": {fp.Fingerprint},
	}.Encode()
	resp, body, err := a.do(ctx, a.Client, a.Retries, func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.Base+"/lookup", strings.NewReader(form))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("User-Agent", "luister")
		// in headers, to keep the keys out of logs
		req.Header.Set("Acoustid-App-Key", a.AppKey)
		req.Header.Set("Acoustid-User-Key", a.UserKey)
		return req, nil
	})
	if err != nil {
		return nil, err
	}
	var out struct {
		Status  string           `json:"status"`
		Results []acoustIDResult `json:"results"`
		Error   struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("acoustid: %s: %w", resp.Status, err)
	}
	if resp.StatusCode == http.StatusOK && out.Status == "ok" {
		return out.Results, nil
	}
	switch out.Error.Code {
	case 4, 6, 12, 21: // invalid app key, invalid user key, not allowed, user key required
		return nil, fmt.Errorf("%w (%s)", errAcoustIDRefused, out.Error.Message)
	case 3, 8: // invalid fingerprint, invalid duration
		return nil, fmt.Errorf("%w (%s)", errBadFingerprint, out.Error.Message)
	}
	return nil, fmt.Errorf("acoustid: %s: %s", resp.Status, out.Error.Message)
}
