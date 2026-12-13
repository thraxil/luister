package main

import (
	"errors"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/gorilla/mux"
	"github.com/thraxil/paginate"
	"gorm.io/gorm"
)

var templateDir = "templates"

type Server struct {
	DB    *gorm.DB
	Store Store
}

type indexPage struct {
	Title        string
	TotalSongs   int
	UnratedCnt   int
	TotalArtists int
	RecentSongs  []Song
	RecentPlays  []Play
}

func (s Server) IndexHandler(w http.ResponseWriter, r *http.Request) {
	cnt, _ := s.Store.CountSongs()
	unratedCnt, _ := s.Store.CountUnratedSongs()
	artistCnt, _ := s.Store.CountArtists()
	songs, _ := s.Store.GetRecentSongs(10)
	plays, _ := s.Store.GetRecentPlays(25)

	p := indexPage{
		Title:        "Luister",
		TotalSongs:   int(cnt),
		UnratedCnt:   int(unratedCnt),
		TotalArtists: int(artistCnt),
		RecentSongs:  songs,
		RecentPlays:  plays,
	}
	t := getTemplate("index.html")
	err := t.Execute(w, p)
	if err != nil {
		fmt.Printf("Template execute error: %v\n", err)
	}
}

func (s Server) VueHandler(w http.ResponseWriter, r *http.Request) {
	http.ServeFile(w, r, "./frontend/dist/index.html")
}

type songPage struct {
	Title string
	Song  Song
	File  File
}

func (s Server) SongHandler(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	songID := vars["song"]

	var song Song
	err := s.DB.Preload("Artist").Preload("Album").Preload("Year").Preload("Tags").First(&song, songID).Error
	if err != nil {
		lookupFailed(w, r, err)
		return
	}

	// a song may have no file; the page shows empty file details
	var file File
	s.DB.Where("song_id = ?", songID).Limit(1).Find(&file)

	p := songPage{
		Title: song.Title,
		Song:  song,
		File:  file,
	}
	t := getTemplate("song.html")
	err = t.Execute(w, p)
	if err != nil {
		fmt.Printf("Template execute error: %v\n", err)
	}
}

func (s Server) EditSongHandler(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	songID := vars["song"]

	var song Song
	if err := s.DB.First(&song, songID).Error; err != nil {
		lookupFailed(w, r, err)
		return
	}

	song, err := song.UpdateTitle(s.DB, r.FormValue("title"))
	if err != nil {
		serverError(w, err)
		return
	}
	http.Redirect(w, r, song.URL(), http.StatusFound)
}

func (s Server) TagSongHandler(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	songID := vars["song"]

	var song Song
	if err := s.DB.First(&song, songID).Error; err != nil {
		lookupFailed(w, r, err)
		return
	}

	names := parseTags(r.FormValue("tags"))
	err := s.DB.Transaction(func(tx *gorm.DB) error {
		if len(names) == 0 {
			return tx.Model(&song).Association("Tags").Clear()
		}
		tags := make([]Tag, len(names))
		for i, name := range names {
			if err := tx.Where(Tag{Name: name}).FirstOrCreate(&tags[i]).Error; err != nil {
				return err
			}
		}
		return tx.Model(&song).Association("Tags").Replace(tags)
	})
	if err != nil {
		serverError(w, err)
		return
	}

	http.Redirect(w, r, song.URL(), http.StatusFound)
}

type tagPage struct {
	Title string
	Tag   Tag
	Songs []Song
}

func (s Server) TagHandler(w http.ResponseWriter, r *http.Request) {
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

	p := tagPage{
		Title: tag.Name,
		Tag:   tag,
		Songs: songs,
	}
	t := getTemplate("tag.html")
	err := t.Execute(w, p)
	if err != nil {
		fmt.Printf("Template execute error: %v\n", err)
	}
}

type tagsPage struct {
	Title string
	Tags  []Tag
}

func (s Server) TagsHandler(w http.ResponseWriter, r *http.Request) {
	var tags []Tag
	s.DB.Order("upper(name) asc").Find(&tags)

	p := tagsPage{
		Title: "Tags",
		Tags:  tags,
	}
	t := getTemplate("tags.html")
	err := t.Execute(w, p)
	if err != nil {
		fmt.Printf("Template execute error: %v\n", err)
	}
}

type albumPage struct {
	Title string
	Album Album
	Songs []Song
}

func (s Server) AlbumHandler(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	albumID := vars["album"]

	var album Album
	if err := s.DB.Preload("Artist").First(&album, albumID).Error; err != nil {
		lookupFailed(w, r, err)
		return
	}

	var songs []Song
	_ = s.DB.Model(&album).Order("track asc").Preload("Files").Association("Songs").Find(&songs)

	p := albumPage{
		Title: album.Name,
		Album: album,
		Songs: songs,
	}
	t := getTemplate("album.html")
	err := t.Execute(w, p)
	if err != nil {
		fmt.Printf("Template execute error: %v\n", err)
	}
}

func (s Server) EditAlbumHandler(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	albumID := vars["album"]

	var album Album
	if err := s.DB.First(&album, albumID).Error; err != nil {
		lookupFailed(w, r, err)
		return
	}

	album, err := album.UpdateName(s.DB, r.FormValue("name"))
	if err != nil {
		serverError(w, err)
		return
	}
	http.Redirect(w, r, album.URL(), http.StatusFound)
}

type artistPage struct {
	Title  string
	Artist Artist
	Albums []Album
	Songs  []Song
}

func (s Server) ArtistHandler(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	artistID := vars["artist"]

	var artist Artist
	if err := s.DB.First(&artist, artistID).Error; err != nil {
		lookupFailed(w, r, err)
		return
	}

	var albums []Album
	_ = s.DB.Model(&artist).Preload("Year").Order("upper(name) asc").Association("Albums").Find(&albums)

	var songs []Song
	s.DB.Where("artist_id = ?", artistID).Order("rating desc, album_id asc, track asc").Preload("Album").Find(&songs)

	p := artistPage{
		Title:  artist.Name,
		Artist: artist,
		Albums: albums,
		Songs:  songs,
	}
	t := getTemplate("artist.html")
	err := t.Execute(w, p)
	if err != nil {
		fmt.Printf("Template execute error: %v\n", err)
	}
}

func (s Server) EditArtistHandler(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	artistID := vars["artist"]

	var artist Artist
	if err := s.DB.First(&artist, artistID).Error; err != nil {
		lookupFailed(w, r, err)
		return
	}

	artist, err := artist.UpdateName(s.DB, r.FormValue("name"))
	if err != nil {
		serverError(w, err)
		return
	}
	http.Redirect(w, r, artist.URL(), http.StatusFound)
}

type artistsPage struct {
	Title   string
	Artists []Artist
	Page    paginate.Page
}

type paginatedArtists struct {
	db  *gorm.DB
	cnt int
}

func NewPaginatedArtists(db *gorm.DB, cnt int) paginatedArtists {
	return paginatedArtists{db: db, cnt: cnt}
}

func (p paginatedArtists) TotalItems() int {
	return p.cnt
}

func (p paginatedArtists) ItemRange(offset, count int) []interface{} {
	var artists []Artist

	p.db.Model(&Artist{}).Order("upper(name) asc").Offset(offset).Limit(count).Find(&artists)

	out := make([]interface{}, len(artists))
	for j, v := range artists {
		out[j] = v
	}
	return out
}

func (s Server) ArtistsHandler(w http.ResponseWriter, r *http.Request) {
	var cnt int64
	s.DB.Model(&Artist{}).Count(&cnt)
	index := NewPaginatedArtists(s.DB, int(cnt))
	var p = paginate.Paginator{ItemList: index, PerPage: 100}
	page := p.GetPage(r)
	iartists := page.Items()
	artists := make([]Artist, len(iartists))
	for i, v := range iartists {
		artists[i] = v.(Artist)
	}

	ap := artistsPage{
		Title:   "all artists",
		Artists: artists,
		Page:    page,
	}
	t := getTemplate("artists.html")
	err := t.Execute(w, ap)
	if err != nil {
		fmt.Printf("Template execute error: %v\n", err)
	}
}

type searchPage struct {
	Title   string
	Query   string
	Artists []Artist
	Albums  []Album
	Songs   []Song
}

func (s Server) SearchHandler(w http.ResponseWriter, r *http.Request) {
	query := r.FormValue("q")
	// TODO: strip/normalize

	if query == "" {
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}

	var artists []Artist
	s.DB.Where("name ILIKE ?", "%"+query+"%").Order("upper(name) asc").Find(&artists)

	var albums []Album
	s.DB.Where("name ILIKE ?", "%"+query+"%").Order("upper(name) asc").Preload("Artist").Preload("Year").Find(&albums)

	var songs []Song
	s.DB.Where("title ILIKE ?", "%"+query+"%").Order("upper(title) asc").Preload("Artist").Preload("Album").Find(&songs)

	p := searchPage{
		Title:   "search results for '" + query + "'",
		Query:   query,
		Artists: artists,
		Albums:  albums,
		Songs:   songs,
	}
	t := getTemplate("search.html")
	err := t.Execute(w, p)
	if err != nil {
		fmt.Printf("Template execute error: %v\n", err)
	}
}

type randomPage struct {
	Title string
	Songs []Song
}

func (s Server) RandomHandler(w http.ResponseWriter, r *http.Request) {
	n := 25

	var songs []Song
	s.DB.Model(&Song{}).Order("random()").Limit(n).Preload("Files").Preload("Artist").Preload("Album").Find(&songs)

	p := randomPage{
		Title: "random playlist",
		Songs: songs,
	}
	t := getTemplate("random.html")
	err := t.Execute(w, p)
	if err != nil {
		fmt.Printf("Template execute error: %v\n", err)
	}
}

func getTemplate(filename string) *template.Template {
	var t = template.New("base.html")
	return template.Must(t.ParseFiles(
		filepath.Join(templateDir, "base.html"),
		filepath.Join(templateDir, filename),
	))
}

// parseTags splits a comma-separated tag list into trimmed, non-empty,
// distinct tag names, in the order given.
func parseTags(input string) []string {
	var names []string
	seen := map[string]bool{}
	for _, t := range strings.Split(input, ",") {
		t = strings.Trim(t, " \n\r\t,\"'!?")
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		names = append(names, t)
	}
	return names
}

// lookupFailed responds 404 if err is a missing record, 500 otherwise.
func lookupFailed(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		http.NotFound(w, r)
		return
	}
	serverError(w, err)
}

func serverError(w http.ResponseWriter, err error) {
	log.Printf("internal error: %v", err)
	http.Error(w, "internal error", http.StatusInternalServerError)
}
