package main

import (
	"path/filepath"
	"time"

	"gorm.io/gorm"
)

type Artist struct {
	ID        int `gorm:"primary_key" json:"ID,string"`
	CreatedAt time.Time
	UpdatedAt time.Time

	Name string
	// MBArtistID is the artist's MusicBrainz id, once enrichment matched it.
	MBArtistID string `gorm:"column:mb_artist_id;index"`

	Albums []Album
	Songs  []Song
}

// UpdateName renames the artist. If a different artist already has that
// name, this one is merged into it (its albums and songs move over and it is
// deleted) and the surviving artist is returned.
func (a Artist) UpdateName(db *gorm.DB, newName string) (Artist, error) {
	if newName == a.Name {
		return a, nil
	}
	result := a
	err := db.Transaction(func(tx *gorm.DB) error {
		var target Artist
		err := tx.Where("name = ? AND id <> ?", newName, a.ID).Order("id").Limit(1).Find(&target).Error
		if err != nil {
			return err
		}
		if target.ID == 0 {
			result.Name = newName
			return tx.Model(&Artist{}).Where("id = ?", a.ID).Update("name", newName).Error
		}
		result = target
		return mergeArtist(tx, a.ID, target.ID)
	})
	return result, err
}

// mergeArtist moves everything that belongs to artist `from` onto artist `to`
// and deletes `from`.
func mergeArtist(tx *gorm.DB, from, to int) error {
	if err := tx.Model(&Album{}).Where("artist_id = ?", from).Update("artist_id", to).Error; err != nil {
		return err
	}
	if err := tx.Model(&Song{}).Where("artist_id = ?", from).Update("artist_id", to).Error; err != nil {
		return err
	}
	return tx.Delete(&Artist{}, from).Error
}

type Album struct {
	ID        int `gorm:"primary_key" json:"ID,string"`
	CreatedAt time.Time
	UpdatedAt time.Time

	Name     string
	ArtistID int `gorm:"index"`
	YearID   int `gorm:"index"`
	Artist   Artist
	Year     Year
	// The MusicBrainz release group and release enrichment matched.
	MBReleaseGroupID string `gorm:"column:mb_release_group_id;index"`
	MBReleaseID      string `gorm:"column:mb_release_id"`
	// CoverHash is the hakmes key of the cover, or "" if it has none.
	CoverHash string

	Songs []Song
}

// UpdateName renames the album. If the same artist already has a different
// album with that name, this one is merged into it (its songs move over and it
// is deleted) and the surviving album is returned.
func (a Album) UpdateName(db *gorm.DB, newName string) (Album, error) {
	if newName == a.Name {
		return a, nil
	}
	result := a
	err := db.Transaction(func(tx *gorm.DB) error {
		var target Album
		err := tx.Where("name = ? AND artist_id = ? AND id <> ?", newName, a.ArtistID, a.ID).
			Order("id").Limit(1).Find(&target).Error
		if err != nil {
			return err
		}
		if target.ID == 0 {
			result.Name = newName
			return tx.Model(&Album{}).Where("id = ?", a.ID).Update("name", newName).Error
		}
		result = target
		return mergeAlbum(tx, a.ID, target.ID)
	})
	return result, err
}

// mergeAlbum moves every song on album `from`, and its cover if `to` has
// none, onto album `to` and deletes `from`.
func mergeAlbum(tx *gorm.DB, from, to int) error {
	if err := tx.Model(&Song{}).Where("album_id = ?", from).Update("album_id", to).Error; err != nil {
		return err
	}
	var album Album
	if err := tx.Limit(1).Find(&album, from).Error; err != nil {
		return err
	}
	if album.CoverHash != "" {
		err := tx.Model(&Album{}).Where("id = ? AND (cover_hash IS NULL OR cover_hash = '')", to).
			Update("cover_hash", album.CoverHash).Error
		if err != nil {
			return err
		}
	}
	return tx.Delete(&Album{}, from).Error
}

type Year struct {
	ID   int `json:"ID,string" gorm:"primary_key"`
	Year string

	Albums []Album
	Songs  []Song
}

type Song struct {
	ID        int `gorm:"primary_key" json:"ID,string"`
	CreatedAt time.Time
	UpdatedAt time.Time

	Title    string
	ArtistID int `gorm:"index"`
	AlbumID  int `gorm:"index"`
	Track    int

	Plays []Play
	Tags  []Tag `gorm:"many2many:song_tags"`

	Artist Artist
	Album  Album
	Year   Year `json:"year" gorm:"ForeignKey:YearID"`
	YearID int  `json:"-"`
	Files  []File

	Rating int `gorm:"index;not null;default:0"`
	// PlayCount is only filled in by queries that use withPlayCount.
	PlayCount int `gorm:"->;-:migration"`
	// MBRecordingID is the song's MusicBrainz recording, once matched.
	MBRecordingID string `gorm:"column:mb_recording_id;index"`
}

// HakmesURL is the URL of the song's first file, or "" if it has none.
// Files must be preloaded.
func (s Song) HakmesURL() string {
	if len(s.Files) == 0 {
		return ""
	}
	return s.Files[0].HakmesURL()
}

func (s Song) UpdateTitle(db *gorm.DB, newTitle string) (Song, error) {
	s.Title = newTitle
	err := db.Model(&Song{}).Where("id = ?", s.ID).Update("title", newTitle).Error
	return s, err
}

type File struct {
	ID        int64 `gorm:"primary_key" json:"ID,string"`
	CreatedAt time.Time
	UpdatedAt time.Time

	SongID   int    `gorm:"index"`
	Filename string `gorm:"index"`
	Format   string `gorm:"index"`
	Filetype string
	Hash     string
	Filesize int

	Song Song
}

func (f File) HakmesURL() string {
	ext := filepath.Ext(f.Filename)
	return HakmesBase + "/file/" + f.Hash + "/file" + ext
}

type Play struct {
	ID        int64     `gorm:"primary_key" json:"ID,string"`
	CreatedAt time.Time `gorm:"index"`
	UpdatedAt time.Time

	SongID int `gorm:"index"`
	Song   Song
}

type Tag struct {
	ID        int `gorm:"primary_key" json:"ID,string"`
	CreatedAt time.Time
	UpdatedAt time.Time

	Name string

	Songs []Song `gorm:"many2many:song_tags"`
}

// mergeTag moves every song tagged `from` onto tag `to` and deletes `from`.
func mergeTag(tx *gorm.DB, from, to int) error {
	err := tx.Exec(`INSERT INTO song_tags (song_id, tag_id)
		SELECT song_id, CAST(? AS BIGINT) FROM song_tags
		WHERE tag_id = ? AND song_id NOT IN (SELECT song_id FROM song_tags WHERE tag_id = ?)`,
		to, from, to).Error
	if err != nil {
		return err
	}
	if err := tx.Exec("DELETE FROM song_tags WHERE tag_id = ?", from).Error; err != nil {
		return err
	}
	return tx.Delete(&Tag{}, from).Error
}
