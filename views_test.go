package main

import (
	"github.com/gorilla/mux"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestIndexHandler(t *testing.T) {
	db := SetupTestDB(t)
	artist := Artist{Name: "Test Artist"}
	db.Create(&artist)
	recent := Song{Title: "Test Song", ArtistID: artist.ID}
	db.Create(&recent)
	played := Song{Title: "Played Song", ArtistID: artist.ID}
	db.Create(&played)
	db.Create(&Play{SongID: played.ID})

	rr := httptest.NewRecorder()
	NewServer(db).IndexHandler(rr, httptest.NewRequest("GET", "/", nil))

	if rr.Code != http.StatusOK {
		t.Errorf("got status %d, want 200", rr.Code)
	}
	for _, want := range []string{"Luister", "Test Song", "Played Song"} {
		if !strings.Contains(rr.Body.String(), want) {
			t.Errorf("body missing %q", want)
		}
	}
}

func SetupTestDB(t *testing.T) *gorm.DB {
	db, err := gorm.Open(sqlite.Open("file::memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("failed to connect database: %v", err)
	}
	// each connection to :memory: is a separate, empty database
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	err = db.AutoMigrate(&Song{}, &Artist{}, &Album{}, &Tag{}, &Play{}, &File{}, &Year{})
	if err != nil {
		t.Fatalf("failed to migrate database: %v", err)
	}
	return db
}

func TestSongHandler(t *testing.T) {
	db := SetupTestDB(t)
	artist := Artist{Name: "Test Artist"}
	db.Create(&artist)
	album := Album{Name: "Test Album", ArtistID: artist.ID}
	db.Create(&album)
	song := Song{Title: "Test Song", ArtistID: artist.ID, AlbumID: album.ID}
	db.Create(&song)
	file := File{Filename: "test.mp3", SongID: song.ID}
	db.Create(&file)

	server := NewServer(db)

	req, err := http.NewRequest("GET", "/song/1", nil)
	if err != nil {
		t.Fatal(err)
	}
	req = mux.SetURLVars(req, map[string]string{"song": "1"})

	rr := httptest.NewRecorder()
	handler := http.HandlerFunc(server.SongHandler)

	handler.ServeHTTP(rr, req)

	if status := rr.Code; status != http.StatusOK {
		t.Errorf("handler returned wrong status code: got %v want %v",
			status, http.StatusOK)
	}

	if !strings.Contains(rr.Body.String(), "Test Song") {
		t.Errorf("handler returned unexpected body: missing song title")
	}
}

func TestAlbumHandler(t *testing.T) {
	db := SetupTestDB(t)
	artist := Artist{Name: "Test Artist"}
	db.Create(&artist)
	album := Album{Name: "Test Album", ArtistID: artist.ID}
	db.Create(&album)
	song := Song{Title: "Test Song", ArtistID: artist.ID, AlbumID: album.ID}
	db.Create(&song)
	file := File{Filename: "test.mp3", SongID: song.ID}
	db.Create(&file)

	server := NewServer(db)

	req, err := http.NewRequest("GET", "/album/1", nil)
	if err != nil {
		t.Fatal(err)
	}
	req = mux.SetURLVars(req, map[string]string{"album": "1"})

	rr := httptest.NewRecorder()
	handler := http.HandlerFunc(server.AlbumHandler)

	handler.ServeHTTP(rr, req)

	if status := rr.Code; status != http.StatusOK {
		t.Errorf("handler returned wrong status code: got %v want %v",
			status, http.StatusOK)
	}

	if !strings.Contains(rr.Body.String(), "Test Album") {
		t.Errorf("handler returned unexpected body: missing album name")
	}
	if !strings.Contains(rr.Body.String(), "Test Song") {
		t.Errorf("handler returned unexpected body: missing song title")
	}
}

func TestArtistHandler(t *testing.T) {
	db := SetupTestDB(t)
	artist := Artist{Name: "Test Artist"}
	db.Create(&artist)
	album := Album{Name: "Test Album", ArtistID: artist.ID}
	db.Create(&album)
	song := Song{Title: "Test Song", ArtistID: artist.ID, AlbumID: album.ID}
	db.Create(&song)
	file := File{Filename: "test.mp3", SongID: song.ID}
	db.Create(&file)

	server := NewServer(db)

	req, err := http.NewRequest("GET", "/artist/1", nil)
	if err != nil {
		t.Fatal(err)
	}
	req = mux.SetURLVars(req, map[string]string{"artist": "1"})

	rr := httptest.NewRecorder()
	handler := http.HandlerFunc(server.ArtistHandler)

	handler.ServeHTTP(rr, req)

	if status := rr.Code; status != http.StatusOK {
		t.Errorf("handler returned wrong status code: got %v want %v",
			status, http.StatusOK)
	}

	if !strings.Contains(rr.Body.String(), "Test Artist") {
		t.Errorf("handler returned unexpected body: missing artist name")
	}
	if !strings.Contains(rr.Body.String(), "Test Song") {
		t.Errorf("handler returned unexpected body: missing song title")
	}
}

func TestTagHandler(t *testing.T) {
	db := SetupTestDB(t)
	tag := Tag{Name: "rock"}
	db.Create(&tag)
	song := Song{Title: "Test Song"}
	db.Create(&song)
	file := File{Filename: "test.mp3", SongID: song.ID}
	db.Create(&file)
	if err := db.Model(&song).Association("Tags").Append(&tag); err != nil {
		t.Fatalf("failed to append tag: %v", err)
	}

	server := NewServer(db)

	req, err := http.NewRequest("GET", "/tag/rock", nil)
	if err != nil {
		t.Fatal(err)
	}
	req = mux.SetURLVars(req, map[string]string{"tag": "rock"})

	rr := httptest.NewRecorder()
	handler := http.HandlerFunc(server.TagHandler)

	handler.ServeHTTP(rr, req)

	if status := rr.Code; status != http.StatusOK {
		t.Errorf("handler returned wrong status code: got %v want %v",
			status, http.StatusOK)
	}

	if !strings.Contains(rr.Body.String(), "rock") {
		t.Errorf("handler returned unexpected body: missing tag name")
	}
	if !strings.Contains(rr.Body.String(), "Test Song") {
		t.Errorf("handler returned unexpected body: missing song title")
	}
}

func TestTagsHandler(t *testing.T) {
	db := SetupTestDB(t)
	tag := Tag{Name: "rock"}
	db.Create(&tag)
	tag2 := Tag{Name: "pop"}
	db.Create(&tag2)

	server := NewServer(db)

	req, err := http.NewRequest("GET", "/tags", nil)
	if err != nil {
		t.Fatal(err)
	}

	rr := httptest.NewRecorder()
	handler := http.HandlerFunc(server.TagsHandler)

	handler.ServeHTTP(rr, req)

	if status := rr.Code; status != http.StatusOK {
		t.Errorf("handler returned wrong status code: got %v want %v",
			status, http.StatusOK)
	}

	if !strings.Contains(rr.Body.String(), "rock") {
		t.Errorf("handler returned unexpected body: missing tag name")
	}
	if !strings.Contains(rr.Body.String(), "pop") {
		t.Errorf("handler returned unexpected body: missing tag name")
	}
}
