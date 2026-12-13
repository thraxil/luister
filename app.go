package main

import (
	"net/http"
	"path/filepath"
	"strings"
)

// AppHandler serves the Vue app's page for every path under /app/; the
// app's router works out which page to show.
func (s Server) AppHandler(w http.ResponseWriter, r *http.Request) {
	// new builds change the asset names in index.html, so always revalidate
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFile(w, r, filepath.Join(s.FrontendDir, "index.html"))
}

// distHandler serves the built frontend. Files under assets/ have a content
// hash in their names, so they can be cached for good.
func (s Server) distHandler() http.Handler {
	files := http.FileServer(http.Dir(s.FrontendDir))
	return http.StripPrefix("/dist/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		files.ServeHTTP(w, r)
	}))
}
