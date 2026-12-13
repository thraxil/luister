package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func appServer(t *testing.T) http.Handler {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("index.html", "<div id=app></div>")
	write("assets/index-abc123.js", "console.log(1)")
	s := NewServer(SetupTestDB(t))
	s.FrontendDir = dir
	return s.Routes()
}

func get(h http.Handler, path string) *httptest.ResponseRecorder {
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest("GET", path, nil))
	return rr
}

func TestAppServesIndexForEveryPath(t *testing.T) {
	h := appServer(t)
	for _, path := range []string{"/app/", "/app/t/", "/app/t/ambient/", "/app/no/such/page"} {
		rr := get(h, path)
		if rr.Code != 200 || !strings.Contains(rr.Body.String(), "id=app") {
			t.Errorf("%s: got %d %q, want the app page", path, rr.Code, rr.Body.String())
		}
		if cc := rr.Header().Get("Cache-Control"); cc != "no-cache" {
			t.Errorf("%s: Cache-Control %q, want no-cache", path, cc)
		}
	}
}

func TestAppRedirects(t *testing.T) {
	h := appServer(t)
	for _, path := range []string{"/app", "/vue/"} {
		rr := get(h, path)
		if rr.Code != http.StatusMovedPermanently || rr.Header().Get("Location") != "/app/" {
			t.Errorf("%s: got %d to %q, want a redirect to /app/", path, rr.Code, rr.Header().Get("Location"))
		}
	}
}

func TestHashedAssetsAreCachedForGood(t *testing.T) {
	h := appServer(t)
	rr := get(h, "/dist/assets/index-abc123.js")
	if rr.Code != 200 || !strings.Contains(rr.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("got %d, Cache-Control %q", rr.Code, rr.Header().Get("Cache-Control"))
	}
	if rr := get(h, "/dist/index.html"); strings.Contains(rr.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("index.html must not be cached for good")
	}
}
