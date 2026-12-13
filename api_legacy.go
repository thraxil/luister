package main

// Endpoints the server-rendered template pages still call. They go when the
// templates do.

import (
	"fmt"
	"net/http"
	"strconv"

	"github.com/gorilla/mux"
)

// PlayHandler records a play.
func (s Server) PlayHandler(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(mux.Vars(r)["song"])
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if err := s.Store.RecordPlay(id); err != nil {
		lookupFailed(w, r, err)
		return
	}
	_, _ = fmt.Fprintf(w, "ok")
}

// RatingHandler sets a song's rating from a form post.
func (s Server) RatingHandler(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(mux.Vars(r)["song"])
	if err != nil {
		http.NotFound(w, r)
		return
	}
	rating, err := strconv.Atoi(r.FormValue("rating"))
	if err != nil || rating < 0 || rating > 5 {
		http.Error(w, "rating must be a number from 0 to 5", http.StatusBadRequest)
		return
	}
	if err := s.Store.SetRating(id, rating); err != nil {
		lookupFailed(w, r, err)
		return
	}
	_, _ = fmt.Fprintf(w, "ok")
}

// randomSong is the shape random.html expects from /api/random/.
type randomSong struct {
	Title     string
	Track     int
	SongURL   string
	Artist    string
	ArtistID  string
	ArtistURL string
	Album     string
	AlbumID   string
	AlbumURL  string
	URL       string
	ID        string
	PlayURL   string
	Rating    int
}

// SingleRandomHandler returns one random playable song for random.html.
func (s Server) SingleRandomHandler(w http.ResponseWriter, r *http.Request) {
	songs, err := s.Store.RandomSongs(1)
	if err != nil {
		serverError(w, err)
		return
	}
	if len(songs) == 0 {
		http.Error(w, "no playable songs", http.StatusNotFound)
		return
	}
	song := songs[0]
	writeJSON(w, http.StatusOK, randomSong{
		Title:     song.DisplayTitle(),
		Track:     song.Track,
		SongURL:   song.URL(),
		Artist:    song.Artist.DisplayName(),
		ArtistID:  strconv.Itoa(song.ArtistID),
		ArtistURL: song.Artist.URL(),
		Album:     song.Album.DisplayName(),
		AlbumID:   strconv.Itoa(song.AlbumID),
		AlbumURL:  song.Album.URL(),
		URL:       song.HakmesURL(),
		ID:        strconv.Itoa(song.ID),
		PlayURL:   song.PlayURL(),
		Rating:    song.Rating,
	})
}
