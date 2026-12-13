package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func appServer(t *testing.T, frontend fstest.MapFS) http.Handler {
	t.Helper()
	s := NewServer(SetupTestDB(t))
	s.Frontend = frontend
	return s.Routes()
}

var builtFrontend = fstest.MapFS{
	"index.html":             {Data: []byte("<div id=app></div>")},
	"assets/index-abc123.js": {Data: []byte("console.log(1)")},
}

func request(h http.Handler, method, path string) *httptest.ResponseRecorder {
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(method, path, nil))
	return rr
}

func TestAppServesIndexForPages(t *testing.T) {
	h := appServer(t, builtFrontend)
	for _, path := range []string{"/", "/ar/", "/ar/12/", "/al/3/", "/s/45/", "/t/ambient/", "/search/?q=x", "/no/such/page"} {
		rr := request(h, "GET", path)
		if rr.Code != 200 || !strings.Contains(rr.Body.String(), "id=app") {
			t.Errorf("%s: got %d %q, want the app page", path, rr.Code, rr.Body.String())
		}
		if cc := rr.Header().Get("Cache-Control"); cc != "no-cache" {
			t.Errorf("%s: Cache-Control %q, want no-cache", path, cc)
		}
		if ct := rr.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
			t.Errorf("%s: Content-Type %q, want text/html", path, ct)
		}
	}
	if rr := request(h, "HEAD", "/ar/1/"); rr.Code != 200 {
		t.Errorf("HEAD: got %d, want 200", rr.Code)
	}
}

func TestAppWithoutBuiltFrontend(t *testing.T) {
	h := appServer(t, fstest.MapFS{})
	rr := request(h, "GET", "/")
	if rr.Code != http.StatusServiceUnavailable || !strings.Contains(rr.Body.String(), "make frontend") {
		t.Errorf("got %d %q, want 503 saying to build the frontend", rr.Code, rr.Body.String())
	}
}

func TestAssets(t *testing.T) {
	h := appServer(t, builtFrontend)
	rr := request(h, "GET", "/assets/index-abc123.js")
	if rr.Code != 200 || rr.Body.String() != "console.log(1)" {
		t.Errorf("got %d %q", rr.Code, rr.Body.String())
	}
	if cc := rr.Header().Get("Cache-Control"); !strings.Contains(cc, "immutable") {
		t.Errorf("Cache-Control %q, want immutable", cc)
	}
	if rr := request(h, "GET", "/assets/gone-123.js"); rr.Code != 404 {
		t.Errorf("missing asset: got %d, want 404 (not the app page)", rr.Code)
	}
}

func TestOldURLsRedirect(t *testing.T) {
	h := appServer(t, builtFrontend)
	cases := map[string]string{
		"/app":             "/",
		"/app/":            "/",
		"/app/ar/12/":      "/ar/12/",
		"/app/ar/?page=3":  "/ar/?page=3",
		"/app/search/?q=a": "/search/?q=a",
		"/vue/":            "/",
		"/random/":         "/",
	}
	for from, to := range cases {
		rr := request(h, "GET", from)
		if rr.Code != http.StatusMovedPermanently || rr.Header().Get("Location") != to {
			t.Errorf("%s: got %d to %q, want 301 to %q", from, rr.Code, rr.Header().Get("Location"), to)
		}
	}
}

func TestAPIFallback(t *testing.T) {
	h := appServer(t, builtFrontend)

	rr := request(h, "DELETE", "/api/songs/1")
	if rr.Code != 405 || rr.Header().Get("Allow") != "GET, PATCH" {
		t.Errorf("DELETE song: got %d Allow %q, want 405 Allow \"GET, PATCH\"", rr.Code, rr.Header().Get("Allow"))
	}
	if !strings.Contains(rr.Body.String(), `"error"`) {
		t.Errorf("405 body %q, want a JSON error", rr.Body.String())
	}

	for _, path := range []string{"/api/nothing", "/api/songs/1/nothing", "/api/"} {
		rr := request(h, "GET", path)
		if rr.Code != 404 || !strings.Contains(rr.Body.String(), `"not found"`) {
			t.Errorf("%s: got %d %q, want a JSON 404", path, rr.Code, rr.Body.String())
		}
	}
}

func TestTemplateEndpointsAreGone(t *testing.T) {
	h := appServer(t, builtFrontend)
	for _, path := range []string{"/p/1/", "/r/1/", "/s/1/tag/"} {
		if rr := request(h, "POST", path); rr.Code != 405 {
			t.Errorf("POST %s: got %d, want 405", path, rr.Code)
		}
	}
}
