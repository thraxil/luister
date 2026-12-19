package main

import (
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
)

// Playlist is a saved, ordered list of songs. A song can be in it more than
// once.
type Playlist struct {
	ID        int `gorm:"primary_key" json:"ID,string"`
	CreatedAt time.Time
	UpdatedAt time.Time

	Name string
}

// PlaylistSong is one entry of a playlist. Positions run from 0 with no
// gaps.
type PlaylistSong struct {
	PlaylistID int `gorm:"primaryKey;autoIncrement:false"`
	Position   int `gorm:"primaryKey;autoIncrement:false"`
	SongID     int `gorm:"index;not null"`
}

// PlaylistSummary is a playlist with how many songs it has.
type PlaylistSummary struct {
	Playlist
	Songs int
}

// ErrUnknownSong is returned when a playlist is given a song id that doesn't
// exist.
var ErrUnknownSong = errors.New("unknown song")

func (s *DBStore) Playlists() ([]PlaylistSummary, error) {
	var out []PlaylistSummary
	err := s.DB.Model(&Playlist{}).
		Select("playlists.*, (SELECT COUNT(*) FROM playlist_songs ps JOIN songs ON songs.id = ps.song_id WHERE ps.playlist_id = playlists.id) AS songs").
		Order("upper(name) asc, id asc").Scan(&out).Error
	return out, err
}

func (s *DBStore) Playlist(id int) (Playlist, []Song, error) {
	var p Playlist
	if err := s.DB.First(&p, id).Error; err != nil {
		return p, nil, err
	}
	var entries []PlaylistSong
	if err := s.DB.Where("playlist_id = ?", id).Order("position").Find(&entries).Error; err != nil {
		return p, nil, err
	}
	ids := make([]int, len(entries))
	for i, e := range entries {
		ids[i] = e.SongID
	}
	var found []Song
	if len(ids) > 0 {
		if err := s.songs().Where("songs.id IN ?", ids).Find(&found).Error; err != nil {
			return p, nil, err
		}
	}
	byID := make(map[int]Song, len(found))
	for _, song := range found {
		byID[song.ID] = song
	}
	// songs that no longer exist are left out
	songs := make([]Song, 0, len(entries))
	for _, e := range entries {
		if song, ok := byID[e.SongID]; ok {
			songs = append(songs, song)
		}
	}
	return p, songs, nil
}

func (s *DBStore) CreatePlaylist(name string, songIDs []int) (Playlist, error) {
	p := Playlist{Name: name}
	err := s.DB.Transaction(func(tx *gorm.DB) error {
		if err := checkSongsExist(tx, songIDs); err != nil {
			return err
		}
		if err := tx.Create(&p).Error; err != nil {
			return err
		}
		return insertPlaylistSongs(tx, p.ID, 0, songIDs)
	})
	return p, err
}

func (s *DBStore) RenamePlaylist(id int, name string) (Playlist, error) {
	var p Playlist
	if err := s.DB.First(&p, id).Error; err != nil {
		return p, err
	}
	p.Name = name
	err := s.DB.Model(&p).Update("name", name).Error
	return p, err
}

func (s *DBStore) DeletePlaylist(id int) error {
	return s.DB.Transaction(func(tx *gorm.DB) error {
		res := tx.Delete(&Playlist{}, id)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrNotFound
		}
		return tx.Where("playlist_id = ?", id).Delete(&PlaylistSong{}).Error
	})
}

func (s *DBStore) SetPlaylistSongs(id int, songIDs []int) error {
	return s.DB.Transaction(func(tx *gorm.DB) error {
		if err := touchPlaylist(tx, id); err != nil {
			return err
		}
		if err := checkSongsExist(tx, songIDs); err != nil {
			return err
		}
		if err := tx.Where("playlist_id = ?", id).Delete(&PlaylistSong{}).Error; err != nil {
			return err
		}
		return insertPlaylistSongs(tx, id, 0, songIDs)
	})
}

func (s *DBStore) AppendPlaylistSongs(id int, songIDs []int) error {
	return s.DB.Transaction(func(tx *gorm.DB) error {
		if err := touchPlaylist(tx, id); err != nil {
			return err
		}
		if err := checkSongsExist(tx, songIDs); err != nil {
			return err
		}
		var next int
		err := tx.Model(&PlaylistSong{}).Where("playlist_id = ?", id).
			Select("COALESCE(MAX(position) + 1, 0)").Scan(&next).Error
		if err != nil {
			return err
		}
		return insertPlaylistSongs(tx, id, next, songIDs)
	})
}

// touchPlaylist marks a playlist as updated, or returns ErrNotFound.
func touchPlaylist(tx *gorm.DB, id int) error {
	res := tx.Model(&Playlist{}).Where("id = ?", id).Update("updated_at", time.Now())
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func checkSongsExist(tx *gorm.DB, ids []int) error {
	if len(ids) == 0 {
		return nil
	}
	unique := make(map[int]bool, len(ids))
	for _, id := range ids {
		unique[id] = true
	}
	var found []int
	if err := tx.Model(&Song{}).Where("id IN ?", ids).Pluck("id", &found).Error; err != nil {
		return err
	}
	if len(found) == len(unique) {
		return nil
	}
	for _, id := range found {
		delete(unique, id)
	}
	for id := range unique {
		return fmt.Errorf("%w: %d", ErrUnknownSong, id)
	}
	return nil
}

func insertPlaylistSongs(tx *gorm.DB, playlistID, from int, songIDs []int) error {
	if len(songIDs) == 0 {
		return nil
	}
	rows := make([]PlaylistSong, len(songIDs))
	for i, id := range songIDs {
		rows[i] = PlaylistSong{PlaylistID: playlistID, Position: from + i, SongID: id}
	}
	return tx.CreateInBatches(rows, 500).Error
}
