package main

import (
	"net/http"
	"strings"

	"github.com/gorilla/mux"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"gorm.io/gorm"
)

func NewServer(db *gorm.DB) Server {
	return Server{DB: db, Store: &DBStore{DB: db}}
}

func (s Server) Routes() http.Handler {
	r := mux.NewRouter()

	r.HandleFunc("/api/index", s.apiIndex).Methods("GET")
	r.HandleFunc("/api/songs/{id:[0-9]+}", s.apiSong).Methods("GET")
	r.HandleFunc("/api/songs/{id:[0-9]+}", s.apiEditSong).Methods("PATCH")
	r.HandleFunc("/api/songs/{id:[0-9]+}/tags", s.apiSetSongTags).Methods("PUT")
	r.HandleFunc("/api/songs/{id:[0-9]+}/rating", s.apiSetRating).Methods("PUT")
	r.HandleFunc("/api/songs/{id:[0-9]+}/plays", s.apiRecordPlay).Methods("POST")
	r.HandleFunc("/api/plays", s.apiRecentPlays).Methods("GET")
	r.HandleFunc("/api/albums/{id:[0-9]+}", s.apiAlbum).Methods("GET")
	r.HandleFunc("/api/albums/{id:[0-9]+}", s.apiEditAlbum).Methods("PATCH")
	r.HandleFunc("/api/artists", s.apiArtists).Methods("GET")
	r.HandleFunc("/api/artists/{id:[0-9]+}", s.apiArtist).Methods("GET")
	r.HandleFunc("/api/artists/{id:[0-9]+}", s.apiEditArtist).Methods("PATCH")
	r.HandleFunc("/api/search", s.apiSearch).Methods("GET")
	r.HandleFunc("/api/random", s.apiRandom).Methods("GET")
	r.HandleFunc("/api/tags", s.apiTags).Methods("GET")
	r.HandleFunc("/api/tags/{name}", s.apiTag).Methods("GET")

	// Legacy JSON endpoints used by the template pages and the /vue/ app.
	// They go when those do.
	r.HandleFunc("/api/tags/", s.TagsAPIHandler)
	r.HandleFunc("/api/tags/{tag}/", s.TagAPIHandler)
	r.HandleFunc("/api/random/", s.SingleRandomHandler)
	r.HandleFunc("/api/randomPlaylist/", s.RandomPlaylistHandler)
	r.HandleFunc("/api/recentlyPlayed/", s.RecentlyPlayedAPIHandler)

	r.HandleFunc("/", s.IndexHandler)
	r.HandleFunc("/vue/", s.VueHandler)
	r.HandleFunc("/s/{song}/", s.SongHandler).Methods("GET")
	r.HandleFunc("/s/{song}/", s.EditSongHandler).Methods("POST")
	r.HandleFunc("/s/{song}/tag/", s.TagSongHandler).Methods("POST")
	r.HandleFunc("/p/{song}/", s.PlayHandler).Methods("POST")
	r.HandleFunc("/r/{song}/", s.RatingHandler).Methods("POST")
	r.HandleFunc("/al/{album}/", s.AlbumHandler).Methods("GET")
	r.HandleFunc("/al/{album}/", s.EditAlbumHandler).Methods("POST")
	r.HandleFunc("/ar/{artist}/", s.ArtistHandler).Methods("GET")
	r.HandleFunc("/ar/{artist}/", s.EditArtistHandler).Methods("POST")
	r.HandleFunc("/t/{tag}/", s.TagHandler)
	r.HandleFunc("/t/", s.TagsHandler)
	r.HandleFunc("/ar/", s.ArtistsHandler)
	r.HandleFunc("/search/", s.SearchHandler)
	r.HandleFunc("/random/", s.RandomHandler)

	r.PathPrefix("/dist/").Handler(http.StripPrefix("/dist/", http.FileServer(http.Dir("./frontend/dist/"))))
	r.Handle("/metrics", promhttp.Handler())

	// The API routes are on the root router, not a subrouter: mux reports a
	// method mismatch inside a subrouter as not found.
	r.NotFoundHandler = http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if isAPI(req) {
			apiNotFound(w, req)
			return
		}
		http.NotFound(w, req)
	})
	r.MethodNotAllowedHandler = http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if isAPI(req) {
			apiMethodNotAllowed(w, req)
			return
		}
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	})
	return r
}

func isAPI(r *http.Request) bool {
	return strings.HasPrefix(r.URL.Path, "/api/")
}
