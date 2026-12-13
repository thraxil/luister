package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/gorilla/mux"
)

// serve runs handler on a request with the given method, mux vars and form
// values.
func serve(handler http.HandlerFunc, method string, vars map[string]string, form url.Values) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req = mux.SetURLVars(req, vars)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	return rr
}

func TestRatingHandlerMissingSong(t *testing.T) {
	db := SetupTestDB(t)
	s := Server{DB: db}

	rr := serve(s.RatingHandler, "POST", map[string]string{"song": "999"}, url.Values{"rating": {"4"}})

	if rr.Code != http.StatusNotFound {
		t.Errorf("got status %d, want 404", rr.Code)
	}
	if n := count(t, db, &Song{}, ""); n != 0 {
		t.Errorf("rating a missing song created %d songs", n)
	}
}

func TestRatingHandlerRejectsOutOfRange(t *testing.T) {
	db := SetupTestDB(t)
	song := Song{Title: "x", Rating: 3}
	db.Create(&song)
	s := Server{DB: db}

	for _, rating := range []string{"6", "-1", "five", ""} {
		rr := serve(s.RatingHandler, "POST", map[string]string{"song": "1"}, url.Values{"rating": {rating}})
		if rr.Code != http.StatusBadRequest {
			t.Errorf("rating %q: got status %d, want 400", rating, rr.Code)
		}
	}
	var stored Song
	db.First(&stored, song.ID)
	if stored.Rating != 3 {
		t.Errorf("rating changed to %d", stored.Rating)
	}
}

func TestPlayHandlerMissingSong(t *testing.T) {
	db := SetupTestDB(t)
	s := Server{DB: db}

	rr := serve(s.PlayHandler, "POST", map[string]string{"song": "999"}, nil)

	if rr.Code != http.StatusNotFound {
		t.Errorf("got status %d, want 404", rr.Code)
	}
	if n := count(t, db, &Play{}, ""); n != 0 {
		t.Errorf("recorded %d plays of a missing song", n)
	}
}

func TestRandomSkipsSongsWithoutFiles(t *testing.T) {
	db := SetupTestDB(t)
	db.Create(&Song{Title: "no file"})
	s := Server{DB: db}

	rr := serve(s.SingleRandomHandler, "GET", nil, nil)
	if rr.Code != http.StatusNotFound {
		t.Errorf("single random: got status %d, want 404", rr.Code)
	}

	playable := Song{Title: "has file"}
	db.Create(&playable)
	db.Create(&File{Filename: "a.mp3", SongID: playable.ID})

	rr = serve(s.RandomPlaylistHandler, "GET", nil, nil)
	var resp struct{ Songs []randomSong }
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Songs) != 1 || resp.Songs[0].Title != "has file" {
		t.Errorf("got %+v, want only the song with a file", resp.Songs)
	}
}

func TestTagAPIHandlerMissingTag(t *testing.T) {
	s := Server{DB: SetupTestDB(t)}
	rr := serve(s.TagAPIHandler, "GET", map[string]string{"tag": "nope"}, nil)
	if rr.Code != http.StatusNotFound {
		t.Errorf("got status %d, want 404", rr.Code)
	}
}

func TestTagSongHandlerReplacesTags(t *testing.T) {
	db := SetupTestDB(t)
	song := Song{Title: "x"}
	db.Create(&song)
	s := Server{DB: db}
	vars := map[string]string{"song": "1"}

	tagNames := func() []string {
		var names []string
		db.Table("tags").Joins("JOIN song_tags ON song_tags.tag_id = tags.id").
			Where("song_tags.song_id = ?", song.ID).Order("tags.name").Pluck("tags.name", &names)
		return names
	}

	serve(s.TagSongHandler, "POST", vars, url.Values{"tags": {"ambient, idm"}})
	if got, want := tagNames(), []string{"ambient", "idm"}; !reflect.DeepEqual(got, want) {
		t.Errorf("after first edit: got %v, want %v", got, want)
	}

	rr := serve(s.TagSongHandler, "POST", vars, url.Values{"tags": {"idm, glitch"}})
	if rr.Code != http.StatusFound {
		t.Errorf("got status %d, want 302", rr.Code)
	}
	if got, want := tagNames(), []string{"glitch", "idm"}; !reflect.DeepEqual(got, want) {
		t.Errorf("after second edit: got %v, want %v", got, want)
	}

	serve(s.TagSongHandler, "POST", vars, url.Values{"tags": {""}})
	if got := tagNames(); len(got) != 0 {
		t.Errorf("after clearing: got %v", got)
	}
	if n := count(t, db, &Tag{}, "name = ?", ""); n != 0 {
		t.Errorf("created an empty tag")
	}
}

func TestEditArtistHandlerUnchangedName(t *testing.T) {
	db := SetupTestDB(t)
	artist := Artist{Name: "Autechre"}
	db.Create(&artist)
	s := Server{DB: db}

	rr := serve(s.EditArtistHandler, "POST", map[string]string{"artist": "1"}, url.Values{"name": {"Autechre"}})

	if rr.Code != http.StatusFound || rr.Header().Get("Location") != "/ar/1/" {
		t.Errorf("got %d to %q, want 302 to /ar/1/", rr.Code, rr.Header().Get("Location"))
	}
	if n := count(t, db, &Artist{}, ""); n != 1 {
		t.Errorf("artist was deleted")
	}
}

func TestDetailPagesMissingRecords(t *testing.T) {
	s := Server{DB: SetupTestDB(t)}
	cases := []struct {
		name    string
		handler http.HandlerFunc
		vars    map[string]string
	}{
		{"song", s.SongHandler, map[string]string{"song": "1"}},
		{"album", s.AlbumHandler, map[string]string{"album": "1"}},
		{"artist", s.ArtistHandler, map[string]string{"artist": "1"}},
		{"tag", s.TagHandler, map[string]string{"tag": "nope"}},
	}
	for _, c := range cases {
		if rr := serve(c.handler, "GET", c.vars, nil); rr.Code != http.StatusNotFound {
			t.Errorf("%s: got status %d, want 404", c.name, rr.Code)
		}
	}
}
