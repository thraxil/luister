package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeMusicBrainz serves the recorded responses in testdata/musicbrainz:
// release searches get search, lookups of a release get release, and
// recording searches get recordings.
type fakeMusicBrainz struct {
	t          *testing.T
	search     string
	release    string
	recordings string
	// recording is the body lookups of a recording get.
	recording string
	// fail, if set, answers requests instead (return 0 to answer normally).
	fail func(r *http.Request) int

	mu       sync.Mutex
	requests []*http.Request
}

func (f *fakeMusicBrainz) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.requests = append(f.requests, r)
	f.mu.Unlock()
	if f.fail != nil {
		if code := f.fail(r); code != 0 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(code)
			return
		}
	}
	var file string
	switch {
	case r.URL.Path == "/release/" && f.search != "":
		file = f.search
	case strings.HasPrefix(r.URL.Path, "/release/") && f.release != "":
		file = f.release
	case r.URL.Path == "/release/":
		_, _ = w.Write([]byte(`{"releases": []}`))
		return
	case r.URL.Path == "/recording/" && f.recordings != "":
		file = f.recordings
	case r.URL.Path == "/recording/":
		_, _ = w.Write([]byte(`{"recordings": []}`))
		return
	case strings.HasPrefix(r.URL.Path, "/recording/") && f.recording != "":
		_, _ = w.Write([]byte(f.recording))
		return
	default:
		w.WriteHeader(http.StatusNotFound)
		return
	}
	data, err := os.ReadFile("testdata/musicbrainz/" + file)
	if err != nil {
		f.t.Fatal(err)
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(data)
}

// newTestMusicBrainz starts a fake MusicBrainz and a client for it that
// doesn't really sleep; slept records how long it was asked to.
func newTestMusicBrainz(t *testing.T, f *fakeMusicBrainz) (mb *MusicBrainz, slept *[]time.Duration) {
	t.Helper()
	f.t = t
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	var naps []time.Duration
	mb = &MusicBrainz{
		Base: srv.URL, UserAgent: "luister-test/1.0", Retries: 3, Client: srv.Client(),
		pacer: pacer{sleep: func(_ context.Context, d time.Duration) error {
			naps = append(naps, d)
			return nil
		}},
	}
	return mb, &naps
}

func TestMusicBrainzRetriesWhenBusy(t *testing.T) {
	calls := 0
	f := &fakeMusicBrainz{release: "release-isis-celestial.json", fail: func(*http.Request) int {
		calls++
		if calls <= 2 {
			return http.StatusServiceUnavailable
		}
		return 0
	}}
	mb, slept := newTestMusicBrainz(t, f)

	rel, err := mb.Release(context.Background(), "580f283b-4681-3364-ae35-92a85c59326a")
	if err != nil {
		t.Fatal(err)
	}
	if rel.ReleaseGroup.FirstReleaseDate != "2000-07-19" || len(rel.Media[0].Tracks) != 11 {
		t.Errorf("got %+v", rel.ReleaseGroup)
	}
	if len(f.requests) != 3 {
		t.Errorf("got %d requests, want 3", len(f.requests))
	}
	// Retry-After: 0 was honoured, rather than the default backoff
	for _, d := range *slept {
		if d != 0 {
			t.Errorf("slept %v, want 0 as Retry-After said", d)
		}
	}
	r := f.requests[0]
	if ua := r.Header.Get("User-Agent"); ua != "luister-test/1.0" {
		t.Errorf("User-Agent %q", ua)
	}
	if q := r.URL.Query(); q.Get("fmt") != "json" || q.Get("inc") != "recordings release-groups artist-credits" {
		t.Errorf("query %v", q)
	}
}

func TestMusicBrainzGivesUp(t *testing.T) {
	f := &fakeMusicBrainz{fail: func(*http.Request) int { return http.StatusServiceUnavailable }}
	mb, _ := newTestMusicBrainz(t, f)
	if _, err := mb.Release(context.Background(), "x"); err == nil {
		t.Fatal("want an error after the retries run out")
	}
	if len(f.requests) != mb.Retries+1 {
		t.Errorf("got %d requests, want %d", len(f.requests), mb.Retries+1)
	}

	// other server errors are retried too, but not client errors
	calls := 0
	f = &fakeMusicBrainz{release: "release-isis-celestial.json", fail: func(*http.Request) int {
		calls++
		if calls == 1 {
			return http.StatusInternalServerError
		}
		return 0
	}}
	mb, _ = newTestMusicBrainz(t, f)
	if _, err := mb.Release(context.Background(), "x"); err != nil {
		t.Errorf("a passing 500 should be retried: %v", err)
	}
	f = &fakeMusicBrainz{fail: func(*http.Request) int { return http.StatusBadRequest }}
	mb, _ = newTestMusicBrainz(t, f)
	if _, err := mb.Release(context.Background(), "x"); err == nil || len(f.requests) != 1 {
		t.Errorf("a 400 shouldn't be retried: %v after %d requests", err, len(f.requests))
	}

	f = &fakeMusicBrainz{}
	mb, _ = newTestMusicBrainz(t, f)
	if _, err := mb.Release(context.Background(), "missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("got %v, want ErrNotFound", err)
	}
}

func TestMusicBrainzKeepsItsDistance(t *testing.T) {
	f := &fakeMusicBrainz{}
	mb, slept := newTestMusicBrainz(t, f)
	mb.Gap = time.Hour
	for range 3 {
		if _, err := mb.SearchReleases(context.Background(), "Isis", "Celestial", 5); err != nil {
			t.Fatal(err)
		}
	}
	// the first request goes straight away; the others wait out the gap
	if len(*slept) != 2 {
		t.Fatalf("slept %d times, want 2", len(*slept))
	}
	for _, d := range *slept {
		if d < 59*time.Minute {
			t.Errorf("slept %v, want about the gap", d)
		}
	}
	q := f.requests[0].URL.Query().Get("query")
	if q != `release:"Celestial" AND artist:"Isis"` {
		t.Errorf("query %q", q)
	}
}
