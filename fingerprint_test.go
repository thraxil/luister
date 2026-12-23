package main

import (
	"context"
	"encoding/binary"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

const holyTearsRecording = `{"id": "` + holyTearsID + `", "title": "Holy Tears", "first-release-date": "2006-10-06", "video": false,
	"artist-credit": [{"name": "Isis", "joinphrase": "", "artist": {"id": "` + isisMBID + `", "name": "Isis"}}]}`

const holyTearsResults = `{"status": "ok", "results": [{"id": "a", "score": 0.98, "recordings": [
	{"id": "` + holyTearsID + `", "title": "Holy Tears", "sources": 12, "artists": [{"id": "` + isisMBID + `", "name": "Isis"}]}]}]}`

// fakeAudio serves files as hakmes and answers lookups as AcoustID.
type fakeAudio struct {
	// answer is the status and body of every lookup.
	status  int
	answer  string
	missing bool // hakmes has no files
	lookups []*http.Request
	files   int
}

func (f *fakeAudio) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/file/") {
		f.files++
		if f.missing {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte("audio of " + r.URL.Path))
		return
	}
	_ = r.ParseForm()
	f.lookups = append(f.lookups, r)
	if f.status != 0 {
		w.WriteHeader(f.status)
	}
	_, _ = w.Write([]byte(f.answer))
}

func newTestFingerprinter(t *testing.T, f *fakeAudio) *Fingerprinter {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	old := HakmesBase
	HakmesBase = srv.URL
	t.Cleanup(func() { HakmesBase = old })
	noSleep := func(context.Context, time.Duration) error { return nil }
	return &Fingerprinter{
		AcoustID: &AcoustID{Base: srv.URL, AppKey: "app", UserKey: "user", Retries: 2, Client: srv.Client(), pacer: pacer{sleep: noSleep}},
		Client:   srv.Client(),
		Calc: func(_ context.Context, path string) (audioFingerprint, error) {
			data, err := os.ReadFile(path)
			return audioFingerprint{Duration: 424.7, Fingerprint: "print of " + string(data)}, err
		},
	}
}

// newDemoLibrary is samplerLibrary where the sampler's song has a file, but
// tags that don't match anything.
func newDemoLibrary(t *testing.T) samplerLibrary {
	t.Helper()
	l := newSamplerLibrary(t)
	wrong := Artist{ID: bigID + 600, Name: "Track Artist"}
	l.db.Create(&wrong)
	l.db.Model(&Song{}).Where("id = ?", l.song.ID).Updates(map[string]any{"title": "track07", "artist_id": wrong.ID})
	l.db.Create(&File{SongID: l.song.ID, Filename: "demo/07.mp3", Hash: "abc"})
	return l
}

func (l samplerLibrary) loadSong(t *testing.T) Song {
	t.Helper()
	var s Song
	if err := l.db.Preload("Year").Preload("Artist").First(&s, l.song.ID).Error; err != nil {
		t.Fatal(err)
	}
	return s
}

func TestEnrichIdentifiesByAudio(t *testing.T) {
	l := newDemoLibrary(t)
	mb, _ := newTestMusicBrainz(t, &fakeMusicBrainz{recording: holyTearsRecording})
	f := &fakeAudio{answer: holyTearsResults}
	fp := newTestFingerprinter(t, f)

	stats, err := enrich(context.Background(), l.db, enrichSources{mb: mb, fp: fp}, 0, t.Logf)
	if err != nil {
		t.Fatal(err)
	}
	want := enrichStats{Albums: 1, Skipped: 1, Songs: 1, Fingerprints: 1, FingerprintsMatched: 1, Changes: 3}
	if stats != want {
		t.Errorf("got %+v, want %+v", stats, want)
	}
	// moved to the artist there already is, in another case
	s := l.loadSong(t)
	if s.Title != "Holy Tears" || s.ArtistID != l.artist.ID || s.Year.Year != "2006" || s.MBRecordingID != holyTearsID || s.AlbumID != l.sampler.ID {
		t.Errorf("song: %+v", s)
	}
	r := f.lookups[0]
	if r.Header.Get("Acoustid-App-Key") != "app" || r.Header.Get("Acoustid-User-Key") != "user" ||
		r.Form.Get("duration") != "424" || r.Form.Get("fingerprint") != "print of audio of /file/abc/file.mp3" ||
		r.Form.Get("meta") != "recordings sources" {
		t.Errorf("lookup: %v %v", r.Header, r.Form)
	}

	// the changes link to the recording, and can all be undone
	api, _ := enrichServer(t, l.celestialLibrary, mb)
	var listed struct{ Changes []changeJSON }
	wantStatus(t, api.do(t, "GET", "/api/changes", "", &listed), 200)
	got := map[string]string{}
	ids := []string{}
	for _, c := range listed.Changes {
		got[c.Field] = c.OldValue + " -> " + c.NewValue
		ids = append(ids, `"`+strconv.FormatInt(c.ID, 10)+`"`)
		if !c.Undoable || c.Source != "acoustid" || c.SourceURL != "https://musicbrainz.org/recording/"+holyTearsID {
			t.Errorf("change %+v", c)
		}
	}
	if want := map[string]string{"title": "track07 -> Holy Tears", "year": "2008 -> 2006", "artist": "Track Artist -> ISIS"}; !reflect.DeepEqual(got, want) {
		t.Errorf("changes: got %v, want %v", got, want)
	}
	wantStatus(t, api.do(t, "GET", "/api/changes?field=artist", "", &listed), 200)
	if len(listed.Changes) != 1 {
		t.Errorf("%d artist changes", len(listed.Changes))
	}
	wantStatus(t, api.do(t, "POST", "/api/changes/undo", `{"ids": [`+strings.Join(ids, ",")+`]}`, nil), 200)
	if s := l.loadSong(t); s.Title != "track07" || s.Artist.Name != "Track Artist" || s.Year.Year != "2008" {
		t.Errorf("undone: %+v", s)
	}

	// undone changes aren't made again
	var rec mbRecording
	rec, err = mb.Recording(context.Background(), holyTearsID)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := applySongMatch(l.db, l.loadSong(t), rec, sourceAcoustID); n != 0 || err != nil {
		t.Errorf("made %d undone changes again (%v)", n, err)
	}
}

func TestEnrichByAudioNewArtistAndBlankTags(t *testing.T) {
	l := newDemoLibrary(t)
	blank := Artist{ID: bigID + 700, Name: ""}
	l.db.Create(&blank)
	l.db.Model(&Song{}).Where("id = ?", l.song.ID).Updates(map[string]any{"title": "", "artist_id": blank.ID})
	l.db.Model(&Artist{}).Where("id = ?", l.artist.ID).Update("name", "Someone Else")
	mb, _ := newTestMusicBrainz(t, &fakeMusicBrainz{recording: holyTearsRecording})
	fp := newTestFingerprinter(t, &fakeAudio{answer: holyTearsResults})
	if _, err := enrich(context.Background(), l.db, enrichSources{mb: mb, fp: fp}, 0, t.Logf); err != nil {
		t.Fatal(err)
	}
	s := l.loadSong(t)
	if s.Title != "Holy Tears" || s.Artist.Name != "Isis" || s.Artist.MBArtistID != isisMBID {
		t.Errorf("song: %q by %+v", s.Title, s.Artist)
	}
	// undoing goes back to the blank artist, not just any
	var c MetadataChange
	l.db.Where("field = 'artist'").First(&c)
	if _, failed, err := (&DBStore{DB: l.db}).UndoChanges([]int64{c.ID}); err != nil || len(failed) > 0 {
		t.Fatal(failed, err)
	}
	if s := l.loadSong(t); s.ArtistID != blank.ID {
		t.Errorf("artist after undo: %+v", s.Artist)
	}
}

func TestSongsToFingerprint(t *testing.T) {
	l := newDemoLibrary(t)
	check := func(when string, want ...int) {
		t.Helper()
		got, err := songsToFingerprint(l.db, 0)
		if err != nil || len(got) != len(want) || (len(want) > 0 && !reflect.DeepEqual(got, want)) {
			t.Errorf("%s: got %v, want %v (%v)", when, got, want, err)
		}
	}
	check("album not looked up")
	l.db.Create(&AlbumLookup{AlbumID: l.sampler.ID, Status: lookupNoMatch})
	check("song not looked up by name")
	lookup := SongLookup{SongID: l.song.ID, Status: lookupError}
	l.db.Create(&lookup)
	check("looking it up by name failed")
	lookup.Status = lookupNoMatch
	l.db.Save(&lookup)
	check("not found by name", l.song.ID)
	// titleless songs are never looked up by name, but need a file
	l.db.Create(&File{SongID: l.untitled.ID, Filename: "x.mp3", Hash: "def"})
	check("an untitled song", l.song.ID, l.untitled.ID)
	// left over from a matched album
	l.db.Model(&Song{}).Where("id = ?", l.songs[0].ID).Update("mb_recording_id", "")
	l.db.Create(&File{SongID: l.songs[0].ID, Filename: "y.mp3", Hash: "ghi"})
	check("a song its album's release doesn't have", l.songs[0].ID, l.song.ID, l.untitled.ID)
	l.db.Create(&FingerprintLookup{SongID: l.songs[0].ID, Status: lookupNoMatch})
	l.db.Create(&FingerprintLookup{SongID: l.song.ID, Status: lookupSkipped})
	l.db.Create(&FingerprintLookup{SongID: l.untitled.ID, Status: lookupError})
	check("only failures are tried again", l.untitled.ID)
}

func TestFingerprintOutcomes(t *testing.T) {
	for _, c := range []struct {
		name  string
		audio fakeAudio
		calc  error
		want  string // the recorded status; "" if the run stops instead
	}{
		{"unknown audio", fakeAudio{answer: `{"status": "ok", "results": []}`}, nil, lookupNoMatch},
		{"no file in hakmes", fakeAudio{missing: true}, nil, lookupSkipped},
		{"undecodable", fakeAudio{}, errBadAudio, lookupSkipped},
		{"fpcalc won't run", fakeAudio{}, errors.New("fork failed"), lookupError},
		{"bad fingerprint", fakeAudio{status: 400, answer: `{"status": "error", "error": {"code": 3, "message": "invalid fingerprint"}}`}, nil, lookupSkipped},
		{"still busy", fakeAudio{status: 429, answer: `{"status": "error", "error": {"code": 14, "message": "too many"}}`}, nil, lookupError},
		{"bad key", fakeAudio{status: 400, answer: `{"status": "error", "error": {"code": 4, "message": "invalid API key"}}`}, nil, ""},
		{"no user key", fakeAudio{status: 400, answer: `{"status": "error", "error": {"code": 21, "message": "user key required"}}`}, nil, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			l := newDemoLibrary(t)
			mb, _ := newTestMusicBrainz(t, &fakeMusicBrainz{})
			fp := newTestFingerprinter(t, &c.audio)
			if c.calc != nil {
				fp.Calc = func(context.Context, string) (audioFingerprint, error) { return audioFingerprint{}, c.calc }
			}
			_, err := enrich(context.Background(), l.db, enrichSources{mb: mb, fp: fp}, 0, t.Logf)
			var lookup FingerprintLookup
			l.db.Limit(1).Find(&lookup, "song_id = ?", l.song.ID)
			if lookup.Status != c.want || errors.Is(err, errAcoustIDRefused) != (c.want == "") {
				t.Errorf("recorded %+v, error %v", lookup, err)
			}
			if c.audio.status == 429 && len(c.audio.lookups) != 3 {
				t.Errorf("%d requests, want 3", len(c.audio.lookups))
			}
		})
	}
}

func TestIdentifiedRecording(t *testing.T) {
	rec := func(id, artist, title string, sources int) acoustIDRecording {
		r := acoustIDRecording{ID: id, Title: title, Sources: sources}
		r.Artists = append(r.Artists, struct {
			ID         string `json:"id"`
			Name       string `json:"name"`
			JoinPhrase string `json:"joinphrase"`
		}{"", artist, ""})
		return r
	}
	results := func(score float64, recs ...acoustIDRecording) []acoustIDResult {
		return []acoustIDResult{{Score: score, Recordings: recs}}
	}
	for _, c := range []struct {
		name, artist, title string
		results             []acoustIDResult
		want                string
	}{
		{"agrees with our tags, whatever others say", "Isis", "Holy Tears", results(0.95, rec("x", "Tool", "Sober", 50), rec("a", "Isis", "Holy Tears", 1)), "a"},
		{"a poor score", "Isis", "Holy Tears", results(0.7, rec("a", "Isis", "Holy Tears", 9)), ""},
		{"most submitted of a song's recordings", "", "", results(1, rec("a", "Isis", "Holy Tears", 2), rec("b", "Isis", "Holy tears", 5)), "b"},
		{"a stray link", "", "", results(1, rec("x", "Tool", "Sober", 1), rec("a", "Isis", "Holy Tears", 9)), "a"},
		{"different songs", "", "", results(1, rec("x", "Tool", "Sober", 4), rec("a", "Isis", "Holy Tears", 6)), ""},
		{"one submission against our tags", "Tool", "Sober", results(1, rec("a", "Isis", "Holy Tears", 1)), ""},
		{"several against our tags", "Tool", "Sober", results(1, rec("a", "Isis", "Holy Tears", 2)), "a"},
		{"one submission with our artist", "ISIS", "track 7", results(1, rec("a", "Isis", "Holy Tears", 1)), "a"},
		{"one submission and no tags", "Unknown Artist", "", results(1, rec("a", "Isis", "Holy Tears", 1)), "a"},
		{"one submission in each of two clusters", "Tool", "Sober",
			append(results(1, rec("a", "Isis", "Holy Tears", 1)), results(0.95, rec("a", "Isis", "Holy Tears", 1))...), "a"},
		{"nothing but an id", "", "", results(1, acoustIDRecording{ID: "a"}), ""},
	} {
		got, note, ok := identifiedRecording(c.artist, c.title, c.results)
		if !ok {
			got.ID = ""
		}
		if got.ID != c.want {
			t.Errorf("%s: got %q (%s), want %q", c.name, got.ID, note, c.want)
		}
	}
}

func TestCreditIncludes(t *testing.T) {
	credits := []mbArtistCredit{{Name: "Isis", JoinPhrase: " & "}, {Name: "Aereogramme"}}
	for artist, want := range map[string]bool{
		"ISIS": true, "Isis and Aereogramme": true, "Isis feat. Someone": true, "Isis (ft. Someone)": true,
		"Tool": false, "": false, "Crisis": false,
	} {
		if got := creditIncludes(artist, credits); got != want {
			t.Errorf("%q: got %v", artist, got)
		}
	}
}

func TestAPIFingerprints(t *testing.T) {
	l := newDemoLibrary(t)
	l.db.Create(&AlbumLookup{AlbumID: l.sampler.ID, Status: lookupNoMatch})
	l.db.Create(&SongLookup{SongID: l.song.ID, Status: lookupNoMatch})
	mb, _ := newTestMusicBrainz(t, &fakeMusicBrainz{recording: holyTearsRecording})
	api, job := enrichServer(t, l.celestialLibrary, mb)

	var st enrichStatusJSON
	job.UseFingerprinter(nil, "not set up")
	wantStatus(t, api.do(t, "GET", "/api/enrich", "", &st), 200)
	if st.Remaining != 0 || st.RemainingFingerprints != 0 || st.FingerprintReason != "not set up" {
		t.Errorf("off: %+v", st)
	}

	audio := &fakeAudio{status: 400, answer: `{"status": "error", "error": {"code": 4, "message": "invalid API key"}}`}
	job.UseFingerprinter(newTestFingerprinter(t, audio), "")
	wantStatus(t, api.do(t, "GET", "/api/enrich", "", &st), 200)
	if st.Remaining != 1 || st.RemainingFingerprints != 1 || st.FingerprintReason != "" {
		t.Errorf("on: %+v", st)
	}

	var resp struct {
		Note                              string
		Changes                           int
		Fingerprints, FingerprintsMatched int
	}
	path := "/api/albums/" + strconv.Itoa(l.sampler.ID) + "/lookup"
	wantStatus(t, api.do(t, "POST", path, "", &resp), 200)
	if !strings.Contains(resp.Note, "invalid API key") || resp.Fingerprints != 0 {
		t.Errorf("bad key: %+v", resp)
	}
	audio.status, audio.answer = 0, holyTearsResults
	wantStatus(t, api.do(t, "POST", path, "", &resp), 200)
	if resp.Fingerprints != 1 || resp.FingerprintsMatched != 1 || resp.Changes != 3 {
		t.Errorf("got %+v", resp)
	}
}

// TestFpcalc runs the real fpcalc, if it's installed, on a generated tone.
func TestFpcalc(t *testing.T) {
	program, err := exec.LookPath("fpcalc")
	if err != nil {
		t.Skip("fpcalc isn't installed")
	}
	calc := fpcalcRunner(program)
	fp, err := calc(context.Background(), writeTestWAV(t))
	if err != nil || fp.Fingerprint == "" || fp.Duration != 20 {
		t.Errorf("got %+v, %v", fp, err)
	}
	if _, err := calc(context.Background(), "go.mod"); !errors.Is(err, errBadAudio) {
		t.Errorf("not audio: %v", err)
	}
}

// writeTestWAV writes 20 seconds of changing tones as a mono 16-bit WAV.
func writeTestWAV(t *testing.T) string {
	t.Helper()
	const rate, seconds = 11025, 20
	b := []byte("RIFF")
	b = binary.LittleEndian.AppendUint32(b, 36+rate*seconds*2)
	b = append(b, "WAVEfmt "...)
	b = binary.LittleEndian.AppendUint32(b, 16)
	b = binary.LittleEndian.AppendUint16(b, 1) // PCM
	b = binary.LittleEndian.AppendUint16(b, 1) // channels
	b = binary.LittleEndian.AppendUint32(b, rate)
	b = binary.LittleEndian.AppendUint32(b, rate*2)
	b = binary.LittleEndian.AppendUint16(b, 2)
	b = binary.LittleEndian.AppendUint16(b, 16)
	b = append(b, "data"...)
	b = binary.LittleEndian.AppendUint32(b, rate*seconds*2)
	for i := range rate * seconds {
		hz := 220 * math.Pow(2, float64(i/rate%12)/12)
		b = binary.LittleEndian.AppendUint16(b, uint16(int16(8000*math.Sin(2*math.Pi*hz*float64(i)/rate))))
	}
	path := t.TempDir() + "/tone.wav"
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
