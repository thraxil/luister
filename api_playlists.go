package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

type playlistJSON struct {
	ID        int       `json:"id,string"`
	Name      string    `json:"name"`
	SongCount int       `json:"songCount"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type playlistDetailJSON struct {
	ID        int        `json:"id,string"`
	Name      string     `json:"name"`
	UpdatedAt time.Time  `json:"updatedAt"`
	Songs     []songJSON `json:"songs"`
}

// idList is a JSON array of ids written as strings, like the API sends them.
type idList []int

func (l *idList) UnmarshalJSON(data []byte) error {
	var raw []string
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	ids := make(idList, len(raw))
	for i, s := range raw {
		id, err := parseID(s)
		if err != nil {
			return err
		}
		ids[i] = id
	}
	*l = ids
	return nil
}

const maxPlaylistName = 200

// playlistName trims a name from a request, responding 400 if it's missing,
// blank or too long.
func playlistName(w http.ResponseWriter, name *string) (string, bool) {
	if name == nil || strings.TrimSpace(*name) == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return "", false
	}
	n := strings.TrimSpace(*name)
	if len([]rune(n)) > maxPlaylistName {
		writeError(w, http.StatusBadRequest, "name is too long")
		return "", false
	}
	return n, true
}

// GET /api/playlists lists playlists by name.
func (s Server) apiPlaylists(w http.ResponseWriter, r *http.Request) {
	playlists, err := s.Store.Playlists()
	if err != nil {
		apiError(w, err)
		return
	}
	out := make([]playlistJSON, len(playlists))
	for i, p := range playlists {
		out[i] = playlistJSON{ID: p.ID, Name: p.Name, SongCount: p.Songs, UpdatedAt: p.UpdatedAt}
	}
	writeJSON(w, http.StatusOK, struct {
		Playlists []playlistJSON `json:"playlists"`
	}{out})
}

// POST /api/playlists {"name": "...", "songs": ["id", ...]} creates a
// playlist and responds 201 with it. songs is optional.
func (s Server) apiCreatePlaylist(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name  *string `json:"name"`
		Songs idList  `json:"songs"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	name, ok := playlistName(w, body.Name)
	if !ok {
		return
	}
	p, err := s.Store.CreatePlaylist(name, body.Songs)
	if err != nil {
		apiError(w, err)
		return
	}
	s.writePlaylistDetail(w, http.StatusCreated, p.ID)
}

// GET /api/playlists/{id}
func (s Server) apiPlaylist(w http.ResponseWriter, r *http.Request) {
	id, ok := idVar(w, r)
	if !ok {
		return
	}
	s.writePlaylistDetail(w, http.StatusOK, id)
}

func (s Server) writePlaylistDetail(w http.ResponseWriter, status, id int) {
	p, songs, err := s.Store.Playlist(id)
	if err != nil {
		apiError(w, err)
		return
	}
	writeJSON(w, status, playlistDetailJSON{ID: p.ID, Name: p.Name, UpdatedAt: p.UpdatedAt, Songs: toSongs(songs)})
}

// PATCH /api/playlists/{id} {"name": "..."} responds with the playlist.
func (s Server) apiRenamePlaylist(w http.ResponseWriter, r *http.Request) {
	id, ok := idVar(w, r)
	if !ok {
		return
	}
	var body struct {
		Name *string `json:"name"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	name, ok := playlistName(w, body.Name)
	if !ok {
		return
	}
	if _, err := s.Store.RenamePlaylist(id, name); err != nil {
		apiError(w, err)
		return
	}
	s.writePlaylistDetail(w, http.StatusOK, id)
}

// DELETE /api/playlists/{id}
func (s Server) apiDeletePlaylist(w http.ResponseWriter, r *http.Request) {
	id, ok := idVar(w, r)
	if !ok {
		return
	}
	if err := s.Store.DeletePlaylist(id); err != nil {
		apiError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// readSongIDs reads a {"songs": ["id", ...]} body.
func readSongIDs(w http.ResponseWriter, r *http.Request) (idList, bool) {
	var body struct {
		Songs *idList `json:"songs"`
	}
	if !readJSON(w, r, &body) {
		return nil, false
	}
	if body.Songs == nil {
		writeError(w, http.StatusBadRequest, "songs is required")
		return nil, false
	}
	return *body.Songs, true
}

// PUT /api/playlists/{id}/songs {"songs": ["id", ...]} replaces the
// playlist's songs and responds with the playlist.
func (s Server) apiSetPlaylistSongs(w http.ResponseWriter, r *http.Request) {
	id, ok := idVar(w, r)
	if !ok {
		return
	}
	songs, ok := readSongIDs(w, r)
	if !ok {
		return
	}
	if err := s.Store.SetPlaylistSongs(id, songs); err != nil {
		apiError(w, err)
		return
	}
	s.writePlaylistDetail(w, http.StatusOK, id)
}

// POST /api/playlists/{id}/songs {"songs": ["id", ...]} adds songs to the
// end of the playlist and responds with the playlist.
func (s Server) apiAppendPlaylistSongs(w http.ResponseWriter, r *http.Request) {
	id, ok := idVar(w, r)
	if !ok {
		return
	}
	songs, ok := readSongIDs(w, r)
	if !ok {
		return
	}
	if err := s.Store.AppendPlaylistSongs(id, songs); err != nil {
		apiError(w, err)
		return
	}
	s.writePlaylistDetail(w, http.StatusOK, id)
}
