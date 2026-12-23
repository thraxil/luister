package main

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"strconv"
	"testing"
)

const (
	isisMBID = "5e521e8c-0ab2-44c4-8fd8-14d8d3321265"
	// the earliest released recording of "Holy Tears" that isn't a video
	holyTearsID = "b2b85477-ad3e-4ed8-ad2e-3e7be090a43b"
)

func loadRecordings(t *testing.T, file string) []mbRecording {
	t.Helper()
	data, err := os.ReadFile("testdata/musicbrainz/" + file)
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Recordings []mbRecording `json:"recordings"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out.Recordings
}

func TestBestRecording(t *testing.T) {
	results := loadRecordings(t, "search-recording-isis-holy-tears.json")
	for _, c := range []struct {
		artist, title string
		want          string // "" for no match
	}{
		{"Isis", "Holy Tears", holyTearsID},
		{"ISIS", "holy tears", holyTearsID},
		{"The Isis", "Holy Tears!", holyTearsID},
		// parentheticals count
		{"Isis", "Holy Tears (live)", "c7b2731b-9fbe-4a7a-87d5-0854067c8de4"},
		{"Isis", "Holy Tears (Remix)", ""},
		{"Neurosis", "Holy Tears", ""},
		{"Isis", "Holy", ""},
	} {
		rec, ok := bestRecording(c.artist, c.title, results)
		if got := map[bool]string{true: rec.ID}[ok]; got != c.want {
			t.Errorf("%s - %s: got %q, want %q", c.artist, c.title, got, c.want)
		}
	}
}

// samplerLibrary is a sampler album with one song by Isis, as tagged.
type samplerLibrary struct {
	celestialLibrary
	sampler  Album
	song     Song
	untitled Song
}

func newSamplerLibrary(t *testing.T) samplerLibrary {
	t.Helper()
	l := samplerLibrary{celestialLibrary: newCelestialLibrary(t, "Celestial")}
	// Celestial matched already
	l.db.Create(&AlbumLookup{AlbumID: l.album.ID, Status: lookupMatched})
	l.db.Model(&Song{}).Where("album_id = ?", l.album.ID).Update("mb_recording_id", "x")
	various := Artist{ID: bigID + 500, Name: "Various Artists"}
	l.db.Create(&various)
	year := Year{Year: "2008"}
	l.db.Create(&year)
	l.sampler = Album{ID: bigID + 501, Name: "SXSW 2008 Showcasing Artists", ArtistID: various.ID, YearID: year.ID}
	l.db.Create(&l.sampler)
	l.song = Song{ID: bigID + 502, Title: "Holy Tears", ArtistID: l.artist.ID, AlbumID: l.sampler.ID, YearID: year.ID, Track: 7}
	l.db.Create(&l.song)
	l.untitled = Song{ID: bigID + 503, ArtistID: l.artist.ID, AlbumID: l.sampler.ID, YearID: year.ID}
	l.db.Create(&l.untitled)
	return l
}

func TestEnrichSamplerSong(t *testing.T) {
	l := newSamplerLibrary(t)
	f := &fakeMusicBrainz{recordings: "search-recording-isis-holy-tears.json"}
	mb, _ := newTestMusicBrainz(t, f)

	stats, err := enrich(context.Background(), l.db, enrichSources{mb: mb}, 0, t.Logf)
	if err != nil {
		t.Fatal(err)
	}
	// the sampler, by "Various Artists", isn't looked up itself
	want := enrichStats{Albums: 1, Skipped: 1, Songs: 1, SongsMatched: 1, Changes: 2}
	if stats != want {
		t.Errorf("got %+v, want %+v", stats, want)
	}

	// the song keeps its album and track, and gets the recording and the
	// year it was first released
	var song Song
	l.db.Preload("Year").First(&song, l.song.ID)
	if song.MBRecordingID != holyTearsID || song.Year.Year != "2006" || song.AlbumID != l.sampler.ID ||
		song.Track != 7 || song.Title != "Holy Tears" {
		t.Errorf("song: %+v", song)
	}
	var artist Artist
	l.db.First(&artist, l.artist.ID)
	if artist.Name != "Isis" || artist.MBArtistID != isisMBID {
		t.Errorf("artist: %q %q", artist.Name, artist.MBArtistID)
	}

	var changes []MetadataChange
	l.db.Order("id").Find(&changes)
	got := map[string]string{}
	for _, c := range changes {
		got[c.Kind+" "+c.Field] = c.OldValue + " -> " + c.NewValue
		if c.AlbumID != l.sampler.ID || c.SourceRef != "recording/"+holyTearsID {
			t.Errorf("change %+v", c)
		}
	}
	if want := map[string]string{"song year": "2008 -> 2006", "artist name": "ISIS -> Isis"}; !reflect.DeepEqual(got, want) {
		t.Errorf("changes: got %v, want %v", got, want)
	}

	var lookup SongLookup
	l.db.First(&lookup, "song_id = ?", l.song.ID)
	if lookup.Status != lookupMatched || lookup.MBRecordingID != holyTearsID {
		t.Errorf("lookup: %+v", lookup)
	}

	// a second run has nothing left to look up
	requests := len(f.requests)
	stats, err = enrich(context.Background(), l.db, enrichSources{mb: mb}, 0, t.Logf)
	if err != nil || stats != (enrichStats{}) || len(f.requests) != requests {
		t.Errorf("second run: %+v, %v, %d requests", stats, err, len(f.requests)-requests)
	}
}

func TestEnrichSongsRespectUndo(t *testing.T) {
	l := newSamplerLibrary(t)
	// the year change was made before, and undone
	l.db.Create(&MetadataChange{Kind: "song", ObjectID: l.song.ID, Field: "year", OldValue: "2008", NewValue: "2006",
		UndoneAt: &l.song.CreatedAt})
	mb, _ := newTestMusicBrainz(t, &fakeMusicBrainz{recordings: "search-recording-isis-holy-tears.json"})
	if _, err := enrich(context.Background(), l.db, enrichSources{mb: mb}, 0, t.Logf); err != nil {
		t.Fatal(err)
	}
	var song Song
	l.db.Preload("Year").First(&song, l.song.ID)
	if song.Year.Year != "2008" || song.MBRecordingID != holyTearsID {
		t.Errorf("song: year %q recording %q", song.Year.Year, song.MBRecordingID)
	}
}

func TestEnrichLimitCountsSongs(t *testing.T) {
	l := newSamplerLibrary(t)
	mb, _ := newTestMusicBrainz(t, &fakeMusicBrainz{recordings: "search-recording-isis-holy-tears.json"})
	stats, _ := enrich(context.Background(), l.db, enrichSources{mb: mb}, 1, t.Logf)
	if stats.Albums != 1 || stats.Songs != 0 {
		t.Errorf("limit 1: %+v", stats)
	}
	stats, _ = enrich(context.Background(), l.db, enrichSources{mb: mb}, 1, t.Logf)
	if stats.Albums != 0 || stats.Songs != 1 {
		t.Errorf("then: %+v", stats)
	}
}

func TestAPILookUpSamplerAlbum(t *testing.T) {
	l := newSamplerLibrary(t)
	// looked up before: neither matched
	l.db.Create(&AlbumLookup{AlbumID: l.sampler.ID, Status: lookupNoMatch})
	l.db.Create(&SongLookup{SongID: l.song.ID, Status: lookupNoMatch})
	mb, _ := newTestMusicBrainz(t, &fakeMusicBrainz{recordings: "search-recording-isis-holy-tears.json"})
	api, _ := enrichServer(t, l.celestialLibrary, mb)

	var st enrichStatusJSON
	wantStatus(t, api.do(t, "GET", "/api/enrich", "", &st), 200)
	if st.Remaining != 0 || st.RemainingAlbums != 0 || st.RemainingSongs != 0 {
		t.Errorf("status: %+v", st)
	}

	var resp struct {
		Status       string
		Changes      int
		Songs        int
		SongsMatched int
	}
	wantStatus(t, api.do(t, "POST", "/api/albums/"+strconv.Itoa(l.sampler.ID)+"/lookup", "", &resp), 200)
	if resp.Status != lookupSkipped || resp.Songs != 1 || resp.SongsMatched != 1 || resp.Changes != 2 {
		t.Errorf("got %+v", resp)
	}
	var song Song
	l.db.First(&song, l.song.ID)
	if song.MBRecordingID != holyTearsID {
		t.Errorf("recording %q", song.MBRecordingID)
	}

	var changes struct {
		Changes []changeJSON
	}
	wantStatus(t, api.do(t, "GET", "/api/changes", "", &changes), 200)
	for _, c := range changes.Changes {
		if c.SourceURL != "https://musicbrainz.org/recording/"+holyTearsID {
			t.Errorf("source url %q", c.SourceURL)
		}
	}
}
