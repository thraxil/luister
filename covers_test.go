package main

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func testImage(t *testing.T, format string, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for x := range w {
		for y := range h {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 90, 255})
		}
	}
	var buf bytes.Buffer
	var err error
	if format == "png" {
		err = png.Encode(&buf, img)
	} else {
		err = jpeg.Encode(&buf, img, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// mp3With is an MP3 whose ID3v2.3 tag has a picture, after padding bytes of
// another frame, and then some audio.
func mp3With(picture []byte, padding int) []byte {
	frame := func(id string, data []byte) []byte {
		b := binary.BigEndian.AppendUint32([]byte(id), uint32(len(data)))
		return append(append(b, 0, 0), data...)
	}
	body := frame("TIT2", []byte("\x00Holy Tears"))
	if padding > 0 {
		body = append(body, frame("PRIV", make([]byte, padding))...)
	}
	if picture != nil {
		body = append(body, frame("APIC", append([]byte("\x00image/jpeg\x00\x03\x00"), picture...))...)
	}
	n := len(body)
	out := []byte{'I', 'D', '3', 3, 0, 0, byte(n >> 21 & 127), byte(n >> 14 & 127), byte(n >> 7 & 127), byte(n & 127)}
	return append(append(out, body...), make([]byte, 5<<20)...)
}

// fakeCovers is hakmes and the Cover Art Archive.
type fakeCovers struct {
	archive map[string][]byte // by release group
	files   map[string][]byte // by hash
	types   map[string]string // of uploads, by hash
	// status, if set, is the archive's answer to everything.
	status int
	served int64 // bytes of files sent
	asked  int   // requests to the archive
}

type countingWriter struct {
	http.ResponseWriter
	n *int64
}

func (w countingWriter) Write(b []byte) (int, error) {
	*w.n += int64(len(b))
	return w.ResponseWriter.Write(b)
}

func (f *fakeCovers) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(r.URL.Path, "/")
	switch {
	case r.Method == "POST":
		file, header, err := r.FormFile("file")
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		data, _ := io.ReadAll(file)
		key := fmt.Sprintf("sha1:%x", sha1.Sum(data))
		f.files[key], f.types[key] = data, header.Header.Get("Content-Type")
		_, _ = fmt.Fprintf(w, `{"key": %q}`, key)
	case parts[1] == "file" && f.files[parts[2]] != nil:
		http.ServeContent(countingWriter{w, &f.served}, r, "", time.Time{}, bytes.NewReader(f.files[parts[2]]))
	case parts[1] == "release-group":
		f.asked++
		if f.status != 0 {
			w.WriteHeader(f.status)
		} else if data := f.archive[parts[2]]; data != nil && parts[3] == "front-500" {
			_, _ = w.Write(data)
		} else {
			w.WriteHeader(http.StatusNotFound)
		}
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func newFakeCovers(t *testing.T) (*fakeCovers, *CoverFinder) {
	t.Helper()
	f := &fakeCovers{archive: map[string][]byte{}, files: map[string][]byte{}, types: map[string]string{}}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	old := HakmesBase
	HakmesBase = srv.URL
	t.Cleanup(func() { HakmesBase = old })
	return f, &CoverFinder{Base: srv.URL, Retries: 1, Client: srv.Client(),
		pacer: pacer{sleep: func(context.Context, time.Duration) error { return nil }}}
}

func coverOf(t *testing.T, l celestialLibrary, id int) string {
	t.Helper()
	var a Album
	if err := l.db.First(&a, id).Error; err != nil {
		t.Fatal(err)
	}
	return a.CoverHash
}

func TestEnrichFindsCovers(t *testing.T) {
	l := newCelestialLibrary(t, "Celestial")
	demo := Album{ID: bigID + 400, Name: "Demo", ArtistID: l.artist.ID}
	l.db.Create(&demo)
	l.db.Create(&Song{ID: bigID + 401, Title: "One", ArtistID: l.artist.ID, AlbumID: demo.ID, Track: 1})
	l.db.Create(&Song{ID: bigID + 402, Title: "Two", ArtistID: l.artist.ID, AlbumID: demo.ID, Track: 2})
	l.db.Create(&File{SongID: bigID + 401, Filename: "1.mp3", Hash: "one"})
	l.db.Create(&File{SongID: bigID + 402, Filename: "2.mp3", Hash: "two"})
	f, covers := newFakeCovers(t)
	front, art := testImage(t, "jpeg", 500, 500), testImage(t, "jpeg", 300, 300)
	f.archive["e371d1e5-8737-3c79-a16e-0d4c487eedfd"] = front
	f.files["one"], f.files["two"] = mp3With(nil, 0), mp3With(art, 400<<10)
	mb, _ := newTestMusicBrainz(t, &fakeMusicBrainz{search: "search-isis-celestial.json", release: "release-isis-celestial.json"})

	src := enrichSources{mb: mb, covers: covers}
	stats, err := enrich(context.Background(), l.db, src, 0, t.Logf)
	if err != nil || stats.Covers != 2 || stats.CoversFound != 2 || stats.Errors != 0 {
		t.Fatalf("got %+v, %v", stats, err)
	}
	matched, embedded := coverOf(t, l, l.album.ID), coverOf(t, l, demo.ID)
	if !bytes.Equal(f.files[matched], front) || f.types[matched] != "image/jpeg" {
		t.Errorf("the matched album's cover is %q", matched)
	}
	if !bytes.Equal(f.files[embedded], art) {
		t.Errorf("the demo's cover is %q", embedded)
	}
	// just the start of the 5 MB files is read
	if f.served > 4*rangeSize {
		t.Errorf("read %d bytes of files", f.served)
	}

	// it's not looked for again
	if stats, err = enrich(context.Background(), l.db, src, 0, t.Logf); err != nil || stats.Covers != 0 {
		t.Errorf("second run: %+v, %v", stats, err)
	}

	// the API has it on the album, its songs and the change
	api, job := enrichServer(t, l, mb)
	job.UseCovers(covers)
	path := "/api/albums/" + strconv.Itoa(l.album.ID)
	want := HakmesBase + "/file/" + matched + "/file"
	var album albumDetailJSON
	wantStatus(t, api.do(t, "GET", path, "", &album), 200)
	if album.CoverURL != want || album.Songs[0].CoverURL != want {
		t.Errorf("cover urls %q, %q", album.CoverURL, album.Songs[0].CoverURL)
	}
	var p changesPage
	wantStatus(t, api.do(t, "GET", "/api/changes?field=cover&album="+strconv.Itoa(l.album.ID), "", &p), 200)
	if len(p.Changes) != 1 || !p.Changes[0].Undoable || p.Changes[0].CoverURL != want ||
		p.Changes[0].SourceURL != "https://musicbrainz.org/release-group/e371d1e5-8737-3c79-a16e-0d4c487eedfd" {
		t.Fatalf("changes %+v", p.Changes)
	}

	// once undone it isn't used again, but one from a file is
	undoChanges(t, api, p.Changes[0].ID)
	if got := coverOf(t, l, l.album.ID); got != "" {
		t.Errorf("after undoing: %q", got)
	}
	l.db.Create(&File{SongID: l.songs[0].ID, Filename: "3.mp3", Hash: "two"})
	var resp struct{ CoverAdded bool }
	wantStatus(t, api.do(t, "POST", path+"/lookup", "", &resp), 200)
	if got := coverOf(t, l, l.album.ID); !resp.CoverAdded || got != embedded {
		t.Errorf("looked up again: %v, %q", resp.CoverAdded, got)
	}
}

func TestCoverFailures(t *testing.T) {
	l := newCelestialLibrary(t, "Celestial")
	l.db.Model(&Album{}).Where("id = ?", l.album.ID).Update("mb_release_group_id", "rg")
	l.db.Create(&File{SongID: l.songs[0].ID, Filename: "1.mp3", Hash: "one"})
	f, covers := newFakeCovers(t)
	check := func(when, want string) {
		t.Helper()
		lookup, _, err := lookUpCover(context.Background(), l.db, covers, l.album.ID)
		if err != nil || lookup.Status != want {
			t.Errorf("%s: %+v, %v", when, lookup, err)
		}
	}
	check("no cover, and the file is missing", lookupNoMatch)
	f.files["one"] = []byte("ID3\x03\x00\x00\x7f\x7f\x7f\x7fnonsense")
	check("broken tags", lookupNoMatch)
	f.files["one"] = mp3With([]byte("<svg onload=alert(1)>"), 0)
	check("a picture that isn't one", lookupNoMatch)
	f.status = http.StatusBadGateway
	f.asked = 0
	check("the archive is down", lookupError)
	if f.asked != 2 {
		t.Errorf("asked %d times, want 2", f.asked)
	}
	l.db.Create(&AlbumLookup{AlbumID: l.album.ID, Status: lookupMatched})
	if ids, err := albumsToCover(l.db, true, 0); err != nil || len(ids) != 1 {
		t.Errorf("a failure should be tried again: %v, %v", ids, err)
	}
	if ids, err := albumsToCover(l.db, false, 0); err != nil || len(ids) != 0 {
		t.Errorf("a failure should wait its turn: %v, %v", ids, err)
	}
}

// A batch's limit mustn't all go on albums, or it finds no covers until
// every album has been looked up.
func TestSmallBatchesFindCovers(t *testing.T) {
	l := newCelestialLibrary(t, "Celestial")
	f, covers := newFakeCovers(t)
	art := testImage(t, "jpeg", 300, 300)
	add := func(id int, hash string) {
		l.db.Create(&Album{ID: id, Name: "Demo " + hash, ArtistID: l.artist.ID})
		l.db.Create(&Song{ID: id + 1, Title: "One", ArtistID: l.artist.ID, AlbumID: id, Track: 1})
		l.db.Create(&File{SongID: id + 1, Filename: "1.mp3", Hash: hash})
		f.files[hash] = mp3With(art, 0)
	}
	add(bigID+400, "one") // looked up before there were covers
	l.db.Create(&AlbumLookup{AlbumID: bigID + 400, Status: lookupNoMatch})
	add(bigID+500, "two") // not looked up
	f.archive["e371d1e5-8737-3c79-a16e-0d4c487eedfd"] = testImage(t, "jpeg", 500, 500)
	mb, _ := newTestMusicBrainz(t, &fakeMusicBrainz{search: "search-isis-celestial.json", release: "release-isis-celestial.json"})
	src := enrichSources{mb: mb, covers: covers}
	run := func(albums, found int) {
		t.Helper()
		stats, err := enrich(context.Background(), l.db, src, 1, t.Logf)
		if err != nil || stats.Albums != albums || stats.Covers != 1 || stats.CoversFound != found {
			t.Errorf("got %+v, %v", stats, err)
		}
	}
	run(0, 1) // the one that was waiting
	if coverOf(t, l, bigID+400) == "" {
		t.Error("the album already looked up has no cover")
	}
	run(1, 1) // then each album with its cover
	run(1, 1)
	if coverOf(t, l, l.album.ID) == "" || coverOf(t, l, bigID+500) == "" {
		t.Error("an album looked up has no cover")
	}

	// a cover that failed doesn't hold up new albums
	f.status = http.StatusBadGateway
	l.db.Model(&Album{}).Where("id = ?", l.album.ID).Update("cover_hash", "")
	l.db.Where("album_id = ?", l.album.ID).Delete(&CoverLookup{})
	l.db.Create(&CoverLookup{AlbumID: l.album.ID, Status: lookupError})
	add(bigID+600, "three")
	run(1, 1)
	run(0, 0)
}

// flakyTransport fails to connect the first few times.
type flakyTransport struct{ failures, tries int }

func (f *flakyTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if f.tries++; f.tries <= f.failures {
		return nil, errors.New("certificate is valid for musicbrainz.org")
	}
	return http.DefaultTransport.RoundTrip(r)
}

func TestFailedConnectionsAreRetried(t *testing.T) {
	for _, c := range []struct {
		failures, tries int
		ok              bool
	}{{1, 2, true}, {5, 2, false}} {
		f, covers := newFakeCovers(t)
		f.archive["rg"] = []byte("art")
		flaky := &flakyTransport{failures: c.failures}
		covers.Client = &http.Client{Transport: flaky}
		_, err := covers.archived(context.Background(), "rg")
		if (err == nil) != c.ok || flaky.tries != c.tries {
			t.Errorf("%+v: %d tries, %v", c, flaky.tries, err)
		}
	}
}

func TestPrepareCover(t *testing.T) {
	small := testImage(t, "png", 300, 200)
	if out, mime, ext, err := prepareCover(small); err != nil || !bytes.Equal(out, small) || mime != "image/png" || ext != ".png" {
		t.Errorf("a small image should be kept: %s %s %v", mime, ext, err)
	}
	out, mime, _, err := prepareCover(testImage(t, "png", 1600, 800))
	if err != nil || mime != "image/jpeg" {
		t.Fatalf("got %s, %v", mime, err)
	}
	if c, _, err := image.DecodeConfig(bytes.NewReader(out)); err != nil || c.Width != 500 || c.Height != 250 {
		t.Errorf("scaled to %d by %d, %v", c.Width, c.Height, err)
	}
	whole := testImage(t, "jpeg", 300, 300)
	for name, data := range map[string][]byte{"tiny": testImage(t, "png", 10, 10), "text": []byte("<html>"), "cut short": whole[:len(whole)/2], "empty": nil} {
		if _, _, _, err := prepareCover(data); !errors.Is(err, errBadImage) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestMergeAlbumKeepsACover(t *testing.T) {
	for _, c := range []struct{ to, from, want string }{{"", "b", "b"}, {"a", "b", "a"}, {"a", "", "a"}} {
		db := SetupTestDB(t)
		db.Create(&Album{ID: 1, CoverHash: c.to})
		db.Create(&Album{ID: 2, CoverHash: c.from})
		if err := mergeAlbum(db, 2, 1); err != nil {
			t.Fatal(err)
		}
		if got := coverOf(t, celestialLibrary{db: db}, 1); got != c.want {
			t.Errorf("%+v: got %q", c, got)
		}
	}
}
