package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"

	"github.com/gorilla/mux"
)

func (s Server) RecentlyPlayedAPIHandler(w http.ResponseWriter, r *http.Request) {
	n := 10
	var plays []Play
	s.DB.Limit(n).Order("created_at desc").Preload(
		"Song").Preload("Song.Artist").Preload("Song.Album").Preload("Song.Files").Find(&plays)

	randomSongs := make([]randomSong, len(plays))
	for i, play := range plays {
		randomSongs[i] = randomSong{
			Title:     play.Song.DisplayTitle(),
			Track:     play.Song.Track,
			SongURL:   play.Song.URL(),
			Artist:    play.Song.Artist.DisplayName(),
			ArtistID:  fmt.Sprintf("%d", play.Song.Artist.ID),
			ArtistURL: play.Song.Artist.URL(),
			Album:     play.Song.Album.DisplayName(),
			AlbumID:   fmt.Sprintf("%d", play.Song.Album.ID),
			AlbumURL:  play.Song.Album.URL(),
			URL:       play.Song.HakmesURL(),
			ID:        fmt.Sprintf("%d", play.Song.ID),
			PlayURL:   play.Song.PlayURL(),
			Rating:    play.Song.Rating,
		}
	}

	p := struct{ Plays []randomSong }{
		Plays: randomSongs,
	}

	b, _ := json.Marshal(p)
	w.Header().Set("Content-Type", "application/json")
	_, err := w.Write(b)
	if err != nil {
		fmt.Printf("Error writing response: %v\n", err)
	}
}

func (s Server) PlayHandler(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	songID, err := strconv.Atoi(vars["song"])
	if err != nil {
		http.NotFound(w, r)
		return
	}
	var song Song
	if err := s.DB.Select("id").First(&song, songID).Error; err != nil {
		lookupFailed(w, r, err)
		return
	}

	if err := s.DB.Create(&Play{SongID: songID}).Error; err != nil {
		serverError(w, err)
		return
	}
	_, err = fmt.Fprintf(w, "ok")
	if err != nil {
		fmt.Printf("Error writing response: %v\n", err)
	}
}

func (s Server) RatingHandler(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	songID, err := strconv.Atoi(vars["song"])
	if err != nil {
		http.NotFound(w, r)
		return
	}

	rating, err := strconv.Atoi(r.FormValue("rating"))
	if err != nil || rating < 0 || rating > 5 {
		http.Error(w, "rating must be a number from 0 to 5", http.StatusBadRequest)
		return
	}
	res := s.DB.Model(&Song{}).Where("id = ?", songID).Update("rating", rating)
	if res.Error != nil {
		serverError(w, res.Error)
		return
	}
	if res.RowsAffected == 0 {
		http.NotFound(w, r)
		return
	}
	_, err = fmt.Fprintf(w, "ok")
	if err != nil {
		fmt.Printf("Error writing response: %v\n", err)
	}
}

func (s Server) TagAPIHandler(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	tagName := vars["tag"]

	var tag Tag
	if err := s.DB.Where("name = ?", tagName).First(&tag).Error; err != nil {
		lookupFailed(w, r, err)
		return
	}

	var songs []Song
	s.DB.Table("songs").
		Joins("JOIN song_tags on song_tags.tag_id=? AND song_tags.song_id=songs.id", tag.ID).
		Preload("Artist").
		Preload("Album").
		Preload("Files").
		Find(&songs)

	randomSongs := make([]randomSong, len(songs))
	for i, song := range songs {
		randomSongs[i] = randomSong{
			Title:     song.DisplayTitle(),
			Track:     song.Track,
			SongURL:   song.URL(),
			Artist:    song.Artist.DisplayName(),
			ArtistID:  fmt.Sprintf("%d", song.Artist.ID),
			ArtistURL: song.Artist.URL(),
			Album:     song.Album.DisplayName(),
			AlbumID:   fmt.Sprintf("%d", song.Album.ID),
			AlbumURL:  song.Album.URL(),
			URL:       song.HakmesURL(),
			ID:        fmt.Sprintf("%d", song.ID),
			PlayURL:   song.PlayURL(),
			Rating:    song.Rating,
		}
	}

	p := struct {
		Tag   Tag
		Songs []randomSong
	}{
		Tag:   tag,
		Songs: randomSongs,
	}
	b, _ := json.Marshal(p)
	w.Header().Set("Content-Type", "application/json")
	_, err := w.Write(b)
	if err != nil {
		fmt.Printf("Error writing response: %v\n", err)
	}
}

func (s Server) TagsAPIHandler(w http.ResponseWriter, r *http.Request) {
	var tags []Tag
	s.DB.Order("upper(name) asc").Find(&tags)

	p := struct{ Tags []Tag }{
		Tags: tags,
	}
	b, _ := json.Marshal(p)
	w.Header().Set("Content-Type", "application/json")
	_, err := w.Write(b)
	if err != nil {
		fmt.Printf("Error writing response: %v\n", err)
	}
}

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

func (s Server) NRandomSongs(n int) []randomSong {
	var songs []Song

	// only songs that have a file can be played
	s.DB.Model(&Song{}).
		Where("EXISTS (SELECT 1 FROM files WHERE files.song_id = songs.id)").
		Order("random()").Limit(n).Preload(
		"Files").Preload(
		"Artist").Preload("Album").Find(&songs)

	randomSongs := make([]randomSong, len(songs))
	for i, song := range songs {
		randomSongs[i] = randomSong{
			Title:     song.DisplayTitle(),
			Track:     song.Track,
			SongURL:   song.URL(),
			Artist:    song.Artist.DisplayName(),
			ArtistID:  fmt.Sprintf("%d", song.Artist.ID),
			ArtistURL: song.Artist.URL(),
			Album:     song.Album.DisplayName(),
			AlbumID:   fmt.Sprintf("%d", song.Album.ID),
			AlbumURL:  song.Album.URL(),
			URL:       song.HakmesURL(),
			ID:        fmt.Sprintf("%d", song.ID),
			PlayURL:   song.PlayURL(),
			Rating:    song.Rating,
		}
	}
	return randomSongs
}

func (s Server) SingleRandomHandler(w http.ResponseWriter, r *http.Request) {
	songs := s.NRandomSongs(1)
	if len(songs) == 0 {
		http.Error(w, "no playable songs", http.StatusNotFound)
		return
	}
	b, _ := json.Marshal(songs[0])
	w.Header().Set("Content-Type", "application/json")
	_, err := w.Write(b)
	if err != nil {
		fmt.Printf("Error writing response: %v\n", err)
	}
}

func (s Server) RandomPlaylistHandler(w http.ResponseWriter, r *http.Request) {
	songs := s.NRandomSongs(5)
	p := struct{ Songs []randomSong }{
		Songs: songs,
	}
	b, _ := json.Marshal(p)
	w.Header().Set("Content-Type", "application/json")
	_, err := w.Write(b)
	if err != nil {
		fmt.Printf("Error writing response: %v\n", err)
	}
}
