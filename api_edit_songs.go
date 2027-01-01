package main

import (
	"net/http"
	"strconv"
	"strings"
)

const (
	maxEditSongs = 1000
	maxEditName  = 500
)

// editName trims an optional name from a request, responding 400 if it's
// there but blank or too long.
func editName(w http.ResponseWriter, field string, name *string) (string, bool) {
	if name == nil {
		return "", true
	}
	n := strings.TrimSpace(*name)
	if n == "" {
		writeError(w, http.StatusBadRequest, field+" can't be blank")
		return "", false
	}
	if len([]rune(n)) > maxEditName {
		writeError(w, http.StatusBadRequest, field+" is too long")
		return "", false
	}
	return n, true
}

// POST /api/songs/edit {"ids": ["id", ...], "artist": "...", "album": "...",
// "albumArtist": "..."} changes the artist or album of songs, by name; any
// name left out stays as it is (see SongEdit for an album's artist). It
// responds with the songs, and the names of artists that didn't exist yet.
func (s Server) apiEditSongs(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IDs         idList  `json:"ids"`
		Artist      *string `json:"artist"`
		Album       *string `json:"album"`
		AlbumArtist *string `json:"albumArtist"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if len(body.IDs) == 0 || len(body.IDs) > maxEditSongs {
		writeError(w, http.StatusBadRequest, "ids must list 1 to "+strconv.Itoa(maxEditSongs)+" songs")
		return
	}
	var edit SongEdit
	var ok bool
	if edit.Artist, ok = editName(w, "artist", body.Artist); !ok {
		return
	}
	if edit.Album, ok = editName(w, "album", body.Album); !ok {
		return
	}
	if edit.AlbumArtist, ok = editName(w, "albumArtist", body.AlbumArtist); !ok {
		return
	}
	if edit == (SongEdit{}) {
		writeError(w, http.StatusBadRequest, "artist, album or albumArtist is required")
		return
	}
	songs, newArtists, err := s.Store.EditSongs(body.IDs, edit)
	if err != nil {
		apiError(w, err)
		return
	}
	if newArtists == nil {
		newArtists = []string{}
	}
	writeJSON(w, http.StatusOK, struct {
		Songs      []songJSON `json:"songs"`
		NewArtists []string   `json:"newArtists"`
	}{toSongs(songs), newArtists})
}

// GET /api/names?kind=artist|album&q=... suggests up to 20 names that
// contain q.
func (s Server) apiNames(w http.ResponseWriter, r *http.Request) {
	kind, ok := choiceParam(w, r, "kind", "artist", "album")
	if !ok {
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if kind == "" || q == "" {
		writeError(w, http.StatusBadRequest, "kind and q are required")
		return
	}
	names, err := s.Store.SuggestNames(kind, q)
	if err != nil {
		apiError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Names []string `json:"names"`
	}{names})
}
