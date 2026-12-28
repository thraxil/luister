package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
)

// library is a small seeded catalogue for API tests.
type library struct {
	db       *gorm.DB
	handler  http.Handler
	artist   Artist // "Autechre"
	album    Album  // "Amber" by Autechre, 1994
	foil     Song   // Amber track 1, has a file, tagged ambient + idm
	montreal Song   // Amber track 2, has a file
	noFile   Song   // by Autechre, on no album, no file
}

func newLibrary(t *testing.T) library {
	t.Helper()
	db := SetupTestDB(t)
	l := library{db: db, handler: NewServer(db).Routes()}
	year := Year{Year: "1994"}
	db.Create(&year)
	l.artist = Artist{Name: "Autechre"}
	db.Create(&l.artist)
	l.album = Album{Name: "Amber", ArtistID: l.artist.ID, YearID: year.ID}
	db.Create(&l.album)
	// created out of track order to check album ordering
	l.montreal = Song{Title: "Montreal", Track: 2, ArtistID: l.artist.ID, AlbumID: l.album.ID, YearID: year.ID}
	db.Create(&l.montreal)
	l.foil = Song{Title: "Foil", Track: 1, Rating: 4, ArtistID: l.artist.ID, AlbumID: l.album.ID, YearID: year.ID}
	db.Create(&l.foil)
	l.noFile = Song{Title: "Unreleased", ArtistID: l.artist.ID}
	db.Create(&l.noFile)
	db.Create(&File{SongID: l.foil.ID, Filename: "foil.mp3", Format: "ID3v2.3", Filetype: "MP3", Hash: "abc", Filesize: 1234})
	db.Create(&File{SongID: l.montreal.ID, Filename: "montreal.ogg", Hash: "def"})
	if err := NewServer(db).Store.SetSongTags(l.foil.ID, []string{"idm", "ambient"}); err != nil {
		t.Fatal(err)
	}
	return l
}

// do sends a request and decodes a JSON response into out (if not nil).
func (l library) do(t *testing.T, method, path, body string, out any) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	rr := httptest.NewRecorder()
	l.handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusNoContent && rr.Header().Get("Content-Type") != "application/json" {
		t.Errorf("%s %s: Content-Type %q, want application/json", method, path, rr.Header().Get("Content-Type"))
	}
	if out != nil {
		if err := json.Unmarshal(rr.Body.Bytes(), out); err != nil {
			t.Fatalf("%s %s: decoding %q: %v", method, path, rr.Body.String(), err)
		}
	}
	return rr
}

func wantStatus(t *testing.T, rr *httptest.ResponseRecorder, want int) {
	t.Helper()
	if rr.Code != want {
		t.Errorf("got status %d, want %d (body %s)", rr.Code, want, rr.Body.String())
	}
}

func songTitles(songs []songJSON) []string {
	out := make([]string, len(songs))
	for i, s := range songs {
		out[i] = s.Title
	}
	return out
}

func TestAPIIndex(t *testing.T) {
	l := newLibrary(t)
	l.db.Create(&Play{SongID: l.foil.ID})

	var resp struct {
		Stats       map[string]int64
		RecentPlays []playJSON
	}
	wantStatus(t, l.do(t, "GET", "/api/index", "", &resp), 200)

	want := map[string]int64{"songs": 3, "unratedSongs": 2, "artists": 1}
	if !reflect.DeepEqual(resp.Stats, want) {
		t.Errorf("stats: got %v, want %v", resp.Stats, want)
	}
	if len(resp.RecentPlays) != 1 || resp.RecentPlays[0].Song.Title != "Foil" || resp.RecentPlays[0].PlayedAt.IsZero() {
		t.Errorf("recentPlays: got %+v", resp.RecentPlays)
	}
}

func TestAPIRecentSongs(t *testing.T) {
	l := newLibrary(t)
	// created in this order, but give them distinct, out-of-id-order times
	now := time.Now()
	l.db.Model(&l.montreal).Update("created_at", now.Add(-time.Hour))
	l.db.Model(&l.foil).Update("created_at", now)
	l.db.Model(&l.noFile).Update("created_at", now.Add(-2*time.Hour))

	type page struct {
		Songs   []songJSON
		Page    int
		PerPage int
		Total   int64
	}
	var resp page
	wantStatus(t, l.do(t, "GET", "/api/songs", "", &resp), 200)
	if want := []string{"Foil", "Montreal", "Unreleased"}; !reflect.DeepEqual(songTitles(resp.Songs), want) {
		t.Errorf("got %v, want %v", songTitles(resp.Songs), want)
	}

	resp = page{}
	wantStatus(t, l.do(t, "GET", "/api/songs?page=2&perPage=2", "", &resp), 200)
	if want := []string{"Unreleased"}; !reflect.DeepEqual(songTitles(resp.Songs), want) {
		t.Errorf("page 2: got %v, want %v", songTitles(resp.Songs), want)
	}
	if resp.Page != 2 || resp.PerPage != 2 || resp.Total != 3 {
		t.Errorf("got page %d perPage %d total %d", resp.Page, resp.PerPage, resp.Total)
	}

	wantStatus(t, l.do(t, "GET", "/api/songs?page=0", "", nil), 400)
	wantStatus(t, l.do(t, "GET", "/api/songs?perPage=10000", "", nil), 400)
}

func TestAPISong(t *testing.T) {
	l := newLibrary(t)

	var got songDetailJSON
	wantStatus(t, l.do(t, "GET", "/api/songs/2", "", &got), 200)

	want := songDetailJSON{
		songJSON: songJSON{
			ID: l.foil.ID, Title: "Foil", Track: 1, Rating: 4,
			Artist:   refJSON{ID: l.artist.ID, Name: "Autechre"},
			Album:    refJSON{ID: l.album.ID, Name: "Amber"},
			AudioURL: "/file/abc/file.mp3",
		},
		Year:        "1994",
		Tags:        []string{"ambient", "idm"},
		RecentPlays: []time.Time{},
		File:        &fileJSON{Filename: "foil.mp3", Format: "ID3v2.3", Filetype: "MP3", Size: 1234},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

func TestAPISongWithoutFile(t *testing.T) {
	l := newLibrary(t)
	var got map[string]any
	l.do(t, "GET", "/api/songs/3", "", &got)
	if got["file"] != nil || got["audioUrl"] != "" {
		t.Errorf("file %v, audioUrl %v; want null and empty", got["file"], got["audioUrl"])
	}
	if tags, ok := got["tags"].([]any); !ok || len(tags) != 0 {
		t.Errorf("tags: got %v, want []", got["tags"])
	}
}

func TestAPINotFound(t *testing.T) {
	l := newLibrary(t)
	for _, path := range []string{
		"/api/songs/999", "/api/albums/999", "/api/artists/999", "/api/tags/nope",
		"/api/songs/abc", "/api/nothing",
	} {
		var body struct{ Error string }
		rr := l.do(t, "GET", path, "", &body)
		if rr.Code != 404 || body.Error != "not found" {
			t.Errorf("%s: got %d %+v, want 404 not found", path, rr.Code, body)
		}
	}
}

func TestAPIMethodNotAllowed(t *testing.T) {
	l := newLibrary(t)
	var body struct{ Error string }
	rr := l.do(t, "DELETE", "/api/songs/1", "", &body)
	if rr.Code != 405 || body.Error == "" {
		t.Errorf("got %d %+v, want 405 with an error", rr.Code, body)
	}
}

func TestAPIEditSong(t *testing.T) {
	l := newLibrary(t)

	var got songDetailJSON
	wantStatus(t, l.do(t, "PATCH", "/api/songs/2", `{"title": "Foil (remaster)"}`, &got), 200)
	if got.Title != "Foil (remaster)" || got.Album.Name != "Amber" {
		t.Errorf("got %+v", got)
	}

	for _, body := range []string{`{}`, `{"name": "x"}`, `not json`, `{"title": "a"} {}`} {
		wantStatus(t, l.do(t, "PATCH", "/api/songs/2", body, nil), 400)
	}
	wantStatus(t, l.do(t, "PATCH", "/api/songs/999", `{"title": "x"}`, nil), 404)
}

func TestAPISetSongTags(t *testing.T) {
	l := newLibrary(t)

	var got songDetailJSON
	wantStatus(t, l.do(t, "PUT", "/api/songs/2/tags", `{"tags": [" glitch ", "idm", "", "glitch"]}`, &got), 200)
	if want := []string{"glitch", "idm"}; !reflect.DeepEqual(got.Tags, want) {
		t.Errorf("got %v, want %v", got.Tags, want)
	}

	wantStatus(t, l.do(t, "PUT", "/api/songs/2/tags", `{"tags": []}`, &got), 200)
	if len(got.Tags) != 0 {
		t.Errorf("after clearing: got %v", got.Tags)
	}
	wantStatus(t, l.do(t, "PUT", "/api/songs/999/tags", `{"tags": ["x"]}`, nil), 404)
}

func TestAPISetRating(t *testing.T) {
	l := newLibrary(t)

	wantStatus(t, l.do(t, "PUT", "/api/songs/1/rating", `{"rating": 5}`, nil), 204)
	var song Song
	l.db.First(&song, l.montreal.ID)
	if song.Rating != 5 {
		t.Errorf("rating: got %d, want 5", song.Rating)
	}

	for _, body := range []string{`{"rating": 6}`, `{"rating": -1}`, `{}`, `{"rating": "5"}`} {
		wantStatus(t, l.do(t, "PUT", "/api/songs/1/rating", body, nil), 400)
	}
	wantStatus(t, l.do(t, "PUT", "/api/songs/999/rating", `{"rating": 3}`, nil), 404)
	if n := count(t, l.db, &Song{}, ""); n != 3 {
		t.Errorf("got %d songs, want 3", n)
	}
}

func TestAPIPlays(t *testing.T) {
	l := newLibrary(t)

	wantStatus(t, l.do(t, "POST", "/api/songs/1/plays", "", nil), 204)
	wantStatus(t, l.do(t, "POST", "/api/songs/999/plays", "", nil), 404)

	var resp struct{ Plays []playJSON }
	wantStatus(t, l.do(t, "GET", "/api/plays", "", &resp), 200)
	if len(resp.Plays) != 1 || resp.Plays[0].Song.Title != "Montreal" {
		t.Errorf("got %+v", resp.Plays)
	}
	wantStatus(t, l.do(t, "GET", "/api/plays?limit=0", "", nil), 400)
}

func TestAPIAlbum(t *testing.T) {
	l := newLibrary(t)

	var got albumDetailJSON
	wantStatus(t, l.do(t, "GET", "/api/albums/1", "", &got), 200)
	if got.Name != "Amber" || got.Year != "1994" || got.Artist.Name != "Autechre" {
		t.Errorf("got %+v", got.albumJSON)
	}
	if want := []string{"Foil", "Montreal"}; !reflect.DeepEqual(songTitles(got.Songs), want) {
		t.Errorf("songs: got %v, want %v (track order)", songTitles(got.Songs), want)
	}
}

func TestAPITagAlbum(t *testing.T) {
	l := newLibrary(t)

	var got albumDetailJSON
	wantStatus(t, l.do(t, "GET", "/api/albums/1", "", &got), 200)
	if want := []tagCountJSON{{"ambient", 1}, {"idm", 1}}; !reflect.DeepEqual(got.Tags, want) {
		t.Errorf("before: got %v, want %v", got.Tags, want)
	}

	// Foil already has idm, and keeps ambient; twice to check it's repeatable
	for range 2 {
		wantStatus(t, l.do(t, "POST", "/api/albums/1/tags", `{"tags": [" glitch ", "idm", ""]}`, &got), 200)
		if want := []tagCountJSON{{"ambient", 1}, {"glitch", 2}, {"idm", 2}}; !reflect.DeepEqual(got.Tags, want) {
			t.Errorf("got %v, want %v", got.Tags, want)
		}
	}

	// songs that aren't on the album are left alone
	song, err := NewServer(l.db).Store.Song(l.noFile.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(song.Tags) != 0 {
		t.Errorf("song on no album: got tags %v", song.Tags)
	}

	for _, body := range []string{`{}`, `{"tags": []}`, `{"tags": [" , "]}`} {
		wantStatus(t, l.do(t, "POST", "/api/albums/1/tags", body, nil), 400)
	}
	wantStatus(t, l.do(t, "POST", "/api/albums/999/tags", `{"tags": ["x"]}`, nil), 404)
	if n := count(t, l.db, &Tag{}, "name = 'x'"); n != 0 {
		t.Errorf("tagging a missing album created its tag")
	}
}

func TestAPIEditAlbumMerge(t *testing.T) {
	l := newLibrary(t)
	other := Album{Name: "Amber (CD2)", ArtistID: l.artist.ID}
	l.db.Create(&other)
	l.db.Create(&Song{Title: "Nine", Track: 3, ArtistID: l.artist.ID, AlbumID: other.ID})

	var got albumDetailJSON
	wantStatus(t, l.do(t, "PATCH", "/api/albums/2", `{"name": "Amber"}`, &got), 200)
	if got.ID != l.album.ID || len(got.Songs) != 3 {
		t.Errorf("got album %d with %d songs, want album %d with 3", got.ID, len(got.Songs), l.album.ID)
	}
}

func TestAPIArtists(t *testing.T) {
	l := newLibrary(t)
	for _, name := range []string{"aphex twin", "Boards of Canada", "Plaid"} {
		l.db.Create(&Artist{Name: name})
	}

	var resp struct {
		Artists []refJSON
		Page    int
		PerPage int
		Total   int64
	}
	wantStatus(t, l.do(t, "GET", "/api/artists?page=2&perPage=2", "", &resp), 200)
	names := []string{}
	for _, a := range resp.Artists {
		names = append(names, a.Name)
	}
	if want := []string{"Boards of Canada", "Plaid"}; !reflect.DeepEqual(names, want) {
		t.Errorf("got %v, want %v", names, want)
	}
	if resp.Page != 2 || resp.PerPage != 2 || resp.Total != 4 {
		t.Errorf("got page %d perPage %d total %d", resp.Page, resp.PerPage, resp.Total)
	}

	wantStatus(t, l.do(t, "GET", "/api/artists?page=0", "", nil), 400)
	wantStatus(t, l.do(t, "GET", "/api/artists?perPage=10000", "", nil), 400)
}

func TestAPIArtist(t *testing.T) {
	l := newLibrary(t)

	var got artistDetailJSON
	wantStatus(t, l.do(t, "GET", "/api/artists/1", "", &got), 200)
	if got.Name != "Autechre" || len(got.Albums) != 1 || got.Albums[0].Year != "1994" {
		t.Errorf("got %+v", got)
	}
	if len(got.Songs) != 3 || got.Songs[0].Title != "Foil" {
		t.Errorf("songs: got %v, want 3 with the best rated first", songTitles(got.Songs))
	}
}

func TestAPIArtistAlbumsByYear(t *testing.T) {
	l := newLibrary(t) // has Amber, 1994
	years := map[string]int{}
	for _, y := range []string{"1993", "1995", "0", ""} {
		year := Year{Year: y}
		l.db.Create(&year)
		years[y] = year.ID
	}
	for _, a := range []struct{ name, year string }{
		{"Tri Repetae", "1995"},
		{"Zero year", "0"},
		{"Incunabula", "1993"},
		{"anvil vapre", "1995"},
		{"Blank year", ""},
	} {
		l.db.Create(&Album{Name: a.name, ArtistID: l.artist.ID, YearID: years[a.year]})
	}
	l.db.Create(&Album{Name: "No year row", ArtistID: l.artist.ID})

	var got artistDetailJSON
	wantStatus(t, l.do(t, "GET", "/api/artists/1", "", &got), 200)
	names := []string{}
	for _, a := range got.Albums {
		names = append(names, a.Name)
	}
	want := []string{"Incunabula", "Amber", "anvil vapre", "Tri Repetae", "Blank year", "No year row", "Zero year"}
	if !reflect.DeepEqual(names, want) {
		t.Errorf("got %v, want %v", names, want)
	}
}

func TestAPIEditArtist(t *testing.T) {
	l := newLibrary(t)

	var got artistDetailJSON
	wantStatus(t, l.do(t, "PATCH", "/api/artists/1", `{"name": "Autechre"}`, &got), 200)
	if got.ID != l.artist.ID {
		t.Errorf("got artist %d, want %d", got.ID, l.artist.ID)
	}

	dupe := Artist{Name: "autechre"}
	l.db.Create(&dupe)
	l.db.Create(&Song{Title: "Bike", ArtistID: dupe.ID})
	wantStatus(t, l.do(t, "PATCH", "/api/artists/2", `{"name": "Autechre"}`, &got), 200)
	if got.ID != l.artist.ID || len(got.Songs) != 4 {
		t.Errorf("merge: got artist %d with %d songs, want %d with 4", got.ID, len(got.Songs), l.artist.ID)
	}
}

func TestAPISearch(t *testing.T) {
	l := newLibrary(t)
	l.db.Create(&Song{Title: "100% Wool"})

	var resp struct {
		Query   string
		Artists []refJSON
		Albums  []albumJSON
		Songs   []songJSON
	}
	wantStatus(t, l.do(t, "GET", "/api/search?q=AUTE", "", &resp), 200)
	if len(resp.Artists) != 1 || len(resp.Albums) != 0 || len(resp.Songs) != 0 {
		t.Errorf("q=AUTE: got %+v", resp)
	}

	wantStatus(t, l.do(t, "GET", "/api/search?q=amber", "", &resp), 200)
	if len(resp.Albums) != 1 || resp.Albums[0].Artist.Name != "Autechre" {
		t.Errorf("q=amber: got %+v", resp.Albums)
	}

	// LIKE wildcards in the query are matched literally
	wantStatus(t, l.do(t, "GET", "/api/search?q=%25", "", &resp), 200)
	if want := []string{"100% Wool"}; !reflect.DeepEqual(songTitles(resp.Songs), want) {
		t.Errorf("q=%%: got %v, want %v", songTitles(resp.Songs), want)
	}

	wantStatus(t, l.do(t, "GET", "/api/search?q=+", "", nil), 400)
}

func TestAPISearchFilename(t *testing.T) {
	l := newLibrary(t)
	// Second file on Foil so a query matching title and multiple files checks deduplication.
	l.db.Create(&File{SongID: l.foil.ID, Filename: "foil-alt.flac", Hash: "mno"})
	untitled := Song{Title: "Untitled", ArtistID: l.artist.ID}
	l.db.Create(&untitled)
	l.db.Create(&File{SongID: untitled.ID, Filename: "/music/Live_Session_100%.flac", Hash: "ghi"})
	other := Song{Title: "Other", ArtistID: l.artist.ID}
	l.db.Create(&other)
	l.db.Create(&File{SongID: other.ID, Filename: "/music/LiveXSession.flac", Hash: "jkl"})

	search := func(query string) []songJSON {
		t.Helper()
		var resp struct {
			Songs []songJSON
		}
		wantStatus(t, l.do(t, "GET", "/api/search?q="+query, "", &resp), 200)
		return resp.Songs
	}

	// Case-insensitive filename match when title does not match, with preloaded fields.
	songs := search("OGG")
	if want := []string{"Montreal"}; !reflect.DeepEqual(songTitles(songs), want) {
		t.Errorf("q=OGG: got %v, want %v", songTitles(songs), want)
	} else if songs[0].Artist.Name != "Autechre" || songs[0].Album.Name != "Amber" || songs[0].AudioURL != "/file/def/file.ogg" {
		t.Errorf("q=OGG: got unexpected fields %+v", songs[0])
	}

	// Ordered by song title.
	if got, want := songTitles(search("SESSION")), []string{"Other", "Untitled"}; !reflect.DeepEqual(got, want) {
		t.Errorf("q=SESSION: got %v, want %v", got, want)
	}

	// LIKE wildcards in filename queries are matched literally.
	if got, want := songTitles(search("_session")), []string{"Untitled"}; !reflect.DeepEqual(got, want) {
		t.Errorf("q=_session: got %v, want %v", got, want)
	}
	if got, want := songTitles(search("100%25.flac")), []string{"Untitled"}; !reflect.DeepEqual(got, want) {
		t.Errorf("q=100%%.flac: got %v, want %v", got, want)
	}

	// A song matching both title and multiple files appears once.
	if got, want := songTitles(search("foil")), []string{"Foil"}; !reflect.DeepEqual(got, want) {
		t.Errorf("q=foil: got %v, want %v", got, want)
	}
}

func TestAPIRandom(t *testing.T) {
	l := newLibrary(t)

	var resp struct{ Songs []songJSON }
	wantStatus(t, l.do(t, "GET", "/api/random?n=10", "", &resp), 200)
	if len(resp.Songs) != 2 {
		t.Errorf("got %v, want the 2 songs that have files", songTitles(resp.Songs))
	}
	for _, s := range resp.Songs {
		if s.AudioURL == "" {
			t.Errorf("%s has no audioUrl", s.Title)
		}
	}
	wantStatus(t, l.do(t, "GET", "/api/random?n=1000", "", nil), 400)
}

func TestAPIRandomByRating(t *testing.T) {
	l := newLibrary(t) // Foil is rated 4, Montreal unrated; both have files

	for _, tc := range []struct {
		query string
		want  []string
	}{
		{"rating=0", []string{"Montreal"}},
		{"rating=4", []string{"Foil"}},
		{"rating=5", []string{}},
		{"rating=", []string{"Foil", "Montreal"}},
	} {
		var resp struct{ Songs []songJSON }
		wantStatus(t, l.do(t, "GET", "/api/random?n=10&"+tc.query, "", &resp), 200)
		got := songTitles(resp.Songs)
		slices.Sort(got)
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.query, got, tc.want)
		}
	}
	for _, bad := range []string{"rating=6", "rating=-1", "rating=x"} {
		wantStatus(t, l.do(t, "GET", "/api/random?"+bad, "", nil), 400)
	}
}

func TestAPITags(t *testing.T) {
	l := newLibrary(t)
	l.db.Create(&Tag{Name: "Unused"})

	var resp struct {
		Tags []struct {
			Name  string
			Songs int
		}
	}
	wantStatus(t, l.do(t, "GET", "/api/tags", "", &resp), 200)
	got := []string{}
	for _, tag := range resp.Tags {
		got = append(got, tag.Name+":"+string(rune('0'+tag.Songs)))
	}
	if want := []string{"ambient:1", "idm:1", "Unused:0"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}

	var tag struct {
		Name  string
		Songs []songJSON
	}
	wantStatus(t, l.do(t, "GET", "/api/tags/idm", "", &tag), 200)
	if tag.Name != "idm" || !reflect.DeepEqual(songTitles(tag.Songs), []string{"Foil"}) {
		t.Errorf("got %+v", tag)
	}
}

// Rows from the CockroachDB days have ids around 3e17: too big for 31 bits,
// and for JavaScript numbers, so they travel as strings.
func TestAPIBigIDs(t *testing.T) {
	db := SetupTestDB(t)
	h := NewServer(db).Routes()
	const artistID, albumID, songID = 290158444372885505, 290215756517015553, 290215780405444609
	db.Create(&Artist{ID: artistID, Name: "Autechre"})
	db.Create(&Album{ID: albumID, Name: "Amber", ArtistID: artistID})
	db.Create(&Song{ID: songID, Title: "Foil", ArtistID: artistID, AlbumID: albumID})
	db.Create(&File{SongID: songID, Filename: "foil.mp3", Hash: "abc"})

	for _, path := range []string{
		"/api/artists/290158444372885505", "/api/albums/290215756517015553", "/api/songs/290215780405444609",
	} {
		rr := request(h, "GET", path)
		if rr.Code != 200 {
			t.Fatalf("GET %s: got %d %s", path, rr.Code, rr.Body.String())
		}
		// each response includes the artist, as the page or as a ref
		if !strings.Contains(rr.Body.String(), `"id":"290158444372885505"`) {
			t.Errorf("GET %s: artist id not sent as a string: %s", path, rr.Body.String())
		}
	}

	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest("PUT", "/api/songs/290215780405444609/rating", strings.NewReader(`{"rating": 4}`)))
	if rr.Code != 204 {
		t.Errorf("rating: got %d %s", rr.Code, rr.Body.String())
	}
	if rr := request(h, "POST", "/api/songs/290215780405444609/plays"); rr.Code != 204 {
		t.Errorf("play: got %d %s", rr.Code, rr.Body.String())
	}

	// only the canonical spelling of an id is accepted
	for _, path := range []string{"/api/songs/+290215780405444609", "/api/songs/0290215780405444609", "/api/songs/99999999999999999999"} {
		if rr := request(h, "GET", path); rr.Code != 404 {
			t.Errorf("GET %s: got %d, want 404", path, rr.Code)
		}
	}
}

func TestAPIArtistsByLetter(t *testing.T) {
	db := SetupTestDB(t)
	h := NewServer(db).Routes()
	for _, name := range []string{
		"Gas", "global communication", "Godspeed You! Black Emperor", "Autechre",
		"808 State", "!!!", "Émilie Simon", "", "¢ãíùóôïò",
	} {
		db.Create(&Artist{Name: name})
	}

	type page struct {
		Artists []refJSON
		Letter  string
		Page    int
		Total   int64
		Letters []struct {
			Letter string
			Count  int64
		}
	}
	get := func(query string) page {
		t.Helper()
		var p page
		rr := request(h, "GET", "/api/artists"+query)
		if rr.Code != 200 {
			t.Fatalf("%s: got %d %s", query, rr.Code, rr.Body.String())
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	names := func(p page) []string {
		out := []string{}
		for _, a := range p.Artists {
			out = append(out, a.Name)
		}
		return out
	}

	g := get("?letter=g")
	if want := []string{"Gas", "global communication", "Godspeed You! Black Emperor"}; !reflect.DeepEqual(names(g), want) {
		t.Errorf("letter=g: got %v, want %v", names(g), want)
	}
	if g.Letter != "G" || g.Total != 3 {
		t.Errorf("letter=g: got letter %q total %d, want G and 3", g.Letter, g.Total)
	}

	// which names are under "#" (their order depends on the collation)
	other := names(get("?letter=%23"))
	slices.Sort(other)
	if want := []string{"", "!!!", "808 State", "¢ãíùóôïò", "Émilie Simon"}; !reflect.DeepEqual(other, want) {
		t.Errorf("letter=#: got %q, want %q", other, want)
	}

	// the counts cover all 27 entries and agree with the filters
	all := get("")
	if all.Total != 9 || len(all.Letters) != 27 {
		t.Fatalf("got total %d and %d letters, want 9 and 27", all.Total, len(all.Letters))
	}
	counts := map[string]int64{}
	var sum int64
	for _, l := range all.Letters {
		counts[l.Letter] = l.Count
		sum += l.Count
	}
	if counts["A"] != 1 || counts["G"] != 3 || counts["#"] != 5 || counts["Z"] != 0 || sum != 9 {
		t.Errorf("counts: %v", all.Letters)
	}
	if all.Letters[0].Letter != "A" || all.Letters[26].Letter != "#" {
		t.Errorf("letters out of order: %v", all.Letters)
	}

	// pages within a letter
	p2 := get("?letter=G&page=2&perPage=2")
	if want := []string{"Godspeed You! Black Emperor"}; !reflect.DeepEqual(names(p2), want) || p2.Total != 3 {
		t.Errorf("letter=G page 2: got %v (total %d)", names(p2), p2.Total)
	}

	for _, bad := range []string{"?letter=GG", "?letter=1", "?letter=%C3%89", "?letter=*"} {
		if rr := request(h, "GET", "/api/artists"+bad); rr.Code != 400 {
			t.Errorf("%s: got %d, want 400", bad, rr.Code)
		}
	}
}
