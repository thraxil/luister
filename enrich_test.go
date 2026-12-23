package main

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"reflect"
	"strconv"
	"sync"
	"testing"

	"gorm.io/gorm"
)

func TestCleanAlbumName(t *testing.T) {
	for in, want := range map[string]string{
		"Anhedonia leprous souls (Demo)": "Anhedonia leprous souls",
		"Born With Lucifer's Mark MCD":   "Born With Lucifer's Mark",
		`Tapping The Vein 7"`:            "Tapping The Vein",
		"Laibach Remixes [EP]":           "Laibach Remixes",
		"Road to Ruin [Expanded]":        "Road to Ruin",
		"Live At CBGB's (Disc 2)":        "Live At CBGB's",
		"Discus LP":                      "Discus",
		"2009 - Black Pyramid":           "Black Pyramid",
		"Salt EP":                        "Salt",
		"Celestial (Remastered 2004)":    "Celestial",
		"Tortoise EP (Demo)":             "Tortoise",
		// left alone
		"Live Evil":             "Live Evil",
		"1984":                  "1984",
		"EP":                    "EP",
		"Celestial (The Tower)": "Celestial (The Tower)",
	} {
		if got := cleanAlbumName(in); got != want {
			t.Errorf("cleanAlbumName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNormKey(t *testing.T) {
	same := [][2]string{
		{"The Teenagers", "teenagers"},
		{"Émilie Simon", "emilie simon"},
		{"Me First & the Gimme Gimmes", "Me First and the Gimme Gimmes"},
		{"C.F.T.", "CFT"},
	}
	for _, p := range same {
		if normKey(p[0]) != normKey(p[1]) {
			t.Errorf("%q and %q should compare equal: %q, %q", p[0], p[1], normKey(p[0]), normKey(p[1]))
		}
	}
	if normKey("شب بی پایان") == "" {
		t.Error("letters from other scripts should be kept")
	}
}

// TestNormKeyConcurrently is for the race detector.
func TestNormKeyConcurrently(t *testing.T) {
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 200 {
				if got := normKey("Émilie Simon"); got != "emiliesimon" {
					t.Errorf("got %q", got)
				}
			}
		})
	}
	wg.Wait()
}

func TestTitleSimilarity(t *testing.T) {
	for _, c := range []struct {
		a, b  string
		match bool
	}{
		{"Glisten", "Glisten", true},
		{"SNGL-02", "SGNL>02", true}, // a swapped pair of letters
		{"SNGL-04 (End Transmission)", "SGNL>04 (End Transmission)", true},
		{"C.F.T.", "C.F.T. (New Circuitry and Continued Evolution)", true},
		{"SNGL-02", "SGNL>03", false},
		{"Glisten", "Gentle Time", false},
		{"", "", false},
	} {
		if got := titleSimilarity(c.a, c.b) >= minTitleSimilarity; got != c.match {
			t.Errorf("%q ~ %q: got %v (%.2f), want %v", c.a, c.b, got, titleSimilarity(c.a, c.b), c.match)
		}
	}
}

func TestBetterYear(t *testing.T) {
	for _, c := range []struct {
		ours, theirs string
		want         bool
	}{
		{"0", "1998", true},
		{"", "1998", true},
		{"2001", "2000", true},  // an earlier first release
		{"2001", "2013", false}, // MusicBrainz only has a reissue
		{"2001", "2001", false},
		{"0", "", false},
	} {
		if got := betterYear(c.ours, c.theirs); got != c.want {
			t.Errorf("betterYear(%q, %q) = %v, want %v", c.ours, c.theirs, got, c.want)
		}
	}
}

func TestBetterTitle(t *testing.T) {
	for _, c := range []struct {
		ours, theirs string
		want         bool
	}{
		{"Pillar Of The Sun", "Pillar of the Sun", true},
		{"Fygenstream", "Fyrgenstréam", true},
		{"C.F.T.", "C.F.T. (New Circuitry and Continued Evolution)", true},
		{"", "Swarm Reigns (Down)", true},
		// ours says more
		{"In Cold Empty Darkness (live)", "In Cold Empty Darkness", false},
		{"Glacial Darkness (Astrofaes Cover)", "Glacial Darkness", false},
		// placeholders
		{"Untitled", "[untitled]", false},
		{"", "[unknown]", false},
		{"Glisten", "Glisten", false},
	} {
		if got := betterTitle(c.ours, c.theirs); got != c.want {
			t.Errorf("betterTitle(%q, %q) = %v, want %v", c.ours, c.theirs, got, c.want)
		}
	}
}

func loadRelease(t *testing.T, file string) mbRelease {
	t.Helper()
	data, err := os.ReadFile("testdata/musicbrainz/" + file)
	if err != nil {
		t.Fatal(err)
	}
	var rel mbRelease
	if err := json.Unmarshal(data, &rel); err != nil {
		t.Fatal(err)
	}
	return rel
}

// Our tags for Isis's Celestial, as they are in the library: no track
// numbers, "SNGL" for "SGNL", and one title cut short.
var celestialTitles = []string{
	"Deconstructing Towers", "SNGL-02", "SNGL-03", "Swarm Reigns (Down)", "Glisten", "Gentle Time",
	"Celestial (The Tower)", "Collapse and Crush", "SNGL-04 (End Transmission)", "C.F.T.", "SNGL-01",
}

func TestMatchTracks(t *testing.T) {
	rel := loadRelease(t, "release-isis-celestial.json")
	songs := make([]Song, len(celestialTitles))
	for i, title := range celestialTitles {
		songs[i] = Song{ID: i + 1, Title: title}
	}
	m := matchTracks(songs, rel)
	if !m.good() || len(m.Tracks) != 11 {
		t.Fatalf("matched %d of 11: %+v", len(m.Tracks), m.Tracks)
	}
	got := map[string]int{}
	for _, tr := range m.Tracks {
		got[songs[tr.SongID-1].Title] = tr.Position
	}
	want := map[string]int{"SNGL-01": 1, "SNGL-02": 5, "C.F.T.": 9, "Gentle Time": 10, "SNGL-04 (End Transmission)": 11}
	for title, pos := range want {
		if got[title] != pos {
			t.Errorf("%s: track %d, want %d", title, got[title], pos)
		}
	}

	// a few of the album's songs are enough; a stranger isn't
	if m := matchTracks([]Song{{ID: 1, Title: "Glisten"}}, rel); !m.good() {
		t.Error("one song of the album should match")
	}
	if m := matchTracks([]Song{{ID: 1, Title: "Glisten"}, {ID: 2, Title: "Paper Tiger"}, {ID: 3, Title: "Weight"}}, rel); m.good() {
		t.Error("an album with mostly other songs shouldn't match")
	}

	// songs with no title are matched by track number
	m = matchTracks([]Song{{ID: 1, Title: "Glisten"}, {ID: 2, Track: 4}}, rel)
	if len(m.Tracks) != 2 || m.Tracks[1].Title != "Swarm Reigns (Down)" || !m.Tracks[1].ByPosition {
		t.Errorf("got %+v", m.Tracks)
	}
}

// celestialLibrary is Isis's Celestial as it is in the library, with ids
// like production's.
type celestialLibrary struct {
	db     *gorm.DB
	artist Artist
	album  Album
	songs  []Song
}

func newCelestialLibrary(t *testing.T, albumName string) celestialLibrary {
	t.Helper()
	db := SetupTestDB(t)
	year := Year{Year: "2001"}
	db.Create(&year)
	l := celestialLibrary{db: db}
	l.artist = Artist{ID: bigID, Name: "ISIS"}
	db.Create(&l.artist)
	l.album = Album{ID: bigID + 1, Name: albumName, ArtistID: l.artist.ID, YearID: year.ID}
	db.Create(&l.album)
	for i, title := range celestialTitles {
		s := Song{ID: bigID + 10 + i, Title: title, ArtistID: l.artist.ID, AlbumID: l.album.ID, YearID: year.ID}
		db.Create(&s)
		l.songs = append(l.songs, s)
	}
	return l
}

func TestEnrichCelestial(t *testing.T) {
	l := newCelestialLibrary(t, "Celestial [Remastered]")
	f := &fakeMusicBrainz{search: "search-isis-celestial.json", release: "release-isis-celestial.json"}
	mb, _ := newTestMusicBrainz(t, f)

	stats, err := enrich(context.Background(), l.db, enrichSources{mb: mb}, 0, t.Logf)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Albums != 1 || stats.Matched != 1 {
		t.Fatalf("got %+v", stats)
	}

	var album Album
	l.db.Preload("Year").First(&album, l.album.ID)
	if album.Name != "Celestial" || album.Year.Year != "2000" || album.MBReleaseGroupID != "e371d1e5-8737-3c79-a16e-0d4c487eedfd" {
		t.Errorf("album: got %q %q %q", album.Name, album.Year.Year, album.MBReleaseGroupID)
	}
	var artist Artist
	l.db.First(&artist, l.artist.ID)
	if artist.Name != "Isis" || artist.MBArtistID != "5e521e8c-0ab2-44c4-8fd8-14d8d3321265" {
		t.Errorf("artist: got %q %q", artist.Name, artist.MBArtistID)
	}
	var songs []Song
	l.db.Preload("Year").Where("album_id = ?", l.album.ID).Order("track").Find(&songs)
	var titles []string
	for i, s := range songs {
		titles = append(titles, s.Title)
		if s.Track != i+1 || s.Year.Year != "2000" || s.MBRecordingID == "" {
			t.Errorf("song %q: track %d year %q recording %q", s.Title, s.Track, s.Year.Year, s.MBRecordingID)
		}
	}
	wantTitles := []string{
		"SGNL>01", "Celestial (The Tower)", "Glisten", "Swarm Reigns (Down)", "SGNL>02", "Deconstructing Towers",
		"SGNL>03", "Collapse and Crush", "C.F.T. (New Circuitry and Continued Evolution)", "Gentle Time",
		"SGNL>04 (End Transmission)",
	}
	if !reflect.DeepEqual(titles, wantTitles) {
		t.Errorf("titles: got %q", titles)
	}

	// every change is logged with its old value
	var changes []MetadataChange
	l.db.Order("id").Find(&changes)
	count := map[string]int{}
	for _, c := range changes {
		count[c.Kind+" "+c.Field]++
		if c.AlbumID != l.album.ID || c.Source != "musicbrainz" || c.SourceRef != "580f283b-4681-3364-ae35-92a85c59326a" {
			t.Errorf("change %+v", c)
		}
	}
	want := map[string]int{"album year": 1, "song year": 11, "song track": 11, "song title": 5, "album name": 1, "artist name": 1}
	if !reflect.DeepEqual(count, want) {
		t.Errorf("changes: got %v, want %v", count, want)
	}
	if stats.Changes != len(changes) {
		t.Errorf("stats count %d changes, the log %d", stats.Changes, len(changes))
	}
	var name MetadataChange
	l.db.Where("kind = 'album' AND field = 'name'").First(&name)
	if name.OldValue != "Celestial [Remastered]" || name.NewValue != "Celestial" || name.ObjectID != l.album.ID {
		t.Errorf("album name change: %+v", name)
	}

	// a second run has nothing left to look up
	requests := len(f.requests)
	stats, err = enrich(context.Background(), l.db, enrichSources{mb: mb}, 0, t.Logf)
	if err != nil || stats.Albums != 0 || len(f.requests) != requests {
		t.Errorf("second run: %+v, %v, %d requests", stats, err, len(f.requests)-requests)
	}
}

func TestEnrichMergesIntoTheCanonicalAlbum(t *testing.T) {
	l := newCelestialLibrary(t, "Celestial (Remastered 2004)")
	// the artist already has the album under its MusicBrainz name, with
	// one song, looked up already
	existing := Album{ID: bigID + 100, Name: "Celestial", ArtistID: l.artist.ID}
	l.db.Create(&existing)
	l.db.Create(&AlbumLookup{AlbumID: existing.ID, Status: lookupNoMatch})
	l.db.Create(&Song{ID: bigID + 101, Title: "Glisten", ArtistID: l.artist.ID, AlbumID: existing.ID})

	mb, _ := newTestMusicBrainz(t, &fakeMusicBrainz{search: "search-isis-celestial.json", release: "release-isis-celestial.json"})
	if _, err := enrich(context.Background(), l.db, enrichSources{mb: mb}, 0, t.Logf); err != nil {
		t.Fatal(err)
	}
	var n int64
	l.db.Model(&Album{}).Where("id = ?", l.album.ID).Count(&n)
	if n != 0 {
		t.Error("the renamed album should have been merged away")
	}
	l.db.Model(&Song{}).Where("album_id = ?", existing.ID).Count(&n)
	if n != 12 {
		t.Errorf("the surviving album has %d songs, want 12", n)
	}
	var merged MetadataChange
	l.db.Where("field = 'merged_into'").First(&merged)
	if merged.Kind != "album" || merged.ObjectID != l.album.ID || merged.NewValue != strconv.Itoa(existing.ID) {
		t.Errorf("merge change: %+v", merged)
	}
}

func TestEnrichNoMatchSkipAndError(t *testing.T) {
	l := newCelestialLibrary(t, "Celestial")
	vague := Album{ID: bigID + 200, Name: "Unknown Album", ArtistID: l.artist.ID}
	l.db.Create(&vague)
	l.db.Create(&Song{ID: bigID + 201, Title: "Something", ArtistID: l.artist.ID, AlbumID: vague.ID})
	empty := Album{ID: bigID + 300, Name: "No songs", ArtistID: l.artist.ID}
	l.db.Create(&empty)

	// MusicBrainz is down: the lookup is recorded as an error
	f := &fakeMusicBrainz{fail: func(*http.Request) int { return http.StatusInternalServerError }}
	mb, _ := newTestMusicBrainz(t, f)
	stats, err := enrich(context.Background(), l.db, enrichSources{mb: mb}, 0, t.Logf)
	if err != nil {
		t.Fatal(err)
	}
	// the vague album's song is looked up on its own, and fails too
	if stats.Errors != 2 || stats.Skipped != 1 || stats.Albums != 2 || stats.Songs != 1 {
		t.Errorf("got %+v", stats)
	}

	// it's tried again next time, and nothing matches
	mb, _ = newTestMusicBrainz(t, &fakeMusicBrainz{})
	stats, err = enrich(context.Background(), l.db, enrichSources{mb: mb}, 0, t.Logf)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Albums != 1 || stats.NoMatch != 1 {
		t.Errorf("second run: got %+v", stats)
	}
	var lookups []AlbumLookup
	l.db.Order("album_id").Find(&lookups)
	statuses := map[int]string{}
	for _, lk := range lookups {
		statuses[lk.AlbumID] = lk.Status
	}
	want := map[int]string{l.album.ID: lookupNoMatch, vague.ID: lookupSkipped}
	if !reflect.DeepEqual(statuses, want) {
		t.Errorf("lookups: got %v, want %v", statuses, want)
	}
	var changes int64
	l.db.Model(&MetadataChange{}).Count(&changes)
	if changes != 0 {
		t.Errorf("%d changes made without a match", changes)
	}
}

func TestEnrichLimitAndStop(t *testing.T) {
	l := newCelestialLibrary(t, "Celestial")
	other := Album{ID: bigID + 400, Name: "Panopticon", ArtistID: l.artist.ID}
	l.db.Create(&other)
	l.db.Create(&Song{ID: bigID + 401, Title: "So Did We", ArtistID: l.artist.ID, AlbumID: other.ID})
	mb, _ := newTestMusicBrainz(t, &fakeMusicBrainz{})

	stats, _ := enrich(context.Background(), l.db, enrichSources{mb: mb}, 1, t.Logf)
	if stats.Albums != 1 {
		t.Errorf("limit 1: looked up %d", stats.Albums)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	stats, _ = enrich(ctx, l.db, enrichSources{mb: mb}, 0, t.Logf)
	if stats.Albums != 0 {
		t.Errorf("cancelled: looked up %d", stats.Albums)
	}
	stats, _ = enrich(context.Background(), l.db, enrichSources{mb: mb}, 0, t.Logf)
	if stats.Albums != 1 {
		t.Errorf("resumed: looked up %d, want the 1 left", stats.Albums)
	}
}
