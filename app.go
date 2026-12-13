package main

import (
	"errors"
	"io/fs"
	"net/http"
	"strings"
)

// appHandler serves the Vue app's page for any path that isn't the API or
// an asset; the app's router works out which page to show.
func (s Server) appHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	page, err := fs.ReadFile(s.Frontend, "index.html")
	if errors.Is(err, fs.ErrNotExist) {
		http.Error(w, "The frontend hasn't been built. Run: make frontend", http.StatusServiceUnavailable)
		return
	}
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	// new builds change the asset names in index.html, so always revalidate
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(page)
}

// assetsHandler serves the built JS and CSS. Their names include a content
// hash, so they can be cached for good. A missing asset is a 404, never the
// app page.
func (s Server) assetsHandler() http.Handler {
	files := http.FileServerFS(s.Frontend)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		files.ServeHTTP(w, r)
	})
}

// redirectTo sends old URLs on to where the page lives now.
func redirectTo(rewrite func(path string) string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		target := rewrite(r.URL.Path)
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, target, http.StatusMovedPermanently)
	}
}

// fromApp maps /app/ar/1/ (where the app lived before) to /ar/1/.
func fromApp(path string) string {
	return "/" + strings.TrimPrefix(strings.TrimPrefix(path, "/app"), "/")
}
