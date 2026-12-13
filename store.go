package main

import (
	"strings"

	"gorm.io/gorm"
)

// ErrNotFound is returned by Store lookups for a record that doesn't exist.
var ErrNotFound = gorm.ErrRecordNotFound

type Store interface {
	CountSongs() (int64, error)
	CountUnratedSongs() (int64, error)
	CountArtists() (int64, error)
	GetRecentSongs(limit int) ([]Song, error)
	GetRecentPlays(limit int) ([]Play, error)

	// Song returns a song with its artist, album, year, tags and files.
	Song(id int) (Song, error)
	RenameSong(id int, title string) (Song, error)
	SetSongTags(id int, names []string) error
	SetRating(id, rating int) error
	RecordPlay(id int) error

	// Album returns an album with its artist and year, and its songs in
	// track order.
	Album(id int) (Album, []Song, error)
	RenameAlbum(id int, name string) (Album, error)

	// Artist returns an artist, their albums by name, and their songs,
	// best rated first.
	Artist(id int) (Artist, []Album, []Song, error)
	RenameArtist(id int, name string) (Artist, error)
	Artists(offset, limit int) ([]Artist, int64, error)

	Search(query string) (SearchResults, error)
	// RandomSongs returns up to n random songs that have a file to play.
	RandomSongs(n int) ([]Song, error)

	Tags() ([]TagCount, error)
	// Tag returns a tag and its songs.
	Tag(name string) (Tag, []Song, error)
}

type SearchResults struct {
	Artists []Artist
	Albums  []Album
	Songs   []Song
}

type TagCount struct {
	Name  string
	Songs int
}

type DBStore struct {
	DB *gorm.DB
}

var _ Store = (*DBStore)(nil)

// songs starts a song query with everything a song listing shows.
func (s *DBStore) songs() *gorm.DB {
	return s.DB.Model(&Song{}).Preload("Artist").Preload("Album").Preload("Files")
}

func (s *DBStore) CountSongs() (int64, error) {
	var cnt int64
	err := s.DB.Model(&Song{}).Count(&cnt).Error
	return cnt, err
}

func (s *DBStore) CountUnratedSongs() (int64, error) {
	var cnt int64
	err := s.DB.Model(&Song{}).Where("rating = 0").Count(&cnt).Error
	return cnt, err
}

func (s *DBStore) CountArtists() (int64, error) {
	var cnt int64
	err := s.DB.Model(&Artist{}).Count(&cnt).Error
	return cnt, err
}

func (s *DBStore) GetRecentSongs(limit int) ([]Song, error) {
	var songs []Song
	err := s.songs().Limit(limit).Order("created_at desc").Find(&songs).Error
	return songs, err
}

func (s *DBStore) GetRecentPlays(limit int) ([]Play, error) {
	var plays []Play
	err := s.DB.Limit(limit).Order("created_at desc").
		Preload("Song").Preload("Song.Artist").Preload("Song.Album").Preload("Song.Files").
		Find(&plays).Error
	return plays, err
}

func (s *DBStore) Song(id int) (Song, error) {
	var song Song
	err := s.songs().Preload("Year").Preload("Tags", func(db *gorm.DB) *gorm.DB {
		return db.Order("name")
	}).First(&song, id).Error
	return song, err
}

func (s *DBStore) RenameSong(id int, title string) (Song, error) {
	var song Song
	if err := s.DB.First(&song, id).Error; err != nil {
		return song, err
	}
	return song.UpdateTitle(s.DB, title)
}

func (s *DBStore) SetSongTags(id int, names []string) error {
	var song Song
	if err := s.DB.First(&song, id).Error; err != nil {
		return err
	}
	return s.DB.Transaction(func(tx *gorm.DB) error {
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
}

func (s *DBStore) SetRating(id, rating int) error {
	res := s.DB.Model(&Song{}).Where("id = ?", id).Update("rating", rating)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *DBStore) RecordPlay(id int) error {
	var song Song
	if err := s.DB.Select("id").First(&song, id).Error; err != nil {
		return err
	}
	return s.DB.Create(&Play{SongID: id}).Error
}

func (s *DBStore) Album(id int) (Album, []Song, error) {
	var album Album
	if err := s.DB.Preload("Artist").Preload("Year").First(&album, id).Error; err != nil {
		return album, nil, err
	}
	var songs []Song
	err := s.songs().Where("album_id = ?", id).Order("track asc, id asc").Find(&songs).Error
	return album, songs, err
}

func (s *DBStore) RenameAlbum(id int, name string) (Album, error) {
	var album Album
	if err := s.DB.First(&album, id).Error; err != nil {
		return album, err
	}
	return album.UpdateName(s.DB, name)
}

func (s *DBStore) Artist(id int) (Artist, []Album, []Song, error) {
	var artist Artist
	if err := s.DB.First(&artist, id).Error; err != nil {
		return artist, nil, nil, err
	}
	var albums []Album
	err := s.DB.Preload("Year").Where("artist_id = ?", id).Order("upper(name) asc").Find(&albums).Error
	if err != nil {
		return artist, nil, nil, err
	}
	var songs []Song
	err = s.songs().Where("artist_id = ?", id).Order("rating desc, album_id asc, track asc").Find(&songs).Error
	return artist, albums, songs, err
}

func (s *DBStore) RenameArtist(id int, name string) (Artist, error) {
	var artist Artist
	if err := s.DB.First(&artist, id).Error; err != nil {
		return artist, err
	}
	return artist.UpdateName(s.DB, name)
}

func (s *DBStore) Artists(offset, limit int) ([]Artist, int64, error) {
	var total int64
	if err := s.DB.Model(&Artist{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var artists []Artist
	err := s.DB.Order("upper(name) asc, id asc").Offset(offset).Limit(limit).Find(&artists).Error
	return artists, total, err
}

// searchLimit caps each kind of search result.
const searchLimit = 200

func (s *DBStore) Search(query string) (SearchResults, error) {
	var r SearchResults
	pattern := "%" + escapeLike(strings.ToLower(query)) + "%"

	err := s.DB.Where(`LOWER(name) LIKE ? ESCAPE '\'`, pattern).
		Order("upper(name) asc").Limit(searchLimit).Find(&r.Artists).Error
	if err != nil {
		return r, err
	}
	err = s.DB.Preload("Artist").Preload("Year").Where(`LOWER(name) LIKE ? ESCAPE '\'`, pattern).
		Order("upper(name) asc").Limit(searchLimit).Find(&r.Albums).Error
	if err != nil {
		return r, err
	}
	err = s.songs().Where(`LOWER(title) LIKE ? ESCAPE '\'`, pattern).
		Order("upper(title) asc").Limit(searchLimit).Find(&r.Songs).Error
	return r, err
}

// escapeLike escapes the LIKE wildcards in s, using backslash as the escape
// character.
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

func (s *DBStore) RandomSongs(n int) ([]Song, error) {
	var songs []Song
	err := s.songs().
		Where("EXISTS (SELECT 1 FROM files WHERE files.song_id = songs.id)").
		Order("random()").Limit(n).Find(&songs).Error
	return songs, err
}

func (s *DBStore) Tags() ([]TagCount, error) {
	var tags []TagCount
	err := s.DB.Table("tags").
		Select("tags.name AS name, COUNT(song_tags.song_id) AS songs").
		Joins("LEFT JOIN song_tags ON song_tags.tag_id = tags.id").
		Group("tags.id, tags.name").
		Order("upper(tags.name) asc").
		Scan(&tags).Error
	return tags, err
}

func (s *DBStore) Tag(name string) (Tag, []Song, error) {
	var tag Tag
	if err := s.DB.Where("name = ?", name).First(&tag).Error; err != nil {
		return tag, nil, err
	}
	var songs []Song
	err := s.songs().
		Joins("JOIN song_tags ON song_tags.song_id = songs.id AND song_tags.tag_id = ?", tag.ID).
		Order("upper(songs.title) asc").
		Find(&songs).Error
	return tag, songs, err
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
