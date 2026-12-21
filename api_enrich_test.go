package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strconv"
	"testing"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// enrichServer is an API on db whose enrichment uses mb (nil: unavailable).
func enrichServer(t *testing.T, l celestialLibrary, mb *MusicBrainz) (library, *EnrichJob) {
	t.Helper()
	s := NewServer(l.db)
	s.Enrich = NewEnrichJob(l.db, mb)
	t.Cleanup(func() {
		s.Enrich.Stop()
		s.Enrich.Wait()
	})
	return library{db: l.db, handler: s.Routes()}, s.Enrich
}

func TestAPIEnrichUnavailable(t *testing.T) {
	l := newCelestialLibrary(t, "Celestial")
	api, _ := enrichServer(t, l, nil)

	var st enrichStatusJSON
	wantStatus(t, api.do(t, "GET", "/api/enrich", "", &st), 200)
	if st.Available || st.Reason == "" || st.Remaining != 1 {
		t.Errorf("got %+v", st)
	}
	wantStatus(t, api.do(t, "POST", "/api/enrich", `{}`, nil), 503)
	wantStatus(t, api.do(t, "POST", "/api/albums/"+strconv.Itoa(l.album.ID)+"/lookup", "", nil), 503)
}

func TestAPIEnrichBatch(t *testing.T) {
	l := newCelestialLibrary(t, "Celestial")
	other := Album{ID: bigID + 400, Name: "Panopticon", ArtistID: l.artist.ID}
	l.db.Create(&other)
	l.db.Create(&Song{ID: bigID + 401, Title: "So Did We", ArtistID: l.artist.ID, AlbumID: other.ID})
	// every search finds Celestial, so Panopticon doesn't match
	mb, _ := newTestMusicBrainz(t, &fakeMusicBrainz{search: "search-isis-celestial.json", release: "release-isis-celestial.json"})
	api, job := enrichServer(t, l, mb)

	var st enrichStatusJSON
	wantStatus(t, api.do(t, "GET", "/api/enrich", "", &st), 200)
	if !st.Available || st.Running || st.Remaining != 2 {
		t.Fatalf("before: %+v", st)
	}
	wantStatus(t, api.do(t, "POST", "/api/enrich", `{"limit": 0}`, &st), 202)
	if !st.Running || st.StartedAt == nil {
		t.Errorf("started: %+v", st)
	}
	job.Wait()
	wantStatus(t, api.do(t, "GET", "/api/enrich", "", &st), 200)
	// then Panopticon's song is looked up on its own, and isn't found
	if st.Running || st.FinishedAt == nil || st.Done != 3 || st.Total != 3 || st.Matched != 1 || st.NoMatch != 1 ||
		st.Songs != 1 || st.SongsMatched != 0 || st.Changes == 0 || st.Remaining != 0 || st.Error != "" {
		t.Errorf("after: %+v", st)
	}

	wantStatus(t, api.do(t, "POST", "/api/enrich", `{"limit": -1}`, nil), 400)
}

func TestAPIEnrichBusyAndStop(t *testing.T) {
	l := newCelestialLibrary(t, "Celestial")
	// MusicBrainz answers searches only when let
	let := make(chan struct{})
	f := &fakeMusicBrainz{search: "search-isis-celestial.json", release: "release-isis-celestial.json"}
	f.fail = func(r *http.Request) int {
		if r.URL.Path == "/release/" {
			<-let
		}
		return 0
	}
	mb, _ := newTestMusicBrainz(t, f)
	api, job := enrichServer(t, l, mb)

	wantStatus(t, api.do(t, "POST", "/api/enrich", `{"limit": 5}`, nil), 202)
	// a second batch has to wait for this one
	wantStatus(t, api.do(t, "POST", "/api/enrich", `{}`, nil), 409)

	var st enrichStatusJSON
	wantStatus(t, api.do(t, "DELETE", "/api/enrich", "", &st), 202)
	if !st.Running || !st.Stopping || st.Limit != 5 {
		t.Errorf("stopping: %+v", st)
	}
	close(let)
	job.Wait()
	wantStatus(t, api.do(t, "GET", "/api/enrich", "", &st), 200)
	if st.Running || st.Stopping {
		t.Errorf("stopped: %+v", st)
	}

	// something else (luister -enrich) holding the lock keeps both out
	release, err := acquireEnrichLock(context.Background(), l.db)
	if err != nil {
		t.Fatal(err)
	}
	wantStatus(t, api.do(t, "POST", "/api/enrich", `{}`, nil), 409)
	wantStatus(t, api.do(t, "POST", "/api/albums/"+strconv.Itoa(l.album.ID)+"/lookup", "", nil), 409)
	release()
	wantStatus(t, api.do(t, "POST", "/api/albums/"+strconv.Itoa(l.album.ID)+"/lookup", "", nil), 200)
}

func TestAPILookUpAlbum(t *testing.T) {
	l := newCelestialLibrary(t, "Celestial (Remastered 2004)")
	existing := Album{ID: bigID + 100, Name: "Celestial", ArtistID: l.artist.ID}
	l.db.Create(&existing)
	// both were looked up before, and didn't match
	l.db.Create(&AlbumLookup{AlbumID: existing.ID, Status: lookupNoMatch})
	l.db.Create(&AlbumLookup{AlbumID: l.album.ID, Status: lookupNoMatch})
	mb, _ := newTestMusicBrainz(t, &fakeMusicBrainz{search: "search-isis-celestial.json", release: "release-isis-celestial.json"})
	api, _ := enrichServer(t, l, mb)

	var resp struct {
		Status  string
		Note    string
		Changes int
		AlbumID string
	}
	wantStatus(t, api.do(t, "POST", "/api/albums/"+strconv.Itoa(l.album.ID)+"/lookup", "", &resp), 200)
	// looked up again anyway, matched, and renamed into the existing album
	if resp.Status != lookupMatched || resp.Changes == 0 || resp.AlbumID != strconv.Itoa(existing.ID) {
		t.Errorf("got %+v", resp)
	}
	var lookup AlbumLookup
	l.db.First(&lookup, "album_id = ?", l.album.ID)
	if lookup.Status != lookupMatched {
		t.Errorf("lookup recorded as %q", lookup.Status)
	}

	wantStatus(t, api.do(t, "POST", "/api/albums/999/lookup", "", nil), 404)
}

// TestEnrichLockPostgres checks the advisory lock against a real Postgres.
// It runs only with LUISTER_TEST_PG set to a database URL.
func TestEnrichLockPostgres(t *testing.T) {
	url := os.Getenv("LUISTER_TEST_PG")
	if url == "" {
		t.Skip("set LUISTER_TEST_PG to a Postgres URL to run this")
	}
	open := func() *gorm.DB {
		db, err := gorm.Open(postgres.Open(url), &gorm.Config{})
		if err != nil {
			t.Fatal(err)
		}
		return db
	}
	// two connection pools, like the server and luister -enrich
	server, cli := open(), open()
	ctx := context.Background()

	release, err := acquireEnrichLock(ctx, server)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := acquireEnrichLock(ctx, cli); !errors.Is(err, ErrEnrichBusy) {
		t.Errorf("second holder: got %v, want ErrEnrichBusy", err)
	}
	release()
	release2, err := acquireEnrichLock(ctx, cli)
	if err != nil {
		t.Fatalf("after release: %v", err)
	}
	release2()
}
