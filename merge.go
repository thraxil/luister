package main

// Merging duplicate artists and albums that enrichment showed to be the
// same, the way renaming one to the other's name does. Matching usually
// merges duplicates itself, by giving them the same canonical name; this
// finds the rest.
//
// Artists are the same if they have the same MusicBrainz id. An artist that
// was never matched also joins a matched one whose name differs only by
// case or spacing. A leading "The" isn't enough for that: "Darkness" may
// not be "The Darkness", and merges can't be undone. Albums are the same if
// they're by the same artist and in the same release group.

import (
	"context"
	"errors"
	"log"
	"strconv"
	"strings"
	"unicode"

	"gorm.io/gorm"
)

// duplicate is an artist or album to merge into another.
type duplicate struct {
	from, to int
	// name is the one that goes away's.
	name string
	// ref is the MusicBrainz record both are.
	ref string
}

// spacingKey is a name without case or spacing, or "" if it's too vague to
// go by.
func spacingKey(name string) string {
	if vagueName(name) {
		return ""
	}
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, name)
}

// mergeCandidate is an artist or album that may have duplicates.
type mergeCandidate struct {
	ID   int
	Name string
	// MBID is its MusicBrainz id, or "".
	MBID     string
	ArtistID int
	Songs    int
}

// undoneNames finds the names of artists or albums ("artist" or "album")
// that were set and then undone.
func undoneNames(db *gorm.DB, kind string) (map[NamedRef]bool, error) {
	var changes []MetadataChange
	err := db.Where("kind = ? AND field = 'name' AND undone_at IS NOT NULL", kind).Find(&changes).Error
	out := map[NamedRef]bool{}
	for _, c := range changes {
		out[NamedRef{c.ObjectID, c.NewValue}] = true
	}
	return out, err
}

// planMerges picks which of each group to keep, and lists the others. It
// keeps a matched one, then the one with the most songs, then the oldest.
// One whose renaming to the kept one's name was undone is left alone.
func planMerges(groups [][]mergeCandidate, undone map[NamedRef]bool, refPrefix string) []duplicate {
	var out []duplicate
	for _, g := range groups {
		keep := g[0]
		for _, c := range g[1:] {
			switch {
			case (c.MBID != "") != (keep.MBID != ""):
				if c.MBID != "" {
					keep = c
				}
			case c.Songs != keep.Songs:
				if c.Songs > keep.Songs {
					keep = c
				}
			case c.ID < keep.ID:
				keep = c
			}
		}
		for _, c := range g {
			if c.ID != keep.ID && !undone[NamedRef{c.ID, keep.Name}] {
				out = append(out, duplicate{from: c.ID, to: keep.ID, name: c.Name, ref: refPrefix + keep.MBID})
			}
		}
	}
	return out
}

// duplicateArtists lists artists to merge into others.
func duplicateArtists(db *gorm.DB) ([]duplicate, error) {
	var artists []mergeCandidate
	err := db.Model(&Artist{}).Select("id, name, COALESCE(mb_artist_id, '') AS mb_id").Order("id").Scan(&artists).Error
	if err != nil {
		return nil, err
	}
	// the MusicBrainz id of each name, or "" if it's more than one artist's
	idOf := map[string]string{}
	byID := map[string][]mergeCandidate{}
	var order []string
	for _, a := range artists {
		if a.MBID == "" {
			continue
		}
		if byID[a.MBID] == nil {
			order = append(order, a.MBID)
		}
		byID[a.MBID] = append(byID[a.MBID], a)
		if key := spacingKey(a.Name); key != "" {
			if id, ok := idOf[key]; ok && id != a.MBID {
				idOf[key] = ""
			} else {
				idOf[key] = a.MBID
			}
		}
	}
	for _, a := range artists {
		if a.MBID == "" {
			if id := idOf[spacingKey(a.Name)]; id != "" {
				byID[id] = append(byID[id], a)
			}
		}
	}
	var groups [][]mergeCandidate
	var ids []int
	for _, id := range order {
		if g := byID[id]; len(g) > 1 {
			groups = append(groups, g)
			for _, a := range g {
				ids = append(ids, a.ID)
			}
		}
	}
	if len(groups) == 0 {
		return nil, nil
	}
	var counts []mergeCandidate
	err = db.Model(&Song{}).Select("artist_id AS id, COUNT(*) AS songs").Where("artist_id IN ?", ids).
		Group("artist_id").Scan(&counts).Error
	if err != nil {
		return nil, err
	}
	songs := map[int]int{}
	for _, c := range counts {
		songs[c.ID] = c.Songs
	}
	for _, g := range groups {
		for i := range g {
			g[i].Songs = songs[g[i].ID]
		}
	}
	undone, err := undoneNames(db, "artist")
	return planMerges(groups, undone, "artist/"), err
}

// duplicateAlbums lists albums to merge into others by the same artist.
func duplicateAlbums(db *gorm.DB) ([]duplicate, error) {
	var albums []mergeCandidate
	err := db.Model(&Album{}).
		Select(`albums.id, albums.name, albums.mb_release_group_id AS mb_id, albums.artist_id,
			(SELECT COUNT(*) FROM songs WHERE songs.album_id = albums.id) AS songs`).
		Joins(`JOIN (SELECT artist_id, mb_release_group_id FROM albums
			WHERE mb_release_group_id <> '' AND artist_id <> 0
			GROUP BY artist_id, mb_release_group_id HAVING COUNT(*) > 1) d
			ON d.artist_id = albums.artist_id AND d.mb_release_group_id = albums.mb_release_group_id`).
		Order("albums.artist_id, albums.mb_release_group_id, albums.id").Scan(&albums).Error
	if err != nil || len(albums) == 0 {
		return nil, err
	}
	var groups [][]mergeCandidate
	for i, a := range albums {
		if i == 0 || a.ArtistID != albums[i-1].ArtistID || a.MBID != albums[i-1].MBID {
			groups = append(groups, nil)
		}
		last := len(groups) - 1
		groups[last] = append(groups[last], a)
	}
	undone, err := undoneNames(db, "album")
	return planMerges(groups, undone, "release-group/"), err
}

// countDuplicates counts the artists and albums mergeDuplicates would merge
// now. Merging artists can bring more duplicate albums together.
func countDuplicates(db *gorm.DB) (int, error) {
	artists, err := duplicateArtists(db)
	if err != nil {
		return 0, err
	}
	albums, err := duplicateAlbums(db)
	return len(artists) + len(albums), err
}

// mergeDuplicates merges duplicate artists, then duplicate albums, logging
// each merge, and returns how many it made. It stops early, cleanly, when
// ctx is cancelled.
func mergeDuplicates(ctx context.Context, db *gorm.DB) (int, error) {
	merged := 0
	for _, step := range []struct {
		kind  string
		model any
		find  func(*gorm.DB) ([]duplicate, error)
		merge func(tx *gorm.DB, from, to int) error
	}{
		{"artist", &Artist{}, duplicateArtists, mergeArtist},
		{"album", &Album{}, duplicateAlbums, mergeAlbum},
	} {
		dups, err := step.find(db)
		if err != nil {
			return merged, err
		}
		for _, d := range dups {
			if ctx.Err() != nil {
				return merged, nil
			}
			err := db.Transaction(func(tx *gorm.DB) error {
				// either may have been renamed away since they were listed
				var n int64
				if err := tx.Model(step.model).Where("id IN ?", []int{d.from, d.to}).Count(&n).Error; err != nil {
					return err
				}
				if n != 2 {
					return ErrNotFound
				}
				if err := step.merge(tx, d.from, d.to); err != nil {
					return err
				}
				// artists aren't merged on account of any one album
				changes := &changeLog{tx: tx, source: sourceMusicBrainz, ref: d.ref}
				if step.kind == "album" {
					changes.albumID = d.to
				}
				return changes.add(step.kind, d.from, "merged_into", d.name, strconv.Itoa(d.to))
			})
			if errors.Is(err, ErrNotFound) {
				continue
			}
			if err != nil {
				return merged, err
			}
			log.Printf("merged duplicate %s %d (%q) into %d", step.kind, d.from, d.name, d.to)
			merged++
		}
	}
	return merged, nil
}
