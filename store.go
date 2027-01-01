package main

import (
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"
)

// ErrNotFound is returned by Store lookups for a record that doesn't exist.
var ErrNotFound = gorm.ErrRecordNotFound

type Store interface {
	CountSongs() (int64, error)
	CountUnratedSongs() (int64, error)
	CountArtists() (int64, error)
	// RecentSongs lists songs newest first, with the total number of songs.
	RecentSongs(offset, limit int) ([]Song, int64, error)
	GetRecentPlays(limit int) ([]Play, error)

	// Song returns a song with its artist, album, year, tags and files.
	Song(id int) (Song, error)
	RenameSong(id int, title string) (Song, error)
	// EditSongs changes the artist or album of songs, and returns them as
	// they are afterwards with the names of any artists it made. The error
	// wraps ErrUnknownSong if a song id doesn't exist.
	EditSongs(ids []int, edit SongEdit) ([]Song, []string, error)
	// SuggestNames lists some "artist" or "album" names containing query.
	SuggestNames(kind, query string) ([]string, error)
	SetSongTags(id int, names []string) error
	SetRating(id, rating int) error
	RecordPlay(id int) error

	// Album returns an album with its artist and year, and its songs in
	// track order.
	Album(id int) (Album, []Song, error)
	RenameAlbum(id int, name string) (Album, error)
	// AlbumTags lists the tags on an album's songs by name, with how many
	// of its songs have each.
	AlbumTags(id int) ([]TagCount, error)
	// TagAlbum adds tags to every song on an album, keeping those they have.
	TagAlbum(id int, names []string) error

	// Artist returns an artist, their albums by name, and their songs,
	// best rated first.
	Artist(id int) (Artist, []Album, []Song, error)
	RenameArtist(id int, name string) (Artist, error)
	// Artists lists artists by name, optionally only those under one
	// letter of the index (see ArtistLetter), with the total that match.
	Artists(letter ArtistLetter, offset, limit int) ([]Artist, int64, error)
	// ArtistLetters counts the artists under each letter of the index.
	ArtistLetters() ([]LetterCount, error)

	Search(query string) (SearchResults, error)
	// RandomSongs returns up to n different random songs that match the
	// filter and have a file to play.
	RandomSongs(n int, f RandomFilter) ([]Song, error)
	// RandomAlbum picks a random album that has songs matching the filter
	// and returns only those songs, in track order; none if no album does.
	// Weighted goes by the average rating of an album's matching songs.
	RandomAlbum(f RandomFilter) ([]Song, error)

	// PlayStats returns the plays since a time (all if it's zero), and up
	// to limit each of the most played songs, artists, albums and tags.
	PlayStats(since time.Time, limit int) (PlayStats, error)
	// SongPlayTimes returns when a song was last played, newest first.
	SongPlayTimes(id, limit int) ([]time.Time, error)
	// RediscoverSongs returns playable songs rated 4 or 5 that were last
	// played before a time, best rated first, then longest ago.
	RediscoverSongs(before time.Time, limit int) ([]Song, error)

	Tags() ([]TagCount, error)
	// Tag returns a tag and its songs.
	Tag(name string) (Tag, []Song, error)

	// Playlists lists playlists by name, with their song counts.
	Playlists() ([]PlaylistSummary, error)
	// Playlist returns a playlist and its songs in order. Songs that no
	// longer exist are left out.
	Playlist(id int) (Playlist, []Song, error)
	// CreatePlaylist, SetPlaylistSongs and AppendPlaylistSongs return an
	// error wrapping ErrUnknownSong if a song id doesn't exist.
	CreatePlaylist(name string, songIDs []int) (Playlist, error)
	RenamePlaylist(id int, name string) (Playlist, error)
	DeletePlaylist(id int) error
	// SetPlaylistSongs replaces a playlist's songs.
	SetPlaylistSongs(id int, songIDs []int) error
	// AppendPlaylistSongs adds songs to the end of a playlist.
	AppendPlaylistSongs(id int, songIDs []int) error

	// Changes lists metadata changes, newest first, with the total that
	// match the filter.
	Changes(f ChangeFilter, offset, limit int) ([]ChangeView, int64, error)
	// UndoChanges puts back the old values of changes. It returns them as
	// they are afterwards, and why any couldn't be undone, by id.
	UndoChanges(ids []int64) ([]ChangeView, map[int64]string, error)
}

type SearchResults struct {
	Artists []Artist
	Albums  []Album
	Songs   []Song
	// FileSongs are songs that match only by the name of one of their files.
	FileSongs []Song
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
	return withPlayCount(s.DB.Model(&Song{})).Preload("Artist").Preload("Album").Preload("Files")
}

// withPlayCount makes a song query fill in PlayCount.
func withPlayCount(db *gorm.DB) *gorm.DB {
	return db.Select("songs.*, (SELECT COUNT(*) FROM plays WHERE plays.song_id = songs.id) AS play_count")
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

func (s *DBStore) RecentSongs(offset, limit int) ([]Song, int64, error) {
	total, err := s.CountSongs()
	if err != nil {
		return nil, 0, err
	}
	var songs []Song
	err = s.songs().Order("created_at desc, id desc").Offset(offset).Limit(limit).Find(&songs).Error
	return songs, total, err
}

func (s *DBStore) GetRecentPlays(limit int) ([]Play, error) {
	var plays []Play
	err := s.DB.Limit(limit).Order("created_at desc").
		Preload("Song", withPlayCount).Preload("Song.Artist").Preload("Song.Album").Preload("Song.Files").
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
		tags, err := findOrCreateTags(tx, names)
		if err != nil {
			return err
		}
		return tx.Model(&song).Association("Tags").Replace(tags)
	})
}

func findOrCreateTags(tx *gorm.DB, names []string) ([]Tag, error) {
	tags := make([]Tag, len(names))
	for i, name := range names {
		if err := tx.Where(Tag{Name: name}).FirstOrCreate(&tags[i]).Error; err != nil {
			return nil, err
		}
	}
	return tags, nil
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

func (s *DBStore) AlbumTags(id int) ([]TagCount, error) {
	var tags []TagCount
	err := s.DB.Table("tags").
		Select("tags.name AS name, COUNT(*) AS songs").
		Joins("JOIN song_tags ON song_tags.tag_id = tags.id").
		Joins("JOIN songs ON songs.id = song_tags.song_id").
		Where("songs.album_id = ?", id).
		Group("tags.id, tags.name").
		Order("upper(tags.name) asc").
		Scan(&tags).Error
	return tags, err
}

func (s *DBStore) TagAlbum(id int, names []string) error {
	var album Album
	if err := s.DB.Select("id").First(&album, id).Error; err != nil {
		return err
	}
	return s.DB.Transaction(func(tx *gorm.DB) error {
		tags, err := findOrCreateTags(tx, names)
		if err != nil {
			return err
		}
		for _, tag := range tags {
			err := tx.Exec(`INSERT INTO song_tags (song_id, tag_id)
				SELECT id, CAST(? AS BIGINT) FROM songs
				WHERE album_id = ? AND id NOT IN (SELECT song_id FROM song_tags WHERE tag_id = ?)`,
				tag.ID, id, tag.ID).Error
			if err != nil {
				return err
			}
		}
		return nil
	})
}

// albumsByYearSQL orders albums oldest first, then by name. Albums without
// a year (no year row, or one that's "" or "0") come last.
const albumsByYearSQL = `CASE WHEN years.year IS NULL OR years.year IN ('', '0') THEN 1 ELSE 0 END,
	CASE WHEN years.year IN ('', '0') THEN NULL ELSE years.year END asc,
	upper(albums.name) asc, albums.id asc`

func (s *DBStore) Artist(id int) (Artist, []Album, []Song, error) {
	var artist Artist
	if err := s.DB.First(&artist, id).Error; err != nil {
		return artist, nil, nil, err
	}
	var albums []Album
	err := s.DB.Preload("Year").Select("albums.*").
		Joins("LEFT JOIN years ON years.id = albums.year_id").
		Where("albums.artist_id = ?", id).
		Order(albumsByYearSQL).Find(&albums).Error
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

func (s *DBStore) Artists(letter ArtistLetter, offset, limit int) ([]Artist, int64, error) {
	q := s.DB.Model(&Artist{})
	switch letter {
	case AllArtists:
	case OtherArtists:
		q = q.Where(firstLetterSQL+" NOT IN ?", indexLetters)
	default:
		q = q.Where(firstLetterSQL+" = ?", string(letter))
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var artists []Artist
	err := q.Order("upper(name) asc, id asc").Offset(offset).Limit(limit).Find(&artists).Error
	return artists, total, err
}

func (s *DBStore) ArtistLetters() ([]LetterCount, error) {
	var rows []struct {
		Letter string
		Count  int64
	}
	err := s.DB.Model(&Artist{}).
		Select(firstLetterSQL + " AS letter, COUNT(*) AS count").
		Group(firstLetterSQL).
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	counts := map[ArtistLetter]int64{}
	for _, r := range rows {
		// the same split as Artists' filters: = one of indexLetters, or not
		letter := OtherArtists
		if slices.Contains(indexLetters, r.Letter) {
			letter = ArtistLetter(r.Letter)
		}
		counts[letter] += r.Count
	}
	out := make([]LetterCount, 0, len(indexLetters)+1)
	for _, l := range indexLetters {
		out = append(out, LetterCount{Letter: ArtistLetter(l), Count: counts[ArtistLetter(l)]})
	}
	return append(out, LetterCount{Letter: OtherArtists, Count: counts[OtherArtists]}), nil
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
	if err != nil {
		return r, err
	}
	// Kept apart from the title matches: filenames include directories, so an
	// artist's name can match a lot of them.
	err = s.songs().
		Where(`LOWER(COALESCE(title, '')) NOT LIKE ? ESCAPE '\'`, pattern).
		Where(`EXISTS (SELECT 1 FROM files WHERE files.song_id = songs.id AND LOWER(files.filename) LIKE ? ESCAPE '\')`, pattern).
		Order("(SELECT MIN(files.filename) FROM files WHERE files.song_id = songs.id) asc, songs.id asc").
		Limit(searchLimit).Find(&r.FileSongs).Error
	return r, err
}

// escapeLike escapes the LIKE wildcards in s, using backslash as the escape
// character.
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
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

// ArtistLetter is an entry in the artist index: "A" to "Z" for names
// starting with that letter (ignoring case), "#" for every other name
// (digits, symbols, accented letters, blank), or "" for all artists.
type ArtistLetter string

const (
	AllArtists   ArtistLetter = ""
	OtherArtists ArtistLetter = "#"
)

// The index letters are compared with = and IN rather than a range: under a
// locale collation, BETWEEN 'A' AND 'Z' also takes in letters like 'É'.
var indexLetters = strings.Split("ABCDEFGHIJKLMNOPQRSTUVWXYZ", "")

// firstLetterSQL is a name's first character, upper-cased (SQLite and
// Postgres both count SUBSTR in characters, not bytes).
const firstLetterSQL = "UPPER(SUBSTR(name, 1, 1))"

// ParseArtistLetter reads an index entry: a letter in either case, "#", or
// "" for all artists.
func ParseArtistLetter(s string) (ArtistLetter, bool) {
	if s == "" || s == "#" {
		return ArtistLetter(s), true
	}
	if len(s) == 1 {
		up := strings.ToUpper(s)
		if up >= "A" && up <= "Z" {
			return ArtistLetter(up), true
		}
	}
	return "", false
}

type LetterCount struct {
	Letter ArtistLetter
	Count  int64
}
