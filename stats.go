package main

import (
	"time"
	_ "time/tzdata" // the server may not have time zones installed

	"gorm.io/gorm"
)

// SongPlays, ArtistPlays and AlbumPlays are how often something was played
// in some period.
type SongPlays struct {
	Song  Song
	Plays int
}

type ArtistPlays struct {
	Artist Artist
	Plays  int
}

type AlbumPlays struct {
	Album Album
	Plays int
}

type TagPlays struct {
	Name  string
	Plays int
}

// PlayStats are the most played things in some period, most played first.
type PlayStats struct {
	// Times is when each play was, oldest first.
	Times   []time.Time
	Songs   []SongPlays
	Artists []ArtistPlays
	Albums  []AlbumPlays
	// Tags counts a play towards each of the song's tags.
	Tags []TagPlays
}

type playCount struct {
	ID    int
	Total int
}

// playsSince starts a query for the plays since a time (all if it's zero),
// joined with their songs.
func (s *DBStore) playsSince(since time.Time) *gorm.DB {
	q := s.DB.Table("plays").Joins("JOIN songs ON songs.id = plays.song_id")
	if !since.IsZero() {
		q = q.Where("plays.created_at >= ?", since)
	}
	return q
}

// topPlayed counts plays by a column holding ids, such as songs.artist_id.
// Among equals, the most recently played comes first.
func (s *DBStore) topPlayed(column string, since time.Time, limit int) ([]playCount, []int, error) {
	var counts []playCount
	err := s.playsSince(since).
		Where(column + " <> 0"). // songs on no album, for one
		Select(column + " AS id, COUNT(*) AS total").
		Group(column).
		Order("total DESC, MAX(plays.created_at) DESC, " + column).
		Limit(limit).Scan(&counts).Error
	ids := make([]int, len(counts))
	for i, c := range counts {
		ids[i] = c.ID
	}
	return counts, ids, err
}

func (s *DBStore) PlayStats(since time.Time, limit int) (PlayStats, error) {
	var st PlayStats
	err := s.playsSince(since).Order("plays.created_at").Pluck("plays.created_at", &st.Times).Error
	if err != nil || len(st.Times) == 0 {
		return st, err
	}

	counts, ids, err := s.topPlayed("plays.song_id", since, limit)
	if err != nil {
		return st, err
	}
	var songs []Song
	if err := s.songs().Where("songs.id IN ?", ids).Find(&songs).Error; err != nil {
		return st, err
	}
	songByID := map[int]Song{}
	for _, song := range songs {
		songByID[song.ID] = song
	}
	for _, c := range counts {
		if song, ok := songByID[c.ID]; ok {
			st.Songs = append(st.Songs, SongPlays{song, c.Total})
		}
	}

	counts, ids, err = s.topPlayed("songs.artist_id", since, limit)
	if err != nil {
		return st, err
	}
	var artists []Artist
	if err := s.DB.Where("id IN ?", ids).Find(&artists).Error; err != nil {
		return st, err
	}
	artistByID := map[int]Artist{}
	for _, a := range artists {
		artistByID[a.ID] = a
	}
	for _, c := range counts {
		if a, ok := artistByID[c.ID]; ok {
			st.Artists = append(st.Artists, ArtistPlays{a, c.Total})
		}
	}

	counts, ids, err = s.topPlayed("songs.album_id", since, limit)
	if err != nil {
		return st, err
	}
	var albums []Album
	if err := s.DB.Preload("Artist").Preload("Year").Where("id IN ?", ids).Find(&albums).Error; err != nil {
		return st, err
	}
	albumByID := map[int]Album{}
	for _, a := range albums {
		albumByID[a.ID] = a
	}
	for _, c := range counts {
		if a, ok := albumByID[c.ID]; ok {
			st.Albums = append(st.Albums, AlbumPlays{a, c.Total})
		}
	}

	err = s.playsSince(since).
		Joins("JOIN song_tags ON song_tags.song_id = songs.id").
		Joins("JOIN tags ON tags.id = song_tags.tag_id").
		Select("tags.name AS name, COUNT(*) AS plays").
		Group("tags.id, tags.name").
		Order("COUNT(*) DESC, MAX(plays.created_at) DESC, tags.id").
		Limit(limit).Scan(&st.Tags).Error
	return st, err
}

func (s *DBStore) SongPlayTimes(id, limit int) ([]time.Time, error) {
	var times []time.Time
	err := s.DB.Model(&Play{}).Where("song_id = ?", id).
		Order("created_at DESC").Limit(limit).Pluck("created_at", &times).Error
	return times, err
}

func (s *DBStore) RediscoverSongs(before time.Time, limit int) ([]Song, error) {
	var songs []Song
	err := s.songs().
		Where("songs.rating >= 4").
		Where("EXISTS (SELECT 1 FROM files WHERE files.song_id = songs.id)").
		Where("EXISTS (SELECT 1 FROM plays WHERE plays.song_id = songs.id)").
		Where("NOT EXISTS (SELECT 1 FROM plays WHERE plays.song_id = songs.id AND plays.created_at >= ?)", before).
		Order("songs.rating DESC, (SELECT MAX(plays.created_at) FROM plays WHERE plays.song_id = songs.id), songs.id").
		Limit(limit).Find(&songs).Error
	return songs, err
}

// playPeriod is the plays in one bar of the chart. Its dates are inclusive.
type playPeriod struct {
	Start string `json:"start"`
	End   string `json:"end"`
	Plays int    `json:"plays"`
}

const dateFormat = "2006-01-02"

func startOfDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

// playPeriods counts plays per day, week (from Monday) or month, whichever
// suits the length of time, from one time to another. Periods without plays
// are included. Days are those of from's time zone.
func playPeriods(times []time.Time, from, to time.Time) (unit string, periods []playPeriod) {
	loc := from.Location()
	from, to = startOfDay(from), startOfDay(to.In(loc))
	start := startOfDay
	next := func(t time.Time) time.Time { return t.AddDate(0, 0, 1) }
	switch days := to.Sub(from).Hours() / 24; {
	case days <= 92:
		unit = "day"
	case days <= 2*366:
		unit = "week"
		start = func(t time.Time) time.Time {
			return startOfDay(t).AddDate(0, 0, -(int(t.Weekday())+6)%7)
		}
		next = func(t time.Time) time.Time { return t.AddDate(0, 0, 7) }
	default:
		unit = "month"
		start = func(t time.Time) time.Time {
			return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, loc)
		}
		next = func(t time.Time) time.Time { return t.AddDate(0, 1, 0) }
	}

	counts := map[string]int{}
	for _, t := range times {
		counts[start(t.In(loc)).Format(dateFormat)]++
	}
	for p := start(from); !p.After(to); p = next(p) {
		first, last := p, next(p).AddDate(0, 0, -1)
		// the first and last week or month may be cut short
		if first.Before(from) {
			first = from
		}
		if last.After(to) {
			last = to
		}
		periods = append(periods, playPeriod{
			Start: first.Format(dateFormat),
			End:   last.Format(dateFormat),
			Plays: counts[p.Format(dateFormat)],
		})
	}
	return unit, periods
}
