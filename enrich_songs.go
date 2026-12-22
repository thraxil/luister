package main

// Matching songs to MusicBrainz recordings one at a time, for songs on
// albums that didn't match a release: mostly samplers and compilations
// ("SXSW 2008 Showcasing Artists", "Paste Magazine #16") holding one song
// by each artist. A song is matched when a recording has its artist and
// (nearly) its title. Then it gets the recording id, and, logged like album
// changes:
//   - the year of the recording's first release, if that's earlier
//   - the recording's title, and its artist's canonical name
// The song stays on its album.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"
)

// SongLookup records that a song was looked up on its own, so enrichment
// can stop and resume. Songs with status "error" are tried again.
type SongLookup struct {
	SongID        int `gorm:"primaryKey;autoIncrement:false"`
	UpdatedAt     time.Time
	Status        string `gorm:"index"` // matched, no_match, skipped, error
	MBRecordingID string
	Note          string
}

// minSongTitleSimilarity is how alike a song's title and a recording's must
// be. It's stricter than for tracks of a matched release, since there are
// no other songs to back the match up.
const minSongTitleSimilarity = 0.9

// recordingRef is a change's SourceRef for a recording. Release ids are
// stored bare, as album matching always has.
func recordingRef(id string) string { return "recording/" + id }

// songTitleSimilarity scores how alike a song's title and a recording's are,
// from 0 to 1. Unlike titleSimilarity, parentheticals count: "Holy Tears
// (live)" isn't the studio recording of "Holy Tears".
func songTitleSimilarity(a, b string) float64 {
	ka, kb := []rune(normKey(a)), []rune(normKey(b))
	if len(ka) == 0 || len(kb) == 0 {
		return 0
	}
	return 1 - float64(osaDistance(ka, kb))/float64(max(len(ka), len(kb)))
}

// bestRecording picks the recording of a song from search results: by the
// artist, with the title, and of those the most alike title, then the
// earliest released. ok is false if none will do.
func bestRecording(artist, title string, results []mbRecording) (mbRecording, bool) {
	type candidate struct {
		rec   mbRecording
		score float64
	}
	var cs []candidate
	for _, r := range results {
		if r.Video || placeholderTitle.MatchString(strings.TrimSpace(r.Title)) || !artistMatches(artist, r.ArtistCredit) {
			continue
		}
		if score := songTitleSimilarity(title, r.Title); score >= minSongTitleSimilarity {
			cs = append(cs, candidate{r, score})
		}
	}
	if len(cs) == 0 {
		return mbRecording{}, false
	}
	slices.SortStableFunc(cs, func(a, b candidate) int {
		switch {
		case a.score > b.score:
			return -1
		case a.score < b.score:
			return 1
		}
		da, db := a.rec.FirstReleaseDate, b.rec.FirstReleaseDate
		switch {
		case da == db:
			return 0
		case da == "":
			return 1
		case db == "":
			return -1
		}
		return strings.Compare(da, db)
	})
	return cs[0].rec, true
}

// applySongMatch writes what a recording says about a song and its artist,
// logging every change. It returns how many fields changed. source is
// sourceMusicBrainz when the song was matched by its artist and title, or
// sourceAcoustID when by its audio; then its artist can be wrong too, and
// it's moved to the recording's.
func applySongMatch(db *gorm.DB, song Song, rec mbRecording, source string) (int, error) {
	changes := 0
	err := db.Transaction(func(tx *gorm.DB) error {
		log := &changeLog{tx: tx, albumID: song.AlbumID, source: source, ref: recordingRef(rec.ID)}
		updates := map[string]any{"mb_recording_id": rec.ID}
		if betterTitle(song.Title, rec.Title) && !log.rejected("song", song.ID, "title", rec.Title) {
			updates["title"] = rec.Title
			if err := log.add("song", song.ID, "title", song.Title, rec.Title); err != nil {
				return err
			}
		}
		if y := releaseYear(rec.FirstReleaseDate); betterYear(song.Year.Year, y) && !log.rejected("song", song.ID, "year", y) {
			var year Year
			if err := tx.Where(Year{Year: y}).FirstOrCreate(&year).Error; err != nil {
				return err
			}
			updates["year_id"] = year.ID
			if err := log.add("song", song.ID, "year", song.Year.Year, y); err != nil {
				return err
			}
		}
		if source == sourceAcoustID {
			artist, err := betterArtist(tx, log, song, rec.ArtistCredit)
			if err != nil {
				return err
			}
			if artist.ID != 0 {
				updates["artist_id"] = artist.ID
			}
		}
		if err := tx.Model(&Song{}).Where("id = ?", song.ID).Updates(updates).Error; err != nil {
			return err
		}
		if err := applyArtist(tx, log, song.ArtistID, rec.ArtistCredit); err != nil {
			return err
		}
		if log.err != nil {
			return log.err
		}
		changes = log.count
		return nil
	})
	return changes, err
}

// enrichSong looks one song up and applies the match, returning the lookup
// to record.
func enrichSong(ctx context.Context, db *gorm.DB, mb *MusicBrainz, songID int) (SongLookup, int, error) {
	lookup := SongLookup{SongID: songID}
	var song Song
	if err := db.Preload("Year").Preload("Artist").First(&song, songID).Error; err != nil {
		return lookup, 0, err
	}
	if song.Artist.ID == 0 || strings.TrimSpace(song.Title) == "" || strings.TrimSpace(song.Artist.Name) == "" ||
		skipNames.MatchString(song.Title) || skipNames.MatchString(song.Artist.Name) {
		lookup.Status, lookup.Note = lookupSkipped, "no usable artist name or title"
		return lookup, 0, nil
	}
	results, err := mb.SearchRecordings(ctx, song.Artist.Name, song.Title, 10)
	if err != nil {
		return lookup, 0, err
	}
	rec, ok := bestRecording(song.Artist.Name, song.Title, results)
	if !ok {
		lookup.Status = lookupNoMatch
		return lookup, 0, nil
	}
	changes, err := applySongMatch(db, song, rec, sourceMusicBrainz)
	if err != nil {
		return lookup, 0, err
	}
	lookup.Status, lookup.MBRecordingID = lookupMatched, rec.ID
	return lookup, changes, nil
}

// lookUpSong looks one song up, applies a match and records the lookup. A
// failed lookup is recorded as an error, to be tried again; the error
// returned is only for a missing song or a database failure.
func lookUpSong(ctx context.Context, db *gorm.DB, mb *MusicBrainz, id int) (SongLookup, int, error) {
	lookup, changes, err := enrichSong(ctx, db, mb, id)
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		return lookup, 0, err
	case ctx.Err() != nil:
		return lookup, 0, ctx.Err()
	case err != nil:
		lookup.Status, lookup.Note = lookupError, err.Error()
	}
	return lookup, changes, db.Save(&lookup).Error
}

// unmatchedSongs starts a query for songs with a title and no recording.
func unmatchedSongs(db *gorm.DB) *gorm.DB {
	return db.Model(&Song{}).
		Where("songs.title <> ''").
		Where("songs.mb_recording_id IS NULL OR songs.mb_recording_id = ''")
}

// songsToEnrich lists songs to look up on their own: those with no
// recording, on albums that were looked up and not matched, that haven't
// been looked up themselves (or whose lookup failed), oldest first.
func songsToEnrich(db *gorm.DB, limit int) ([]int, error) {
	q := unmatchedSongs(db).
		Joins("JOIN album_lookups ON album_lookups.album_id = songs.album_id").
		Joins("LEFT JOIN song_lookups ON song_lookups.song_id = songs.id").
		Where("album_lookups.status IN ?", []string{lookupNoMatch, lookupSkipped}).
		Where("song_lookups.song_id IS NULL OR song_lookups.status = ?", lookupError).
		Order("songs.id")
	if limit > 0 {
		q = q.Limit(limit)
	}
	var ids []int
	err := q.Pluck("songs.id", &ids).Error
	return ids, err
}

// albumSongLookups is what looking up an album's songs one by one did.
type albumSongLookups struct {
	Songs, Matched, Changes int
}

// lookUpAlbumSongs looks up each of an album's songs that has no
// recording, whether or not it was looked up before. It stops at the first
// error from the database or ctx; MusicBrainz errors are recorded on the
// songs.
func lookUpAlbumSongs(ctx context.Context, db *gorm.DB, mb *MusicBrainz, albumID int) (albumSongLookups, error) {
	var out albumSongLookups
	var ids []int
	if err := unmatchedSongs(db).Where("album_id = ?", albumID).Order("track, id").Pluck("id", &ids).Error; err != nil {
		return out, err
	}
	for _, id := range ids {
		lookup, changes, err := lookUpSong(ctx, db, mb, id)
		if err != nil {
			return out, err
		}
		out.Songs++
		out.Changes += changes
		if lookup.Status == lookupMatched {
			out.Matched++
		}
	}
	return out, nil
}

// String says what looking up an album's songs did, for a lookup's note.
func (l albumSongLookups) String() string {
	if l.Songs == 0 {
		return ""
	}
	return fmt.Sprintf("%d of %d songs matched on their own", l.Matched, l.Songs)
}
