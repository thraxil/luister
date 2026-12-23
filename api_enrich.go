package main

import (
	"errors"
	"net/http"
	"time"
)

type enrichStatusJSON struct {
	Available bool `json:"available"`
	// Reason says why it isn't available.
	Reason     string     `json:"reason"`
	Running    bool       `json:"running"`
	Stopping   bool       `json:"stopping"`
	StartedAt  *time.Time `json:"startedAt"`
	FinishedAt *time.Time `json:"finishedAt"`
	Limit      int        `json:"limit"`
	Done       int        `json:"done"`
	Total      int        `json:"total"`
	Matched    int        `json:"matched"`
	NoMatch    int        `json:"noMatch"`
	Skipped    int        `json:"skipped"`
	Errors     int        `json:"errors"`
	Changes    int        `json:"changes"`
	// Songs looked up on their own, and how many matched.
	Songs        int `json:"songs"`
	SongsMatched int `json:"songsMatched"`
	// Songs still unmatched, looked up by their audio, and how many matched.
	Fingerprints        int `json:"fingerprints"`
	FingerprintsMatched int `json:"fingerprintsMatched"`
	// Albums whose cover was looked for, and how many got one.
	Covers      int `json:"covers"`
	CoversFound int `json:"coversFound"`
	// Duplicate artists and albums merged at the end of the run.
	Merged int    `json:"merged"`
	Error  string `json:"error"`
	// Remaining is how many lookups haven't been made (or failed): the sum
	// of the four below it.
	Remaining             int64 `json:"remaining"`
	RemainingAlbums       int64 `json:"remainingAlbums"`
	RemainingSongs        int64 `json:"remainingSongs"`
	RemainingFingerprints int64 `json:"remainingFingerprints"`
	RemainingCovers       int64 `json:"remainingCovers"`
	// Duplicates is how many artists and albums a run would merge.
	Duplicates int64 `json:"duplicates"`
	// FingerprintReason says why songs aren't identified by their audio, or
	// is empty if they are.
	FingerprintReason string `json:"fingerprintReason"`
}

func (s Server) writeEnrichStatus(w http.ResponseWriter, status int, st EnrichStatus) {
	left, err := s.Enrich.Remaining()
	if err != nil {
		apiError(w, err)
		return
	}
	out := enrichStatusJSON{
		Available: st.Available, Running: st.Running, Stopping: st.Stopping,
		StartedAt: st.StartedAt, FinishedAt: st.FinishedAt, Limit: st.Limit, Done: st.Done, Total: st.Total,
		Matched: st.Stats.Matched, NoMatch: st.Stats.NoMatch, Skipped: st.Stats.Skipped, Errors: st.Stats.Errors,
		Changes: st.Stats.Changes, Songs: st.Stats.Songs, SongsMatched: st.Stats.SongsMatched,
		Fingerprints: st.Stats.Fingerprints, FingerprintsMatched: st.Stats.FingerprintsMatched, Covers: st.Stats.Covers, CoversFound: st.Stats.CoversFound, Merged: st.Stats.Merged, Error: st.Error,
		Remaining:       left.Albums + left.Songs + left.Fingerprints + left.Covers,
		RemainingAlbums: left.Albums, RemainingSongs: left.Songs, RemainingFingerprints: left.Fingerprints, RemainingCovers: left.Covers, Duplicates: left.Duplicates,
		FingerprintReason: s.Enrich.fpReason,
	}
	if !st.Available {
		out.Reason = "The server needs LUISTER_MB_CONTACT set: an email address or URL MusicBrainz can use to contact you."
	}
	writeJSON(w, status, out)
}

// enrichError responds to the errors starting enrichment can have.
func enrichError(w http.ResponseWriter, err error) bool {
	switch {
	case errors.Is(err, ErrEnrichUnavailable):
		writeError(w, http.StatusServiceUnavailable, err.Error())
	case errors.Is(err, ErrEnrichBusy):
		writeError(w, http.StatusConflict, "an enrichment run is already going on, here or from the command line")
	default:
		return false
	}
	return true
}

// GET /api/enrich says whether a batch is running, and how it's going.
func (s Server) apiEnrichStatus(w http.ResponseWriter, r *http.Request) {
	s.writeEnrichStatus(w, http.StatusOK, s.Enrich.Status())
}

// POST /api/enrich {"limit": n} starts looking up the next n albums, then
// their covers, then songs on albums that didn't match, then the audio of songs still unmatched
// (0 or no limit: all that are left), in the background. It ends by merging
// duplicate artists and albums.
func (s Server) apiStartEnrich(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Limit int `json:"limit"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if body.Limit < 0 {
		writeError(w, http.StatusBadRequest, "limit must be 0 (all) or more")
		return
	}
	st, err := s.Enrich.Start(body.Limit)
	if err != nil {
		if !enrichError(w, err) {
			apiError(w, err)
		}
		return
	}
	s.writeEnrichStatus(w, http.StatusAccepted, st)
}

// DELETE /api/enrich stops a running batch after the album it's on.
func (s Server) apiStopEnrich(w http.ResponseWriter, r *http.Request) {
	s.writeEnrichStatus(w, http.StatusAccepted, s.Enrich.Stop())
}

// POST /api/albums/{id}/lookup looks the album up on MusicBrainz now and
// applies a match; if there isn't one, it looks its songs up one by one,
// by name and then by audio. It looks for a cover if there's none.
// albumId is the album afterwards: a rename can merge it into another one.
func (s Server) apiLookUpAlbum(w http.ResponseWriter, r *http.Request) {
	id, ok := idVar(w, r)
	if !ok {
		return
	}
	result, err := s.Enrich.LookUpAlbum(r.Context(), id)
	if err != nil {
		if !enrichError(w, err) {
			apiError(w, err)
		}
		return
	}
	albumID, err := survivingAlbum(s.Enrich.db, id)
	if err != nil {
		apiError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Status  string `json:"status"`
		Note    string `json:"note"`
		Changes int    `json:"changes"`
		AlbumID int    `json:"albumId,string"`
		// Songs looked up one by one, and how many matched.
		Songs        int `json:"songs"`
		SongsMatched int `json:"songsMatched"`
		// Songs then looked up by their audio, and how many matched.
		Fingerprints        int `json:"fingerprints"`
		FingerprintsMatched int `json:"fingerprintsMatched"`
		// CoverAdded is set if it had no cover and one was found.
		CoverAdded bool `json:"coverAdded"`
	}{result.Lookup.Status, result.Lookup.Note, result.Changes, albumID, result.Songs.Songs, result.Songs.Matched,
		result.Fingerprints.Songs, result.Fingerprints.Matched, result.CoverAdded})
}
