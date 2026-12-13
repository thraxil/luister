package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"gorm.io/gorm"
)

type Artist struct {
	ID        int `gorm:"primary_key" json:"ID,string"`
	CreatedAt time.Time
	UpdatedAt time.Time

	Name string

	Albums []Album
	Songs  []Song
}

func (a Artist) URL() string {
	return fmt.Sprintf("/ar/%d/", a.ID)
}

func (a Artist) DisplayName() string {
	if a.Name == "" {
		return "[missing]"
	}
	return fmt.Sprintf("%.256s", a.Name)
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

	Songs []Song
}

func (a Album) URL() string {
	return fmt.Sprintf("/al/%d/", a.ID)
}

func (a Album) DisplayName() string {
	if a.Name == "" {
		return "[missing]"
	}
	return fmt.Sprintf("%.256s", a.Name)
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
		if err := tx.Model(&Song{}).Where("album_id = ?", a.ID).Update("album_id", target.ID).Error; err != nil {
			return err
		}
		return tx.Delete(&Album{}, a.ID).Error
	})
	return result, err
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
}

// HakmesURL is the URL of the song's first file, or "" if it has none.
// Files must be preloaded.
func (s Song) HakmesURL() string {
	if len(s.Files) == 0 {
		return ""
	}
	return s.Files[0].HakmesURL()
}

func (s Song) URL() string {
	return fmt.Sprintf("/s/%d/", s.ID)
}

func (s Song) PlayURL() string {
	return fmt.Sprintf("/p/%d/", s.ID)
}

func (s Song) DisplayTitle() string {
	if s.Title == "" {
		return "[missing]"
	}
	return fmt.Sprintf("%.256s", s.Title)
}

func (s Song) TagsString() string {
	var tags []string
	for _, t := range s.Tags {
		tags = append(tags, t.Name)
	}
	return strings.Join(tags, ", ")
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

func (f File) HumanSize() string {
	return fmt.Sprintf("%.02f MB", float64(f.Filesize)/(1024*1024))
}

type Play struct {
	ID        int64 `gorm:"primary_key" json:"ID,string"`
	CreatedAt time.Time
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

func (t Tag) URL() string {
	return fmt.Sprintf("/t/%s/", t.Name)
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
