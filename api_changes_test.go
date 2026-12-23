package main

import (
	"context"
	"strconv"
	"strings"
	"testing"
)

type changesPage struct {
	Changes []changeJSON
	Total   int64
}

type undoResponse struct {
	Changes []changeJSON
	Errors  map[string]string
}

// enrichedCelestial is the Celestial library after enrichment, with an API
// to it. Its changes: album year and name, the artist's name, and the
// songs' years, track numbers and some titles.
func enrichedCelestial(t *testing.T, albumName string) (celestialLibrary, library) {
	t.Helper()
	l := newCelestialLibrary(t, albumName)
	mb, _ := newTestMusicBrainz(t, &fakeMusicBrainz{search: "search-isis-celestial.json", release: "release-isis-celestial.json"})
	if _, err := enrich(context.Background(), l.db, enrichSources{mb: mb}, 0, t.Logf); err != nil {
		t.Fatal(err)
	}
	return l, library{db: l.db, handler: NewServer(l.db).Routes()}
}

// findChange finds a change by what it changed.
func findChange(t *testing.T, api library, kind, field, oldValue string) changeJSON {
	t.Helper()
	var p changesPage
	wantStatus(t, api.do(t, "GET", "/api/changes?status=all&kind="+kind+"&field="+field, "", &p), 200)
	for _, c := range p.Changes {
		if c.OldValue == oldValue {
			return c
		}
	}
	t.Fatalf("no %s %s change from %q", kind, field, oldValue)
	return changeJSON{}
}

func undoChanges(t *testing.T, api library, ids ...int64) undoResponse {
	t.Helper()
	quoted := make([]string, len(ids))
	for i, id := range ids {
		quoted[i] = `"` + strconv.FormatInt(id, 10) + `"`
	}
	var resp undoResponse
	wantStatus(t, api.do(t, "POST", "/api/changes/undo", `{"ids": [`+strings.Join(quoted, ",")+`]}`, &resp), 200)
	return resp
}

func TestAPIChangesList(t *testing.T) {
	l, api := enrichedCelestial(t, "Celestial [Remastered]")
	album, artist := strconv.Itoa(l.album.ID), strconv.Itoa(l.artist.ID)

	for query, want := range map[string]int64{
		"":                           30,
		"?field=title":               5,
		"?kind=artist":               1,
		"?kind=album&field=year":     1,
		"?album=" + album:            30,
		"?artist=" + artist:          30,
		"?album=" + strconv.Itoa(99): 0,
		"?status=undone":             0,
		"?status=all":                30,
	} {
		var p changesPage
		wantStatus(t, api.do(t, "GET", "/api/changes"+query, "", &p), 200)
		if p.Total != want {
			t.Errorf("%q: total %d, want %d", query, p.Total, want)
		}
	}

	var p changesPage
	wantStatus(t, api.do(t, "GET", "/api/changes?perPage=3&page=2", "", &p), 200)
	if len(p.Changes) != 3 || p.Total != 30 {
		t.Errorf("page 2 of 3: got %d of %d", len(p.Changes), p.Total)
	}
	c := p.Changes[0]
	if c.Object == nil || c.Album == nil || c.Album.Name != "Celestial" || c.Artist == nil || c.Artist.ID != l.artist.ID ||
		c.SourceURL != "https://musicbrainz.org/release/580f283b-4681-3364-ae35-92a85c59326a" || !c.Undoable || c.Current != c.NewValue {
		t.Errorf("got %+v", c)
	}

	for _, bad := range []string{"?field=colour", "?kind=label", "?status=maybe", "?album=x", "?perPage=1000"} {
		wantStatus(t, api.do(t, "GET", "/api/changes"+bad, "", nil), 400)
	}
}

func TestAPIUndoChanges(t *testing.T) {
	l, api := enrichedCelestial(t, "Celestial [Remastered]")

	title := findChange(t, api, "song", "title", "SNGL-02")
	year := findChange(t, api, "album", "year", "2001")
	name := findChange(t, api, "album", "name", "Celestial [Remastered]")
	resp := undoChanges(t, api, title.ID, year.ID, name.ID)
	if len(resp.Errors) != 0 || len(resp.Changes) != 3 {
		t.Fatalf("got %+v", resp)
	}
	for _, c := range resp.Changes {
		if c.UndoneAt == nil || c.Undoable || c.Current != c.OldValue {
			t.Errorf("after undo: %+v", c)
		}
	}
	var song Song
	l.db.First(&song, title.Object.ID)
	var album Album
	l.db.Preload("Year").First(&album, l.album.ID)
	if song.Title != "SNGL-02" || album.Year.Year != "2001" || album.Name != "Celestial [Remastered]" {
		t.Errorf("song %q, album %q %q", song.Title, album.Name, album.Year.Year)
	}

	// undone changes leave the default list, and undoing again is harmless
	var p changesPage
	wantStatus(t, api.do(t, "GET", "/api/changes", "", &p), 200)
	if p.Total != 27 {
		t.Errorf("active changes: %d, want 27", p.Total)
	}
	wantStatus(t, api.do(t, "GET", "/api/changes?status=undone", "", &p), 200)
	if p.Total != 3 {
		t.Errorf("undone changes: %d, want 3", p.Total)
	}
	if resp := undoChanges(t, api, title.ID); len(resp.Errors) != 0 {
		t.Errorf("undoing again: %v", resp.Errors)
	}

	// enrichment doesn't make them again
	l.db.Where("1 = 1").Delete(&AlbumLookup{})
	mb, _ := newTestMusicBrainz(t, &fakeMusicBrainz{search: "search-isis-celestial.json", release: "release-isis-celestial.json"})
	stats, err := enrich(context.Background(), l.db, enrichSources{mb: mb}, 0, t.Logf)
	if err != nil || stats.Matched != 1 {
		t.Fatalf("re-enrich: %+v %v", stats, err)
	}
	l.db.First(&song, title.Object.ID)
	l.db.Preload("Year").First(&album, l.album.ID)
	if song.Title != "SNGL-02" || album.Year.Year != "2001" || album.Name != "Celestial [Remastered]" {
		t.Errorf("re-enrich redid undone changes: song %q, album %q %q", song.Title, album.Name, album.Year.Year)
	}
	if stats.Changes != 0 {
		t.Errorf("re-enrich made %d changes", stats.Changes)
	}
}

func TestAPIUndoChangesThatCantBe(t *testing.T) {
	l, api := enrichedCelestial(t, "Celestial")

	// the field changed again since
	track := findChange(t, api, "song", "track", "0")
	l.db.Model(&Song{}).Where("id = ?", track.Object.ID).Update("track", 42)
	// another artist took the old name
	artist := findChange(t, api, "artist", "name", "ISIS")
	l.db.Create(&Artist{Name: "ISIS"})

	resp := undoChanges(t, api, track.ID, artist.ID, 999)
	want := map[string]string{
		strconv.FormatInt(track.ID, 10):  `It has changed since, to "42".`,
		strconv.FormatInt(artist.ID, 10): `Another artist is already called "ISIS".`,
		"999":                            "No such change.",
	}
	for id, msg := range want {
		if resp.Errors[id] != msg {
			t.Errorf("%s: got %q, want %q", id, resp.Errors[id], msg)
		}
	}
	for _, c := range resp.Changes {
		if c.UndoneAt != nil {
			t.Errorf("%s %s was undone", c.Kind, c.Field)
		}
	}
	if c := findChange(t, api, "song", "track", "0"); c.Undoable || c.Reason == "" {
		t.Errorf("the list should say it can't be undone: %+v", c)
	}

	for _, bad := range []string{`{}`, `{"ids": []}`, `{"ids": [1]}`, `{"ids": ["x"]}`} {
		wantStatus(t, api.do(t, "POST", "/api/changes/undo", bad, nil), 400)
	}
}

func TestAPIUndoMergedAlbum(t *testing.T) {
	l := newCelestialLibrary(t, "Celestial (Remastered 2004)")
	existing := Album{ID: bigID + 100, Name: "Celestial", ArtistID: l.artist.ID}
	l.db.Create(&existing)
	l.db.Create(&AlbumLookup{AlbumID: existing.ID, Status: lookupNoMatch})
	mb, _ := newTestMusicBrainz(t, &fakeMusicBrainz{search: "search-isis-celestial.json", release: "release-isis-celestial.json"})
	if _, err := enrich(context.Background(), l.db, enrichSources{mb: mb}, 0, t.Logf); err != nil {
		t.Fatal(err)
	}
	api := library{db: l.db, handler: NewServer(l.db).Routes()}

	merged := findChange(t, api, "album", "merged_into", "")
	name := findChange(t, api, "album", "name", "Celestial (Remastered 2004)")
	if merged.Undoable || merged.Reason != "Merges can't be undone." {
		t.Errorf("merge: %+v", merged)
	}
	if name.Undoable || name.Object != nil || name.Album != nil || !strings.Contains(name.Reason, "merged") {
		t.Errorf("name of the merged album: %+v", name)
	}
	resp := undoChanges(t, api, merged.ID, name.ID)
	if len(resp.Errors) != 2 {
		t.Errorf("got %v", resp.Errors)
	}
}
