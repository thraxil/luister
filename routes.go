package main

import (
	"io/fs"
	"net/http"
	"os"
	"slices"
	"strings"

	"github.com/prometheus/client_golang/prometheus/promhttp"
	"gorm.io/gorm"
)

type Server struct {
	Store Store
	// Frontend holds the built Vue app: index.html and assets/.
	Frontend fs.FS
	// Enrich runs MusicBrainz enrichment from the web app.
	Enrich *EnrichJob
}

// NewServer makes a server on db. Enrichment is available if
// LUISTER_MB_CONTACT is set, and identifies songs by their audio if AcoustID
// is set up too.
func NewServer(db *gorm.DB) Server {
	var mb *MusicBrainz
	contact := strings.TrimSpace(os.Getenv("LUISTER_MB_CONTACT"))
	if contact != "" {
		mb = NewMusicBrainz(contact)
	}
	job := NewEnrichJob(db, mb)
	job.UseFingerprinter(newFingerprinterFromEnv())
	if mb != nil {
		job.UseCovers(NewCoverFinder(contact))
	}
	return Server{Store: &DBStore{DB: db}, Frontend: frontendFS(), Enrich: job}
}

func (s Server) Routes() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/index", s.apiIndex)
	mux.HandleFunc("GET /api/songs", s.apiRecentSongs)
	mux.HandleFunc("POST /api/songs/edit", s.apiEditSongs)
	mux.HandleFunc("GET /api/names", s.apiNames)
	mux.HandleFunc("GET /api/songs/{id}", s.apiSong)
	mux.HandleFunc("PATCH /api/songs/{id}", s.apiEditSong)
	mux.HandleFunc("PUT /api/songs/{id}/tags", s.apiSetSongTags)
	mux.HandleFunc("PUT /api/songs/{id}/rating", s.apiSetRating)
	mux.HandleFunc("POST /api/songs/{id}/plays", s.apiRecordPlay)
	mux.HandleFunc("GET /api/plays", s.apiRecentPlays)
	mux.HandleFunc("GET /api/albums/{id}", s.apiAlbum)
	mux.HandleFunc("PATCH /api/albums/{id}", s.apiEditAlbum)
	mux.HandleFunc("POST /api/albums/{id}/tags", s.apiTagAlbum)
	mux.HandleFunc("GET /api/artists", s.apiArtists)
	mux.HandleFunc("GET /api/artists/{id}", s.apiArtist)
	mux.HandleFunc("PATCH /api/artists/{id}", s.apiEditArtist)
	mux.HandleFunc("GET /api/search", s.apiSearch)
	mux.HandleFunc("GET /api/random", s.apiRandom)
	mux.HandleFunc("GET /api/random/album", s.apiRandomAlbum)
	mux.HandleFunc("GET /api/stats", s.apiStats)
	mux.HandleFunc("GET /api/stats/rediscover", s.apiRediscover)
	mux.HandleFunc("GET /api/tags", s.apiTags)
	mux.HandleFunc("GET /api/tags/{name}", s.apiTag)
	mux.HandleFunc("GET /api/playlists", s.apiPlaylists)
	mux.HandleFunc("POST /api/playlists", s.apiCreatePlaylist)
	mux.HandleFunc("GET /api/playlists/{id}", s.apiPlaylist)
	mux.HandleFunc("PATCH /api/playlists/{id}", s.apiRenamePlaylist)
	mux.HandleFunc("DELETE /api/playlists/{id}", s.apiDeletePlaylist)
	mux.HandleFunc("PUT /api/playlists/{id}/songs", s.apiSetPlaylistSongs)
	mux.HandleFunc("POST /api/playlists/{id}/songs", s.apiAppendPlaylistSongs)
	mux.HandleFunc("GET /api/changes", s.apiChanges)
	mux.HandleFunc("POST /api/changes/undo", s.apiUndoChanges)
	mux.HandleFunc("GET /api/enrich", s.apiEnrichStatus)
	mux.HandleFunc("POST /api/enrich", s.apiStartEnrich)
	mux.HandleFunc("DELETE /api/enrich", s.apiStopEnrich)
	mux.HandleFunc("POST /api/albums/{id}/lookup", s.apiLookUpAlbum)
	mux.Handle("/api/", apiFallback(mux))

	mux.Handle("GET /metrics", promhttp.Handler())

	// URLs from before the app took over the whole site
	mux.Handle("/app", redirectTo(func(string) string { return "/" }))
	mux.Handle("/app/", redirectTo(fromApp))
	mux.Handle("/vue/", redirectTo(func(string) string { return "/" }))
	// the random playlist page is now the player's radio mode
	mux.Handle("/random/", redirectTo(func(string) string { return "/" }))

	mux.Handle("GET /assets/", s.assetsHandler())
	// any method, so this doesn't conflict with the method-less "/api/"
	mux.HandleFunc("/", s.appHandler)
	return mux
}

var apiMethods = []string{"GET", "POST", "PUT", "PATCH", "DELETE"}

// apiFallback answers /api/ requests no route took: 405 (with Allow) if the
// path exists for other methods, otherwise 404. ServeMux would pick this
// catch-all over its own 405, since the catch-all matches any method.
func apiFallback(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var allowed []string
		for _, method := range apiMethods {
			probe := r.Clone(r.Context())
			probe.Method = method
			if _, pattern := mux.Handler(probe); pattern != "/api/" {
				allowed = append(allowed, method)
			}
		}
		if len(allowed) > 0 && !slices.Contains(allowed, r.Method) {
			w.Header().Set("Allow", strings.Join(allowed, ", "))
			apiMethodNotAllowed(w, r)
			return
		}
		apiNotFound(w, r)
	})
}
