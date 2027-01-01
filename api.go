package main

// The JSON API the Vue frontend is built on. Routes are registered in
// routes.go. Responses use camelCase keys; errors are {"error": "..."} with
// a matching status code.
//
// Ids are sent as strings. Rows from the CockroachDB days have ids around
// 3e17, past the 2^53 that JavaScript numbers hold exactly.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type refJSON struct {
	ID   int    `json:"id,string"`
	Name string `json:"name"`
}

type songJSON struct {
	ID     int     `json:"id,string"`
	Title  string  `json:"title"`
	Track  int     `json:"track"`
	Rating int     `json:"rating"`
	Plays  int     `json:"plays"`
	Artist refJSON `json:"artist"`
	Album  refJSON `json:"album"`
	// AudioURL is "" for a song with no file.
	AudioURL string `json:"audioUrl"`
	// CoverURL is its album's cover, or "" if there's none.
	CoverURL string `json:"coverUrl"`
	// Filename is only set where songs can be edited in bulk (on an artist,
	// an album or search results), since it says what a badly tagged one is.
	Filename string `json:"filename,omitempty"`
}

type fileJSON struct {
	Filename string `json:"filename"`
	Format   string `json:"format"`
	Filetype string `json:"filetype"`
	Size     int    `json:"size"`
}

type songDetailJSON struct {
	songJSON
	Year string    `json:"year"`
	Tags []string  `json:"tags"`
	File *fileJSON `json:"file"`
	// RecentPlays is when it was last played, up to 10 times, newest first.
	RecentPlays []time.Time `json:"recentPlays"`
}

type albumJSON struct {
	ID     int     `json:"id,string"`
	Name   string  `json:"name"`
	Artist refJSON `json:"artist"`
	Year   string  `json:"year"`
	// CoverURL is "" for an album with no cover.
	CoverURL string `json:"coverUrl"`
}

type tagCountJSON struct {
	Name  string `json:"name"`
	Songs int    `json:"songs"`
}

type albumDetailJSON struct {
	albumJSON
	Songs []songJSON `json:"songs"`
	// Tags are those on any of its songs, with how many of them have each.
	Tags []tagCountJSON `json:"tags"`
}

type artistDetailJSON struct {
	ID     int         `json:"id,string"`
	Name   string      `json:"name"`
	Albums []albumJSON `json:"albums"`
	Songs  []songJSON  `json:"songs"`
}

type playJSON struct {
	PlayedAt time.Time `json:"playedAt"`
	Song     songJSON  `json:"song"`
}

func toSong(s Song) songJSON {
	return songJSON{
		ID:       s.ID,
		Title:    s.Title,
		Track:    s.Track,
		Rating:   s.Rating,
		Plays:    s.PlayCount,
		Artist:   refJSON{ID: s.ArtistID, Name: s.Artist.Name},
		Album:    refJSON{ID: s.AlbumID, Name: s.Album.Name},
		AudioURL: s.HakmesURL(),
		CoverURL: coverURL(s.Album.CoverHash),
	}
}

// toSongsWithFilenames is toSongs with the name of each song's first file.
func toSongsWithFilenames(songs []Song) []songJSON {
	out := toSongs(songs)
	for i, s := range songs {
		if len(s.Files) > 0 {
			out[i].Filename = s.Files[0].Filename
		}
	}
	return out
}

// toFileMatches is toSongs for songs found by filename. It fills in the
// filename that matched query.
func toFileMatches(songs []Song, query string) []songJSON {
	query = strings.ToLower(query)
	out := toSongs(songs)
	for i, s := range songs {
		for _, f := range s.Files {
			if strings.Contains(strings.ToLower(f.Filename), query) {
				out[i].Filename = f.Filename
				break
			}
		}
	}
	return out
}

func toSongs(songs []Song) []songJSON {
	out := make([]songJSON, len(songs))
	for i, s := range songs {
		out[i] = toSong(s)
	}
	return out
}

func toSongDetail(s Song) songDetailJSON {
	d := songDetailJSON{songJSON: toSong(s), Year: s.Year.Year, Tags: make([]string, len(s.Tags)), RecentPlays: []time.Time{}}
	for i, t := range s.Tags {
		d.Tags[i] = t.Name
	}
	if len(s.Files) > 0 {
		f := s.Files[0]
		d.File = &fileJSON{Filename: f.Filename, Format: f.Format, Filetype: f.Filetype, Size: f.Filesize}
	}
	return d
}

func toAlbum(a Album) albumJSON {
	return albumJSON{
		ID:       a.ID,
		Name:     a.Name,
		Artist:   refJSON{ID: a.ArtistID, Name: a.Artist.Name},
		Year:     a.Year.Year,
		CoverURL: coverURL(a.CoverHash),
	}
}

func toAlbums(albums []Album) []albumJSON {
	out := make([]albumJSON, len(albums))
	for i, a := range albums {
		out[i] = toAlbum(a)
	}
	return out
}

func toArtistRefs(artists []Artist) []refJSON {
	out := make([]refJSON, len(artists))
	for i, a := range artists {
		out[i] = refJSON{ID: a.ID, Name: a.Name}
	}
	return out
}

func toTagCounts(tags []TagCount) []tagCountJSON {
	out := make([]tagCountJSON, len(tags))
	for i, t := range tags {
		out[i] = tagCountJSON(t)
	}
	return out
}

func toPlays(plays []Play) []playJSON {
	out := make([]playJSON, len(plays))
	for i, p := range plays {
		out[i] = playJSON{PlayedAt: p.CreatedAt, Song: toSong(p.Song)}
	}
	return out
}

// GET /api/index
func (s Server) apiIndex(w http.ResponseWriter, r *http.Request) {
	songs, err := s.Store.CountSongs()
	if err != nil {
		apiError(w, err)
		return
	}
	unrated, err := s.Store.CountUnratedSongs()
	if err != nil {
		apiError(w, err)
		return
	}
	artists, err := s.Store.CountArtists()
	if err != nil {
		apiError(w, err)
		return
	}
	recentPlays, err := s.Store.GetRecentPlays(25)
	if err != nil {
		apiError(w, err)
		return
	}
	type stats struct {
		Songs        int64 `json:"songs"`
		UnratedSongs int64 `json:"unratedSongs"`
		Artists      int64 `json:"artists"`
	}
	writeJSON(w, http.StatusOK, struct {
		Stats       stats      `json:"stats"`
		RecentPlays []playJSON `json:"recentPlays"`
	}{stats{songs, unrated, artists}, toPlays(recentPlays)})
}

// GET /api/songs/{id}
func (s Server) apiSong(w http.ResponseWriter, r *http.Request) {
	id, ok := idVar(w, r)
	if !ok {
		return
	}
	s.writeSongDetail(w, id)
}

func (s Server) writeSongDetail(w http.ResponseWriter, id int) {
	song, err := s.Store.Song(id)
	if err != nil {
		apiError(w, err)
		return
	}
	plays, err := s.Store.SongPlayTimes(id, 10)
	if err != nil {
		apiError(w, err)
		return
	}
	detail := toSongDetail(song)
	detail.RecentPlays = append(detail.RecentPlays, plays...)
	writeJSON(w, http.StatusOK, detail)
}

// PATCH /api/songs/{id} {"title": "..."} responds with the song.
func (s Server) apiEditSong(w http.ResponseWriter, r *http.Request) {
	id, ok := idVar(w, r)
	if !ok {
		return
	}
	var body struct {
		Title *string `json:"title"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if body.Title == nil {
		writeError(w, http.StatusBadRequest, "title is required")
		return
	}
	if _, err := s.Store.RenameSong(id, *body.Title); err != nil {
		apiError(w, err)
		return
	}
	s.writeSongDetail(w, id)
}

// PUT /api/songs/{id}/tags {"tags": ["..."]} replaces the song's tags and
// responds with the song.
func (s Server) apiSetSongTags(w http.ResponseWriter, r *http.Request) {
	id, ok := idVar(w, r)
	if !ok {
		return
	}
	var body struct {
		Tags []string `json:"tags"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	// normalized the same way as the comma-separated form field
	if err := s.Store.SetSongTags(id, parseTags(strings.Join(body.Tags, ","))); err != nil {
		apiError(w, err)
		return
	}
	s.writeSongDetail(w, id)
}

// PUT /api/songs/{id}/rating {"rating": 0-5}
func (s Server) apiSetRating(w http.ResponseWriter, r *http.Request) {
	id, ok := idVar(w, r)
	if !ok {
		return
	}
	var body struct {
		Rating *int `json:"rating"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if body.Rating == nil || *body.Rating < 0 || *body.Rating > 5 {
		writeError(w, http.StatusBadRequest, "rating must be a number from 0 to 5")
		return
	}
	if err := s.Store.SetRating(id, *body.Rating); err != nil {
		apiError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// POST /api/songs/{id}/plays records that the song was played.
func (s Server) apiRecordPlay(w http.ResponseWriter, r *http.Request) {
	id, ok := idVar(w, r)
	if !ok {
		return
	}
	if err := s.Store.RecordPlay(id); err != nil {
		apiError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// GET /api/plays?limit=n lists the most recent plays (default 10, max 100).
func (s Server) apiRecentPlays(w http.ResponseWriter, r *http.Request) {
	limit, ok := intParam(w, r, "limit", 10, 1, 100)
	if !ok {
		return
	}
	plays, err := s.Store.GetRecentPlays(limit)
	if err != nil {
		apiError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Plays []playJSON `json:"plays"`
	}{toPlays(plays)})
}

// GET /api/songs?page=n&perPage=n lists songs, most recently added first.
// Pages start at 1.
func (s Server) apiRecentSongs(w http.ResponseWriter, r *http.Request) {
	page, ok := intParam(w, r, "page", 1, 1, 1<<30)
	if !ok {
		return
	}
	perPage, ok := intParam(w, r, "perPage", 50, 1, 500)
	if !ok {
		return
	}
	songs, total, err := s.Store.RecentSongs((page-1)*perPage, perPage)
	if err != nil {
		apiError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Songs   []songJSON `json:"songs"`
		Page    int        `json:"page"`
		PerPage int        `json:"perPage"`
		Total   int64      `json:"total"`
	}{toSongs(songs), page, perPage, total})
}

// GET /api/albums/{id}
func (s Server) apiAlbum(w http.ResponseWriter, r *http.Request) {
	id, ok := idVar(w, r)
	if !ok {
		return
	}
	s.writeAlbumDetail(w, id)
}

func (s Server) writeAlbumDetail(w http.ResponseWriter, id int) {
	album, songs, err := s.Store.Album(id)
	if err != nil {
		apiError(w, err)
		return
	}
	tags, err := s.Store.AlbumTags(id)
	if err != nil {
		apiError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, albumDetailJSON{albumJSON: toAlbum(album), Songs: toSongsWithFilenames(songs), Tags: toTagCounts(tags)})
}

// PATCH /api/albums/{id} {"name": "..."} responds with the album. If the
// artist already had an album with that name the two are merged and the
// response is the surviving album, which has a different id.
func (s Server) apiEditAlbum(w http.ResponseWriter, r *http.Request) {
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
	if body.Name == nil {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	album, err := s.Store.RenameAlbum(id, *body.Name)
	if err != nil {
		apiError(w, err)
		return
	}
	s.writeAlbumDetail(w, album.ID)
}

// POST /api/albums/{id}/tags {"tags": ["..."]} adds the tags to every song on
// the album, keeping the tags they already have, and responds with the album.
func (s Server) apiTagAlbum(w http.ResponseWriter, r *http.Request) {
	id, ok := idVar(w, r)
	if !ok {
		return
	}
	var body struct {
		Tags []string `json:"tags"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	names := parseTags(strings.Join(body.Tags, ","))
	if len(names) == 0 {
		writeError(w, http.StatusBadRequest, "tags is required")
		return
	}
	if err := s.Store.TagAlbum(id, names); err != nil {
		apiError(w, err)
		return
	}
	s.writeAlbumDetail(w, id)
}

// GET /api/artists?letter=G&page=n&perPage=n lists artists by name. Pages
// start at 1. letter is A-Z (either case) for names starting with it, or "#"
// for all other names; without it, all artists are listed. The response also
// counts the artists under each letter, for the index.
func (s Server) apiArtists(w http.ResponseWriter, r *http.Request) {
	letter, ok := ParseArtistLetter(r.URL.Query().Get("letter"))
	if !ok {
		writeError(w, http.StatusBadRequest, `letter must be a letter from A to Z or "#"`)
		return
	}
	page, ok := intParam(w, r, "page", 1, 1, 1<<30)
	if !ok {
		return
	}
	perPage, ok := intParam(w, r, "perPage", 100, 1, 500)
	if !ok {
		return
	}
	artists, total, err := s.Store.Artists(letter, (page-1)*perPage, perPage)
	if err != nil {
		apiError(w, err)
		return
	}
	counts, err := s.Store.ArtistLetters()
	if err != nil {
		apiError(w, err)
		return
	}
	type letterJSON struct {
		Letter string `json:"letter"`
		Count  int64  `json:"count"`
	}
	letters := make([]letterJSON, len(counts))
	for i, c := range counts {
		letters[i] = letterJSON{string(c.Letter), c.Count}
	}
	writeJSON(w, http.StatusOK, struct {
		Artists []refJSON    `json:"artists"`
		Letter  string       `json:"letter"`
		Page    int          `json:"page"`
		PerPage int          `json:"perPage"`
		Total   int64        `json:"total"`
		Letters []letterJSON `json:"letters"`
	}{toArtistRefs(artists), string(letter), page, perPage, total, letters})
}

// GET /api/artists/{id}
func (s Server) apiArtist(w http.ResponseWriter, r *http.Request) {
	id, ok := idVar(w, r)
	if !ok {
		return
	}
	s.writeArtistDetail(w, id)
}

func (s Server) writeArtistDetail(w http.ResponseWriter, id int) {
	artist, albums, songs, err := s.Store.Artist(id)
	if err != nil {
		apiError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, artistDetailJSON{
		ID:     artist.ID,
		Name:   artist.Name,
		Albums: toAlbums(albums),
		Songs:  toSongsWithFilenames(songs),
	})
}

// PATCH /api/artists/{id} {"name": "..."} responds with the artist. If
// another artist already had that name the two are merged and the response
// is the surviving artist, which has a different id.
func (s Server) apiEditArtist(w http.ResponseWriter, r *http.Request) {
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
	if body.Name == nil {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	artist, err := s.Store.RenameArtist(id, *body.Name)
	if err != nil {
		apiError(w, err)
		return
	}
	s.writeArtistDetail(w, artist.ID)
}

// GET /api/search?q=... matches artist, album and song names and
// filenames, ignoring case. Songs that match only by filename are in files.
func (s Server) apiSearch(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.FormValue("q"))
	if q == "" {
		writeError(w, http.StatusBadRequest, "q is required")
		return
	}
	res, err := s.Store.Search(q)
	if err != nil {
		apiError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Query   string      `json:"query"`
		Artists []refJSON   `json:"artists"`
		Albums  []albumJSON `json:"albums"`
		Songs   []songJSON  `json:"songs"`
		Files   []songJSON  `json:"files"`
	}{q, toArtistRefs(res.Artists), toAlbums(res.Albums), toSongsWithFilenames(res.Songs), toFileMatches(res.FileSongs, q)})
}

// GET /api/random?n=n returns up to n random playable songs (default 5, max
// 100). These parameters narrow down the pick, and can be combined:
//   - rating=r: only songs rated r (0 for unrated, up to 5)
//   - tag=name: only songs with that tag
//   - notPlayedDays=d: no songs played in the last d days
//   - weighted=1: the higher a song's rating, the likelier it is
func (s Server) apiRandom(w http.ResponseWriter, r *http.Request) {
	n, ok := intParam(w, r, "n", 5, 1, 100)
	if !ok {
		return
	}
	f, ok := randomFilterParams(w, r)
	if !ok {
		return
	}
	songs, err := s.Store.RandomSongs(n, f)
	if err != nil {
		apiError(w, err)
		return
	}
	writeRandomSongs(w, songs)
}

// GET /api/random/album picks a random album and returns its playable songs
// in track order. It takes the same parameters as /api/random, except n:
// songs that don't match are left out, and albums with none that do aren't
// picked. weighted=1 goes by the average rating of an album's songs.
func (s Server) apiRandomAlbum(w http.ResponseWriter, r *http.Request) {
	f, ok := randomFilterParams(w, r)
	if !ok {
		return
	}
	songs, err := s.Store.RandomAlbum(f)
	if err != nil {
		apiError(w, err)
		return
	}
	writeRandomSongs(w, songs)
}

func writeRandomSongs(w http.ResponseWriter, songs []Song) {
	writeJSON(w, http.StatusOK, struct {
		Songs []songJSON `json:"songs"`
	}{toSongs(songs)})
}

// randomFilterParams reads the parameters that narrow down a random pick. If
// one is bad it writes the error response and returns false.
func randomFilterParams(w http.ResponseWriter, r *http.Request) (RandomFilter, bool) {
	f := RandomFilter{Tag: r.URL.Query().Get("tag")}
	if r.URL.Query().Get("rating") != "" {
		v, ok := intParam(w, r, "rating", 0, 0, 5)
		if !ok {
			return f, false
		}
		f.Rating = &v
	}
	days, ok := intParam(w, r, "notPlayedDays", 0, 1, 3650)
	if !ok {
		return f, false
	}
	if days > 0 {
		f.NotPlayedSince = time.Now().AddDate(0, 0, -days)
	}
	weighted, ok := intParam(w, r, "weighted", 0, 0, 1)
	f.Weighted = weighted == 1
	return f, ok
}

// GET /api/tags lists tags with how many songs have each.
func (s Server) apiTags(w http.ResponseWriter, r *http.Request) {
	tags, err := s.Store.Tags()
	if err != nil {
		apiError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Tags []tagCountJSON `json:"tags"`
	}{toTagCounts(tags)})
}

// GET /api/tags/{name}
func (s Server) apiTag(w http.ResponseWriter, r *http.Request) {
	tag, songs, err := s.Store.Tag(r.PathValue("name"))
	if err != nil {
		apiError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Name  string     `json:"name"`
		Songs []songJSON `json:"songs"`
	}{tag.Name, toSongs(songs)})
}

// apiNotFound answers any /api/ path that has no route.
func apiNotFound(w http.ResponseWriter, r *http.Request) {
	writeError(w, http.StatusNotFound, "not found")
}

func apiMethodNotAllowed(w http.ResponseWriter, r *http.Request) {
	writeError(w, http.StatusMethodNotAllowed, "method not allowed")
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("writing JSON response: %v", err)
	}
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, struct {
		Error string `json:"error"`
	}{msg})
}

// apiError responds 404 for a missing record, 400 for an unknown song in a
// request body, and 500 for anything else.
func apiError(w http.ResponseWriter, err error) {
	if errors.Is(err, ErrNotFound) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if errors.Is(err, ErrUnknownSong) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	log.Printf("internal error: %v", err)
	writeError(w, http.StatusInternalServerError, "internal error")
}

const maxBodyBytes = 1 << 20

// readJSON decodes the request body into v, responding 400 and returning
// false if it isn't a single JSON value with only known fields.
func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return false
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		writeError(w, http.StatusBadRequest, "invalid JSON body: unexpected data after the JSON value")
		return false
	}
	return true
}

// idVar reads the {id} path value, responding 404 if it isn't a valid id.
func idVar(w http.ResponseWriter, r *http.Request) (int, bool) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not found")
		return 0, false
	}
	return id, true
}

// parseID reads a positive id written the way the API writes them.
func parseID(raw string) (int, error) {
	// Atoi fails on overflow rather than truncating; the round trip
	// rejects non-canonical forms such as "+5" and "05"
	id, err := strconv.Atoi(raw)
	if err != nil || id < 1 || strconv.Itoa(id) != raw {
		return 0, fmt.Errorf("invalid id %q", raw)
	}
	return id, nil
}

// intParam reads an optional integer query parameter, responding 400 if it
// is present but not a number between lo and hi.
func intParam(w http.ResponseWriter, r *http.Request, name string, def, lo, hi int) (int, bool) {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return def, true
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < lo || n > hi {
		writeError(w, http.StatusBadRequest, name+" must be a number from "+strconv.Itoa(lo)+" to "+strconv.Itoa(hi))
		return 0, false
	}
	return n, true
}
