package main

import (
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"gorm.io/gorm"
)

// mistagged is a library with songs wrongly by Impavida, with ids the size
// of production's.
type mistagged struct {
	library
	impavida, various Artist
	demo, sampler     Album
	songs             []Song // 0-2 on demo, 3 on sampler, 4 on no album
}

func newMistagged(t *testing.T) mistagged {
	t.Helper()
	db := SetupTestDB(t)
	m := mistagged{library: library{db: db, handler: NewServer(db).Routes()}}
	year := Year{Year: "2006"}
	db.Create(&year)
	m.impavida = Artist{ID: bigID + 1, Name: "Impavida"}
	m.various = Artist{ID: bigID + 2, Name: "Various Artists"}
	db.Create(&m.impavida)
	db.Create(&m.various)
	m.demo = Album{ID: bigID + 10, Name: "Demo", ArtistID: m.impavida.ID, YearID: year.ID, CoverHash: "c0"}
	m.sampler = Album{ID: bigID + 11, Name: "Sampler", ArtistID: m.various.ID, YearID: year.ID}
	db.Create(&m.demo)
	db.Create(&m.sampler)
	for i, album := range []int{m.demo.ID, m.demo.ID, m.demo.ID, m.sampler.ID, 0} {
		s := Song{ID: bigID + 20 + i, Title: fmt.Sprint("Song ", i), ArtistID: m.impavida.ID, AlbumID: album, YearID: year.ID, MBRecordingID: "old"}
		db.Create(&s)
		db.Create(&File{SongID: s.ID, Filename: fmt.Sprintf("/Music/verkummert/%d.mp3", i), Hash: fmt.Sprint("h", i)})
		db.Create(&SongLookup{SongID: s.ID, Status: lookupNoMatch})
		m.songs = append(m.songs, s)
	}
	return m
}

type editResponse struct {
	Songs      []songJSON
	NewArtists []string
}

// edit edits the songs with these indexes; names is the rest of the body.
func (m mistagged) edit(t *testing.T, names string, songs ...int) editResponse {
	t.Helper()
	ids := make([]string, len(songs))
	for i, n := range songs {
		ids[i] = fmt.Sprintf(`"%d"`, m.songs[n].ID)
	}
	var resp editResponse
	wantStatus(t, m.do(t, "POST", "/api/songs/edit", `{"ids": [`+strings.Join(ids, ",")+`], `+names+`}`, &resp), 200)
	return resp
}

func (m mistagged) albumArtist(t *testing.T, id int) string {
	t.Helper()
	var a Album
	if err := m.db.Preload("Artist").First(&a, id).Error; err != nil {
		t.Fatal(err)
	}
	return a.Artist.Name
}

func exists(t *testing.T, db *gorm.DB, model any, id int) bool {
	t.Helper()
	return count(t, db, model, "id = ?", id) > 0
}

func TestAPIEditSongsArtist(t *testing.T) {
	m := newMistagged(t)
	resp := m.edit(t, `"artist": " Verkummert "`, 1, 0)

	if !reflect.DeepEqual(songTitles(resp.Songs), []string{"Song 1", "Song 0"}) || !reflect.DeepEqual(resp.NewArtists, []string{"Verkummert"}) {
		t.Fatalf("got %+v", resp)
	}
	for _, s := range resp.Songs {
		// the album follows, leaving the other song on the old one
		if s.Artist.Name != "Verkummert" || s.Album.Name != "Demo" || s.Album.ID == m.demo.ID || m.albumArtist(t, s.Album.ID) != "Verkummert" {
			t.Errorf("got %+v", s)
		}
		if s.CoverURL != "" {
			t.Errorf("the cover may not be for this part of the album: %q", s.CoverURL)
		}
	}
	if !exists(t, m.db, &Album{}, m.demo.ID) {
		t.Error("the old album still has a song, but is gone")
	}

	// it's looked up again by name, but not by audio
	var song Song
	m.db.First(&song, m.songs[0].ID)
	if song.MBRecordingID != "" || count(t, m.db, &SongLookup{}, "song_id = ?", song.ID) != 0 {
		t.Error("the old match or lookup was kept")
	}
	m.db.Create(&AlbumLookup{AlbumID: song.AlbumID, Status: lookupNoMatch})
	m.db.Create(&SongLookup{SongID: song.ID, Status: lookupNoMatch})
	if ids, err := songsToFingerprint(m.db, 0); err != nil || len(ids) != 0 {
		t.Errorf("to fingerprint: %v %v", ids, err)
	}

	// the rest join them, in any case; nothing is left of the old album
	resp2 := m.edit(t, `"artist": "VERKUMMERT"`, 2)
	if len(resp2.NewArtists) != 0 || resp2.Songs[0].Album.ID != resp.Songs[0].Album.ID {
		t.Errorf("got %+v", resp2)
	}
	if exists(t, m.db, &Album{}, m.demo.ID) {
		t.Error("the emptied album is still there")
	}
	if !exists(t, m.db, &Artist{}, m.impavida.ID) {
		t.Error("Impavida still has songs, but is gone")
	}
}

func TestAPIEditSongsWholeAlbum(t *testing.T) {
	m := newMistagged(t)
	resp := m.edit(t, `"artist": "verkummert", "album": "Schwarze Leidenschaft"`, 0, 1, 2)
	got := resp.Songs[0]
	if got.Album.Name != "Schwarze Leidenschaft" || got.CoverURL != coverURL("c0") {
		t.Errorf("got %+v", got)
	}
	var album albumDetailJSON
	wantStatus(t, m.do(t, "GET", fmt.Sprintf("/api/albums/%d", got.Album.ID), "", &album), 200)
	if len(album.Songs) != 3 || album.Year != "2006" || album.Artist.Name != "verkummert" || album.Songs[0].Filename != "/Music/verkummert/0.mp3" {
		t.Errorf("got %+v", album)
	}

	// songs from a compilation and from no album join it, and a lookup that
	// didn't find it is forgotten
	m.db.Create(&AlbumLookup{AlbumID: got.Album.ID, Status: lookupNoMatch})
	m.edit(t, `"artist": "Verkummert", "album": "schwarze leidenschaft"`, 3, 4)
	if n := count(t, m.db, &Song{}, "album_id = ?", got.Album.ID); n != 5 {
		t.Errorf("%d songs on the album, want 5", n)
	}
	if n := count(t, m.db, &AlbumLookup{}, "album_id = ?", got.Album.ID); n != 0 {
		t.Error("the album won't be looked up again")
	}
	if exists(t, m.db, &Artist{}, m.impavida.ID) {
		t.Error("the emptied artist is still there")
	}
}

func TestAPIEditSongsCompilation(t *testing.T) {
	m := newMistagged(t)
	// a compilation isn't split up by fixing one of its artists
	if s := m.edit(t, `"artist": "Isis"`, 3).Songs[0]; s.Album.ID != m.sampler.ID || s.Artist.Name != "Isis" {
		t.Errorf("got %+v", s)
	}
	// unless the album's artist is given
	s := m.edit(t, `"albumArtist": "Isis"`, 3).Songs[0]
	if s.Album.Name != "Sampler" || m.albumArtist(t, s.Album.ID) != "Isis" {
		t.Errorf("got %+v", s)
	}
	if exists(t, m.db, &Artist{}, m.various.ID) {
		t.Error("the emptied album artist is still there")
	}
	// a song on no album isn't put on one
	if s := m.edit(t, `"artist": "Isis"`, 4).Songs[0]; s.Album.ID != 0 {
		t.Errorf("got %+v", s)
	}
	// saying what's already so changes nothing
	m.db.Model(&Song{}).Where("id = ?", m.songs[0].ID).Update("mb_recording_id", "kept")
	m.edit(t, `"artist": "impavida", "album": "demo"`, 0)
	if count(t, m.db, &Song{}, "id = ? AND mb_recording_id = 'kept' AND album_id = ?", m.songs[0].ID, m.demo.ID) != 1 {
		t.Error("the song was changed")
	}
}

func TestAPIEditSongsErrors(t *testing.T) {
	m := newMistagged(t)
	id := fmt.Sprintf(`"%d"`, m.songs[0].ID)
	for _, bad := range []string{
		`{}`,
		`{"ids": [], "artist": "X"}`,
		`{"ids": [` + id + `]}`,
		`{"ids": [` + id + `], "artist": " "}`,
		`{"ids": [` + id + `], "album": "` + strings.Repeat("x", maxEditName+1) + `"}`,
		`{"ids": [` + id + `, "999"], "artist": "X"}`,
		`{"ids": [1], "artist": "X"}`,
	} {
		wantStatus(t, m.do(t, "POST", "/api/songs/edit", bad, nil), http.StatusBadRequest)
	}
	if count(t, m.db, &Artist{}, "name = 'X'") != 0 || count(t, m.db, &Song{}, "artist_id = ?", m.impavida.ID) != 5 {
		t.Error("a failed edit changed something")
	}
}

func TestAPINames(t *testing.T) {
	m := newMistagged(t)
	for _, name := range []string{"The Isis Band", "Isis", "ISIS Live", "100% Isis"} {
		m.db.Create(&Artist{Name: name})
	}
	m.db.Create(&Album{Name: "Demo", ArtistID: m.various.ID})
	for query, want := range map[string][]string{
		"kind=artist&q=isis":                    {"Isis", "ISIS Live", "100% Isis", "The Isis Band"},
		"kind=artist&q=" + url.QueryEscape("%"): {"100% Isis"},
		"kind=album&q=dem":                      {"Demo"},
		"kind=album&q=nope":                     {},
	} {
		var resp struct{ Names []string }
		wantStatus(t, m.do(t, "GET", "/api/names?"+query, "", &resp), 200)
		if !reflect.DeepEqual(resp.Names, want) {
			t.Errorf("%s: got %q, want %q", query, resp.Names, want)
		}
	}
	for _, bad := range []string{"", "?kind=artist", "?q=x", "?kind=tag&q=x"} {
		wantStatus(t, m.do(t, "GET", "/api/names"+bad, "", nil), 400)
	}
}
