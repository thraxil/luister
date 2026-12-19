package main

import (
	"reflect"
	"strconv"
	"testing"
)

// bigID is the size of the ids in production, past 2^53.
const bigID = 290158444372885505

func TestAPIPlaylists(t *testing.T) {
	l := newLibrary(t)
	big := Song{ID: bigID, Title: "Big", ArtistID: l.artist.ID}
	l.db.Create(&big)
	foil, montreal, bigS := strconv.Itoa(l.foil.ID), strconv.Itoa(l.montreal.ID), strconv.Itoa(bigID)

	// create, with a song twice
	var created playlistDetailJSON
	body := `{"name": "  Mix  ", "songs": ["` + bigS + `", "` + foil + `", "` + bigS + `"]}`
	wantStatus(t, l.do(t, "POST", "/api/playlists", body, &created), 201)
	if created.Name != "Mix" {
		t.Errorf("name: got %q, want it trimmed", created.Name)
	}
	if got, want := songTitles(created.Songs), []string{"Big", "Foil", "Big"}; !reflect.DeepEqual(got, want) {
		t.Errorf("songs: got %v, want %v", got, want)
	}
	if created.Songs[0].ID != bigID {
		t.Errorf("big song id: got %d", created.Songs[0].ID)
	}
	path := "/api/playlists/" + strconv.Itoa(created.ID)

	var empty playlistDetailJSON
	wantStatus(t, l.do(t, "POST", "/api/playlists", `{"name": "Another"}`, &empty), 201)
	if len(empty.Songs) != 0 {
		t.Errorf("got %v, want no songs", songTitles(empty.Songs))
	}

	// list, by name
	var list struct{ Playlists []playlistJSON }
	wantStatus(t, l.do(t, "GET", "/api/playlists", "", &list), 200)
	if len(list.Playlists) != 2 || list.Playlists[0].Name != "Another" || list.Playlists[1].SongCount != 3 {
		t.Errorf("got %+v", list.Playlists)
	}

	// rename
	var got playlistDetailJSON
	wantStatus(t, l.do(t, "PATCH", path, `{"name": "Renamed"}`, &got), 200)
	if got.Name != "Renamed" || len(got.Songs) != 3 {
		t.Errorf("got %+v", got)
	}

	// replace, then append
	wantStatus(t, l.do(t, "PUT", path+"/songs", `{"songs": ["`+montreal+`", "`+foil+`"]}`, &got), 200)
	if want := []string{"Montreal", "Foil"}; !reflect.DeepEqual(songTitles(got.Songs), want) {
		t.Errorf("after PUT: got %v, want %v", songTitles(got.Songs), want)
	}
	wantStatus(t, l.do(t, "POST", path+"/songs", `{"songs": ["`+montreal+`"]}`, &got), 200)
	if want := []string{"Montreal", "Foil", "Montreal"}; !reflect.DeepEqual(songTitles(got.Songs), want) {
		t.Errorf("after append: got %v, want %v", songTitles(got.Songs), want)
	}
	wantStatus(t, l.do(t, "PUT", path+"/songs", `{"songs": []}`, &got), 200)
	if len(got.Songs) != 0 {
		t.Errorf("after emptying: got %v", songTitles(got.Songs))
	}
	wantStatus(t, l.do(t, "POST", path+"/songs", `{"songs": ["`+foil+`"]}`, &got), 200)
	if want := []string{"Foil"}; !reflect.DeepEqual(songTitles(got.Songs), want) {
		t.Errorf("appending to an empty playlist: got %v, want %v", songTitles(got.Songs), want)
	}

	// delete
	wantStatus(t, l.do(t, "DELETE", path, "", nil), 204)
	wantStatus(t, l.do(t, "GET", path, "", nil), 404)
	wantStatus(t, l.do(t, "DELETE", path, "", nil), 404)
	var left int64
	l.db.Model(&PlaylistSong{}).Where("playlist_id = ?", created.ID).Count(&left)
	if left != 0 {
		t.Errorf("%d songs left behind in the deleted playlist", left)
	}
}

func TestAPIPlaylistBigID(t *testing.T) {
	l := newLibrary(t)
	l.db.Create(&Playlist{ID: bigID, Name: "Big"})
	path := "/api/playlists/" + strconv.Itoa(bigID)

	var got playlistDetailJSON
	wantStatus(t, l.do(t, "POST", path+"/songs", `{"songs": ["`+strconv.Itoa(l.foil.ID)+`"]}`, &got), 200)
	if got.ID != bigID || len(got.Songs) != 1 {
		t.Errorf("got %+v", got)
	}
}

func TestAPIPlaylistErrors(t *testing.T) {
	l := newLibrary(t)
	foil := strconv.Itoa(l.foil.ID)
	var p playlistDetailJSON
	wantStatus(t, l.do(t, "POST", "/api/playlists", `{"name": "Mix", "songs": ["`+foil+`"]}`, &p), 201)
	path := "/api/playlists/" + strconv.Itoa(p.ID)

	for _, tc := range []struct{ method, path, body string }{
		{"POST", "/api/playlists", `{}`},
		{"POST", "/api/playlists", `{"name": "  "}`},
		{"POST", "/api/playlists", `{"name": "Mix", "songs": ["999"]}`},
		{"POST", "/api/playlists", `{"name": "Mix", "songs": [2]}`},
		{"POST", "/api/playlists", `{"name": "Mix", "songs": ["02"]}`},
		{"PATCH", path, `{"name": ""}`},
		{"PUT", path + "/songs", `{}`},
		{"PUT", path + "/songs", `{"songs": ["` + foil + `", "999"]}`},
		{"POST", path + "/songs", `{"songs": ["999"]}`},
	} {
		rr := l.do(t, tc.method, tc.path, tc.body, nil)
		if rr.Code != 400 {
			t.Errorf("%s %s %s: got %d, want 400", tc.method, tc.path, tc.body, rr.Code)
		}
	}

	// failed changes leave the playlist alone
	var got playlistDetailJSON
	wantStatus(t, l.do(t, "GET", path, "", &got), 200)
	if got.Name != "Mix" || !reflect.DeepEqual(songTitles(got.Songs), []string{"Foil"}) {
		t.Errorf("got %+v", got)
	}

	missing := "/api/playlists/999"
	wantStatus(t, l.do(t, "GET", missing, "", nil), 404)
	wantStatus(t, l.do(t, "PATCH", missing, `{"name": "x"}`, nil), 404)
	wantStatus(t, l.do(t, "PUT", missing+"/songs", `{"songs": []}`, nil), 404)
	wantStatus(t, l.do(t, "POST", missing+"/songs", `{"songs": []}`, nil), 404)
}

func TestAPIPlaylistLeavesOutDeletedSongs(t *testing.T) {
	l := newLibrary(t)
	body := `{"name": "Mix", "songs": ["` + strconv.Itoa(l.foil.ID) + `", "` + strconv.Itoa(l.montreal.ID) + `"]}`
	var p playlistDetailJSON
	wantStatus(t, l.do(t, "POST", "/api/playlists", body, &p), 201)
	l.db.Delete(&Song{}, l.foil.ID)

	var got playlistDetailJSON
	wantStatus(t, l.do(t, "GET", "/api/playlists/"+strconv.Itoa(p.ID), "", &got), 200)
	if want := []string{"Montreal"}; !reflect.DeepEqual(songTitles(got.Songs), want) {
		t.Errorf("got %v, want %v", songTitles(got.Songs), want)
	}
	var list struct{ Playlists []playlistJSON }
	wantStatus(t, l.do(t, "GET", "/api/playlists", "", &list), 200)
	if list.Playlists[0].SongCount != 1 {
		t.Errorf("count: got %d, want 1", list.Playlists[0].SongCount)
	}
}
