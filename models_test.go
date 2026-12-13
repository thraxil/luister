package main

import (
	"reflect"
	"testing"

	"gorm.io/gorm"
)

func count(t *testing.T, db *gorm.DB, model any, query string, args ...any) int64 {
	t.Helper()
	var n int64
	q := db.Model(model)
	if query != "" {
		q = q.Where(query, args...)
	}
	if err := q.Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	return n
}

func TestArtistRenameToSameNameKeepsArtist(t *testing.T) {
	db := SetupTestDB(t)
	artist := Artist{Name: "Boards of Canada"}
	db.Create(&artist)
	db.Create(&Album{Name: "Geogaddi", ArtistID: artist.ID})

	got, err := artist.UpdateName(db, "Boards of Canada")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != artist.ID {
		t.Errorf("got artist %d, want %d", got.ID, artist.ID)
	}
	if n := count(t, db, &Artist{}, "id = ?", artist.ID); n != 1 {
		t.Errorf("artist was deleted")
	}
}

func TestArtistRename(t *testing.T) {
	db := SetupTestDB(t)
	artist := Artist{Name: "Boards of Canda"}
	db.Create(&artist)

	got, err := artist.UpdateName(db, "Boards of Canada")
	if err != nil {
		t.Fatal(err)
	}
	var stored Artist
	db.First(&stored, artist.ID)
	if got.Name != "Boards of Canada" || stored.Name != "Boards of Canada" {
		t.Errorf("got %q, stored %q", got.Name, stored.Name)
	}
}

func TestArtistRenameMergesIntoExisting(t *testing.T) {
	db := SetupTestDB(t)
	keep := Artist{Name: "Autechre"}
	db.Create(&keep)
	dupe := Artist{Name: "autechre"}
	db.Create(&dupe)
	album := Album{Name: "Amber", ArtistID: dupe.ID}
	db.Create(&album)
	song := Song{Title: "Foil", ArtistID: dupe.ID, AlbumID: album.ID}
	db.Create(&song)

	got, err := dupe.UpdateName(db, "Autechre")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != keep.ID {
		t.Errorf("got artist %d, want %d", got.ID, keep.ID)
	}
	if n := count(t, db, &Artist{}, "id = ?", dupe.ID); n != 0 {
		t.Errorf("merged artist still exists")
	}
	if n := count(t, db, &Album{}, "artist_id = ?", keep.ID); n != 1 {
		t.Errorf("album not moved to surviving artist")
	}
	if n := count(t, db, &Song{}, "artist_id = ?", keep.ID); n != 1 {
		t.Errorf("song not moved to surviving artist")
	}
}

func TestAlbumRenameToSameNameKeepsAlbum(t *testing.T) {
	db := SetupTestDB(t)
	artist := Artist{Name: "Autechre"}
	db.Create(&artist)
	album := Album{Name: "Amber", ArtistID: artist.ID}
	db.Create(&album)
	db.Create(&Song{Title: "Foil", ArtistID: artist.ID, AlbumID: album.ID})

	if _, err := album.UpdateName(db, "Amber"); err != nil {
		t.Fatal(err)
	}
	if n := count(t, db, &Album{}, "id = ?", album.ID); n != 1 {
		t.Errorf("album was deleted")
	}
}

func TestAlbumRenameMergesOnlyWithinArtist(t *testing.T) {
	db := SetupTestDB(t)
	a1 := Artist{Name: "One"}
	db.Create(&a1)
	a2 := Artist{Name: "Two"}
	db.Create(&a2)
	keep := Album{Name: "Greatest Hits", ArtistID: a1.ID}
	db.Create(&keep)
	other := Album{Name: "Greatest Hits (disc 2)", ArtistID: a1.ID}
	db.Create(&other)
	db.Create(&Song{Title: "s", ArtistID: a1.ID, AlbumID: other.ID})
	otherArtists := Album{Name: "Best Of", ArtistID: a2.ID}
	db.Create(&otherArtists)

	got, err := other.UpdateName(db, "Greatest Hits")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != keep.ID {
		t.Errorf("got album %d, want %d", got.ID, keep.ID)
	}
	if n := count(t, db, &Song{}, "album_id = ?", keep.ID); n != 1 {
		t.Errorf("song not moved to surviving album")
	}

	// a same-named album by a different artist is not a merge target
	got, err = otherArtists.UpdateName(db, "Greatest Hits")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != otherArtists.ID {
		t.Errorf("merged across artists: got album %d, want %d", got.ID, otherArtists.ID)
	}
}

func TestEnsureUniqueNamesMergesDuplicates(t *testing.T) {
	db := SetupTestDB(t)
	a1 := Artist{Name: "Dupe"}
	db.Create(&a1)
	a2 := Artist{Name: "Dupe"}
	db.Create(&a2)
	album := Album{Name: "x", ArtistID: a2.ID}
	db.Create(&album)

	t1 := Tag{Name: "ambient"}
	db.Create(&t1)
	t2 := Tag{Name: "ambient"}
	db.Create(&t2)
	both := Song{Title: "tagged twice"}
	db.Create(&both)
	onlyDupe := Song{Title: "tagged with the duplicate"}
	db.Create(&onlyDupe)
	db.Exec("INSERT INTO song_tags (song_id, tag_id) VALUES (?, ?), (?, ?), (?, ?)",
		both.ID, t1.ID, both.ID, t2.ID, onlyDupe.ID, t2.ID)

	if err := ensureUniqueNames(db); err != nil {
		t.Fatal(err)
	}

	if n := count(t, db, &Artist{}, ""); n != 1 {
		t.Errorf("got %d artists, want 1", n)
	}
	if n := count(t, db, &Album{}, "artist_id = ?", a1.ID); n != 1 {
		t.Errorf("album not moved to surviving artist")
	}
	if n := count(t, db, &Tag{}, ""); n != 1 {
		t.Errorf("got %d tags, want 1", n)
	}
	var songIDs []int
	db.Table("song_tags").Where("tag_id = ?", t1.ID).Order("song_id").Pluck("song_id", &songIDs)
	if want := []int{both.ID, onlyDupe.ID}; !reflect.DeepEqual(songIDs, want) {
		t.Errorf("songs tagged with surviving tag: got %v, want %v", songIDs, want)
	}

	if err := db.Create(&Tag{Name: "ambient"}).Error; err == nil {
		t.Errorf("duplicate tag insert succeeded; unique index missing")
	}
	if err := db.Create(&Artist{Name: "Dupe"}).Error; err == nil {
		t.Errorf("duplicate artist insert succeeded; unique index missing")
	}
}

func TestSongHakmesURLWithoutFiles(t *testing.T) {
	if got := (Song{}).HakmesURL(); got != "" {
		t.Errorf("got %q, want empty", got)
	}
}

func TestParseTags(t *testing.T) {
	got := parseTags(` ambient, "idm"!, ,ambient,,glitch `)
	want := []string{"ambient", "idm", "glitch"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if got := parseTags(""); len(got) != 0 {
		t.Errorf("empty input: got %v", got)
	}
}
