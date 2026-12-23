package main

import (
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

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
	err = db.AutoMigrate(&Song{}, &Artist{}, &Album{}, &Tag{}, &Play{}, &File{}, &Year{}, &Playlist{}, &PlaylistSong{}, &AlbumLookup{}, &SongLookup{}, &FingerprintLookup{}, &CoverLookup{}, &MetadataChange{})
	if err != nil {
		t.Fatalf("failed to migrate database: %v", err)
	}
	return db
}
