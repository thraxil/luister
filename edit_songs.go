package main

// Correcting songs' artists and albums by hand, for the ones with tags so
// wrong that enrichment (enrich.go) can't place them.

import (
	"errors"
	"slices"
	"strings"

	"gorm.io/gorm"
)

// SongEdit says what to change on some songs. Names that are "" are left as
// they are. Artists and albums that don't exist yet are created.
type SongEdit struct {
	Artist string
	Album  string
	// AlbumArtist is the artist of the album, for compilations. When it's
	// "", the album is by Artist if that's given along with Album. If only
	// one of them is, an album that was by the song's own artist stays that
	// way, so it follows the song to a new artist, and a compilation's
	// artist is kept.
	AlbumArtist string
}

// findArtist finds an artist by name, or one whose name differs only by
// case. The artist has no id if there's neither.
func findArtist(tx *gorm.DB, name string) (Artist, error) {
	var artist Artist
	for _, match := range []string{"name = ?", "LOWER(name) = LOWER(?)"} {
		if err := tx.Where(match, name).Order("id").Limit(1).Find(&artist).Error; err != nil || artist.ID != 0 {
			return artist, err
		}
	}
	return artist, nil
}

// songEditor applies a SongEdit, remembering what it found or made.
type songEditor struct {
	tx      *gorm.DB
	artists map[string]int
	albums  map[albumKey]int
	// moved is which albums each album's songs went to.
	moved map[int]map[int]bool
	// newArtists are the names of the artists it made.
	newArtists []string
}

type albumKey struct {
	name     string
	artistID int
}

func (e *songEditor) artist(name string) (int, error) {
	if id, ok := e.artists[name]; ok {
		return id, nil
	}
	artist, err := findArtist(e.tx, name)
	if err != nil {
		return 0, err
	}
	if artist.ID == 0 {
		artist.Name = name
		if err := e.tx.Create(&artist).Error; err != nil {
			return 0, err
		}
		e.newArtists = append(e.newArtists, name)
	}
	e.artists[name] = artist.ID
	return artist.ID, nil
}

// album finds or makes an artist's album; yearID is for a new one.
func (e *songEditor) album(key albumKey, yearID int) (int, error) {
	if id, ok := e.albums[key]; ok {
		return id, nil
	}
	var album Album
	for _, match := range []string{"artist_id = ? AND name = ?", "artist_id = ? AND LOWER(name) = LOWER(?)"} {
		if err := e.tx.Where(match, key.artistID, key.name).Order("id").Limit(1).Find(&album).Error; err != nil {
			return 0, err
		}
		if album.ID != 0 {
			break
		}
	}
	if album.ID == 0 {
		album = Album{Name: key.name, ArtistID: key.artistID, YearID: yearID}
		if err := e.tx.Create(&album).Error; err != nil {
			return 0, err
		}
	}
	e.albums[key] = album.ID
	return album.ID, nil
}

// EditSongs changes the artist or album of songs. Albums and artists that
// leaves with nothing are deleted. It returns the songs as they are
// afterwards, in the order given, and the names of any artists it made.
func (s *DBStore) EditSongs(ids []int, edit SongEdit) ([]Song, []string, error) {
	e := songEditor{artists: map[string]int{}, albums: map[albumKey]int{}, moved: map[int]map[int]bool{}}
	err := s.DB.Transaction(func(tx *gorm.DB) error {
		e.tx = tx
		if err := checkSongsExist(tx, ids); err != nil {
			return err
		}
		var songs []Song
		if err := tx.Preload("Album").Where("id IN ?", ids).Order("id").Find(&songs).Error; err != nil {
			return err
		}
		oldAlbums, oldArtists := map[int]bool{}, map[int]bool{}
		for _, song := range songs {
			if err := e.edit(song, edit); err != nil {
				return err
			}
			oldAlbums[song.AlbumID] = true
			oldArtists[song.ArtistID] = true
			oldArtists[song.Album.ArtistID] = true
		}
		if err := e.moveCovers(); err != nil {
			return err
		}
		return deleteEmptied(tx, oldAlbums, oldArtists)
	})
	if err != nil {
		return nil, nil, err
	}
	var songs []Song
	if err := s.songs().Where("songs.id IN ?", ids).Find(&songs).Error; err != nil {
		return nil, nil, err
	}
	order := make(map[int]int, len(ids))
	for i, id := range ids {
		order[id] = i
	}
	slices.SortFunc(songs, func(a, b Song) int { return order[a.ID] - order[b.ID] })
	return songs, e.newArtists, nil
}

// edit changes one song, which has its album loaded.
func (e *songEditor) edit(song Song, edit SongEdit) error {
	updates := map[string]any{}
	artistID := song.ArtistID
	if edit.Artist != "" {
		id, err := e.artist(edit.Artist)
		if err != nil {
			return err
		}
		artistID = id
	}
	if artistID != song.ArtistID {
		updates["artist_id"] = artistID
		// what it matched under the wrong name means nothing now
		updates["mb_recording_id"] = ""
	}

	key := albumKey{song.Album.Name, song.Album.ArtistID}
	hasAlbum := song.Album.ID != 0
	if edit.Album != "" {
		key.name = edit.Album
	}
	if edit.AlbumArtist != "" {
		id, err := e.artist(edit.AlbumArtist)
		if err != nil {
			return err
		}
		key.artistID = id
	} else if (edit.Artist != "" && edit.Album != "") || !hasAlbum || song.Album.ArtistID == song.ArtistID {
		key.artistID = artistID
	}
	// a song on no album stays so unless it's given one
	if (hasAlbum || edit.Album != "") && key != (albumKey{song.Album.Name, song.Album.ArtistID}) {
		id, err := e.album(key, song.YearID)
		if err != nil {
			return err
		}
		if id != song.AlbumID {
			updates["album_id"] = id
			if e.moved[song.AlbumID] == nil {
				e.moved[song.AlbumID] = map[int]bool{}
			}
			e.moved[song.AlbumID][id] = true
			// the album may match MusicBrainz now that it has this song
			if err := e.tx.Delete(&AlbumLookup{}, "album_id = ?", id).Error; err != nil {
				return err
			}
		}
	}
	if len(updates) == 0 {
		return nil
	}
	if err := e.tx.Model(&Song{}).Where("id = ?", song.ID).Updates(updates).Error; err != nil {
		return err
	}
	if artistID == song.ArtistID {
		return nil
	}
	// look it up again by its new name, but not by its audio in a later run,
	// which could move it to another artist
	if err := e.tx.Delete(&SongLookup{}, "song_id = ?", song.ID).Error; err != nil {
		return err
	}
	return e.tx.Save(&FingerprintLookup{SongID: song.ID, Status: lookupSkipped, Note: "its artist was set by hand"}).Error
}

// moveCovers gives the cover of an album whose songs all moved to one other
// album to that one, if it has none. The cover of an album that matched
// MusicBrainz may be for the wrong album, so that's left to be looked up.
func (e *songEditor) moveCovers() error {
	for from, to := range e.moved {
		if len(to) != 1 {
			continue
		}
		var old Album
		err := e.tx.Where("id = ? AND cover_hash <> '' AND COALESCE(mb_release_group_id, '') = ''", from).
			Where("NOT EXISTS (SELECT 1 FROM songs WHERE songs.album_id = albums.id)").
			Limit(1).Find(&old).Error
		if err != nil {
			return err
		}
		for id := range to {
			if old.ID == 0 {
				break
			}
			err := e.tx.Model(&Album{}).Where("id = ? AND COALESCE(cover_hash, '') = ''", id).
				Update("cover_hash", old.CoverHash).Error
			if err != nil {
				return err
			}
		}
	}
	return nil
}

// deleteEmptied deletes those of the albums that have no songs left, and
// those of the artists that have no songs or albums left.
func deleteEmptied(tx *gorm.DB, albums, artists map[int]bool) error {
	for id := range albums {
		err := tx.Where("id = ? AND NOT EXISTS (SELECT 1 FROM songs WHERE songs.album_id = albums.id)", id).
			Delete(&Album{}).Error
		if err != nil {
			return err
		}
	}
	for id := range artists {
		err := tx.Where("id = ?", id).
			Where("NOT EXISTS (SELECT 1 FROM songs WHERE songs.artist_id = artists.id)").
			Where("NOT EXISTS (SELECT 1 FROM albums WHERE albums.artist_id = artists.id)").
			Delete(&Artist{}).Error
		if err != nil {
			return err
		}
	}
	return nil
}

// nameLimit is how many names are suggested.
const nameLimit = 20

var errNameKind = errors.New("unknown kind of name")

// SuggestNames lists distinct artist or album names containing query,
// ignoring case, with those that start with it first.
func (s *DBStore) SuggestNames(kind, query string) ([]string, error) {
	model, ok := map[string]any{"artist": &Artist{}, "album": &Album{}}[kind]
	if !ok {
		return nil, errNameKind
	}
	q := escapeLike(strings.ToLower(query))
	var rows []struct{ Name string }
	err := s.DB.Model(model).
		Select(`name, MIN(CASE WHEN LOWER(name) LIKE ? ESCAPE '\' THEN 0 ELSE 1 END) AS later`, q+"%").
		Where(`LOWER(name) LIKE ? ESCAPE '\'`, "%"+q+"%").
		Group("name").Order("later, LENGTH(name), name").Limit(nameLimit).
		Scan(&rows).Error
	names := make([]string, len(rows))
	for i, r := range rows {
		names[i] = r.Name
	}
	return names, err
}
