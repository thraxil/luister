package main

import (
	"math/rand/v2"
	"slices"
	"time"

	"gorm.io/gorm"
)

// RandomFilter says which songs RandomSongs and RandomAlbum pick from, and
// how. The zero value picks from every playable song, all equally likely.
type RandomFilter struct {
	// Rating picks only songs with this rating (0 for unrated); nil for any.
	Rating *int
	// Tag picks only songs with this tag; "" for any.
	Tag string
	// NotPlayedSince leaves out songs played after this; zero for none.
	NotPlayedSince time.Time
	// Weighted makes higher rated songs likelier (see ratingWeight).
	Weighted bool
}

// ratingWeight is how likely a weighted pick is to choose a song with this
// rating, relative to the others: 5 stars is four times as likely as 1, in
// even steps, and unrated is the same as 3.
func ratingWeight(rating int) int {
	if rating < 1 || rating > 5 {
		rating = 3
	}
	return 1 + 3*rating // 4, 7, 10, 13, 16
}

// randomSongs starts a query for the songs a random pick chooses from.
func (s *DBStore) randomSongs(f RandomFilter) *gorm.DB {
	q := s.DB.Model(&Song{}).Where("EXISTS (SELECT 1 FROM files WHERE files.song_id = songs.id)")
	if f.Rating != nil {
		q = q.Where("songs.rating = ?", *f.Rating)
	}
	if f.Tag != "" {
		q = q.Where(`songs.id IN (SELECT song_tags.song_id FROM song_tags
			JOIN tags ON tags.id = song_tags.tag_id WHERE tags.name = ?)`, f.Tag)
	}
	if !f.NotPlayedSince.IsZero() {
		q = q.Where(`NOT EXISTS (SELECT 1 FROM plays
			WHERE plays.song_id = songs.id AND plays.created_at > ?)`, f.NotPlayedSince)
	}
	return q
}

func (s *DBStore) RandomSongs(n int, f RandomFilter) ([]Song, error) {
	ids, err := s.randomSongIDs(n, f)
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	var songs []Song
	if err := s.songs().Where("songs.id IN ?", ids).Find(&songs).Error; err != nil {
		return nil, err
	}
	// they come back in no particular order, which may well be by id
	rand.Shuffle(len(songs), func(i, j int) { songs[i], songs[j] = songs[j], songs[i] })
	return songs, nil
}

func (s *DBStore) randomSongIDs(n int, f RandomFilter) ([]int, error) {
	var ids []int
	if !f.Weighted {
		err := s.randomSongs(f).Order("random()").Limit(n).Pluck("songs.id", &ids).Error
		return ids, err
	}

	// Songs with the same rating are equally likely, so first pick how many
	// come from each rating, then that many of its songs.
	var rows []struct {
		Rating int
		Count  int
	}
	err := s.randomSongs(f).Select("songs.rating AS rating, COUNT(*) AS count").
		Group("songs.rating").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	counts := map[int]int{}
	for _, r := range rows {
		counts[r.Rating] = r.Count
	}
	for rating, k := range pickRatings(counts, n, rand.IntN) {
		var picked []int
		err := s.randomSongs(f).Where("songs.rating = ?", rating).
			Order("random()").Limit(k).Pluck("songs.id", &picked).Error
		if err != nil {
			return nil, err
		}
		ids = append(ids, picked...)
	}
	return ids, nil
}

func (s *DBStore) RandomAlbum(f RandomFilter) ([]Song, error) {
	// Albums with no matching songs aren't candidates, which comes to the
	// same as drawing albums until one has some. A blank album name means
	// bad tags: those songs aren't an album, just an artist's loose files.
	var albums []albumRatings
	err := s.randomSongs(f).Joins("JOIN albums ON albums.id = songs.album_id").
		Where("TRIM(albums.name) <> ''").
		Select(`songs.album_id AS album_id,
			SUM(CASE WHEN songs.rating BETWEEN 1 AND 5 THEN songs.rating ELSE 3 END) AS stars,
			COUNT(*) AS songs`).
		Group("songs.album_id").Scan(&albums).Error
	if err != nil || len(albums) == 0 {
		return nil, err
	}
	i := rand.IntN(len(albums))
	if f.Weighted {
		i = pickWeightedAlbum(albums, rand.Float64())
	}
	var songs []Song
	err = s.songs().Where("songs.id IN (?)", s.randomSongs(f).Select("songs.id")).
		Where("songs.album_id = ?", albums[i].AlbumID).
		Order("songs.track asc, songs.id asc").Find(&songs).Error
	return songs, err
}

// albumRatings adds up the ratings of an album's songs, unrated ones
// counting as 3 stars.
type albumRatings struct {
	AlbumID int
	Stars   int
	Songs   int
}

// weight is ratingWeight for the album's average rating.
func (a albumRatings) weight() float64 {
	return 1 + 3*float64(a.Stars)/float64(a.Songs)
}

// pickWeightedAlbum returns the index of an album, each with a chance in
// proportion to its weight. x is a random number in [0, 1).
func pickWeightedAlbum(albums []albumRatings, x float64) int {
	total := 0.0
	for _, a := range albums {
		total += a.weight()
	}
	x *= total
	for i, a := range albums {
		x -= a.weight()
		if x < 0 {
			return i
		}
	}
	return len(albums) - 1 // rounding
}

// pickRatings draws up to n songs one at a time without replacement, each
// with a chance in proportion to its rating's weight. counts is how many
// songs have each rating; the result is how many were drawn from each.
// intN returns a random number in [0, n).
func pickRatings(counts map[int]int, n int, intN func(n int) int) map[int]int {
	ratings := make([]int, 0, len(counts))
	total := 0
	for r, c := range counts {
		ratings = append(ratings, r)
		total += c * ratingWeight(r)
	}
	slices.Sort(ratings)
	picked := map[int]int{}
	for ; n > 0 && total > 0; n-- {
		x := intN(total)
		for _, r := range ratings {
			w := (counts[r] - picked[r]) * ratingWeight(r)
			if x < w {
				picked[r]++
				total -= ratingWeight(r)
				break
			}
			x -= w
		}
	}
	return picked
}
