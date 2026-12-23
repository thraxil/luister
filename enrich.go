package main

// Enrichment: matching albums to MusicBrainz releases and improving their
// metadata in the database (never in the files). Run with `luister -enrich`.
//
// An album is matched when the artist and album names agree (after
// cleanup) and most of its songs are found in the release's track list.
// Then it gets, applied automatically and recorded in metadata_changes so
// it can be reviewed and undone:
//   - the year of the release group's first release
//   - canonical album, artist and song names
//   - missing track numbers, and titles for songs that have none
// plus MusicBrainz ids for later steps (covers, merging duplicates). Songs
// on albums that don't match are then looked up one by one (enrich_songs.go),
// and songs still unmatched are identified by their audio (fingerprint.go).
// Albums get covers along the way (covers.go).
// Last, duplicate artists and albums are merged (merge.go).

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/signal"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
	"gorm.io/gorm"
)

// AlbumLookup records that an album was looked up, so enrichment can stop
// and resume. Albums with status "error" are tried again.
type AlbumLookup struct {
	AlbumID     int `gorm:"primaryKey;autoIncrement:false"`
	UpdatedAt   time.Time
	Status      string `gorm:"index"` // matched, no_match, skipped, error
	MBReleaseID string
	Note        string
}

const (
	lookupMatched = "matched"
	lookupNoMatch = "no_match"
	lookupSkipped = "skipped"
	lookupError   = "error"
)

// MetadataChange is one field changed automatically, with its old value.
type MetadataChange struct {
	ID        int64 `gorm:"primary_key"`
	CreatedAt time.Time
	// AlbumID is the album whose lookup made the change, for grouping, or 0
	// for merges of duplicate artists.
	AlbumID int `gorm:"index"`
	// Kind and ObjectID say what changed: an "album", "artist" or "song".
	Kind     string `gorm:"index:idx_metadata_changes_object"`
	ObjectID int    `gorm:"index:idx_metadata_changes_object"`
	// Field is "name", "title", "year", "track", "artist", "cover" (a
	// hakmes key), or "merged_into" when a
	// rename merged the object into another one, or it was a duplicate of
	// it (NewValue is the other one's id; OldValue is a duplicate's name).
	Field    string
	OldValue string
	NewValue string
	// Source is how the match was made (sourceMusicBrainz or sourceAcoustID),
	// or where a cover came from (sourceCoverArt or sourceFile). SourceRef is
	// the MusicBrainz record the new value came from, if any: a release id,
	// or something like "recording/" and its id.
	Source    string
	SourceRef string
	// UndoneAt is set when the change was undone. An undone change isn't
	// made again.
	UndoneAt *time.Time `gorm:"index"`
}

const (
	// sourceMusicBrainz is a match by names.
	sourceMusicBrainz = "musicbrainz"
	// sourceAcoustID is a match by audio fingerprint.
	sourceAcoustID = "acoustid"
)

// --- names -----------------------------------------------------------------

// foldAccents holds transformers that remove accents. A transformer can't be
// used by two goroutines at once, and the web app's requests compare names
// while a batch does.
var foldAccents = sync.Pool{New: func() any {
	return transform.Chain(norm.NFKD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
}}

// normKey reduces a name to what matters for comparing it: no case,
// accents, punctuation, spacing or leading "The". Letters from any script
// are kept.
func normKey(s string) string {
	fold := foldAccents.Get().(transform.Transformer)
	t, _, err := transform.String(fold, s)
	foldAccents.Put(fold)
	if err != nil {
		t = s
	}
	t = strings.ToLower(strings.TrimSpace(t))
	t = strings.ReplaceAll(t, "&", " and ")
	t = strings.TrimPrefix(t, "the ")
	var b strings.Builder
	for _, r := range t {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Notes that file-sharers and taggers add to album names, but that aren't
// part of the title as releases list it.
var albumNoteWords = `demo|promo|ep|e\.p\.|single|mcd|cds|lp|mlp|7"|7''|7inch|10"|12"|cassette|tape|split|` +
	`(?:cd|disc|disk)\s*\d*|expanded(?: edition)?|deluxe(?: edition)?|remaster(?:ed)?(?: \d{4})?|reissue|bonus tracks?`

var albumNotes = []*regexp.Regexp{
	// "Name (Demo)", "Name [EP]", "Name (Disc 2)", "Name (Remastered 2004)"
	regexp.MustCompile(`(?i)\s*[\(\[]\s*(?:` + albumNoteWords + `)\s*[\)\]]\s*$`),
	// "Name EP", "Name MCD", "Name 7\"", "Name - CD2"
	regexp.MustCompile(`(?i)\s*[-–]?\s+(?:` + albumNoteWords + `)\s*$`),
	// "2009 - Name"
	regexp.MustCompile(`^\s*(?:19|20)\d\d\s*[-–]\s+`),
}

// cleanAlbumName removes notes such as "(Demo)", "[EP]" or a leading year
// from an album name.
func cleanAlbumName(name string) string {
	for {
		before := name
		for _, re := range albumNotes {
			name = strings.TrimSpace(re.ReplaceAllString(name, ""))
		}
		if name == before || name == "" {
			if name == "" {
				return strings.TrimSpace(before)
			}
			return name
		}
	}
}

var parenthetical = regexp.MustCompile(`\s*[\(\[][^\)\]]*[\)\]]`)

// titleSimilarity scores how alike two song titles are, from 0 to 1.
func titleSimilarity(a, b string) float64 {
	ka, kb := normKey(a), normKey(b)
	if ka == "" || kb == "" {
		return 0
	}
	if ka == kb {
		return 1
	}
	best := 0.0
	// "C.F.T." against "C.F.T. (New Circuitry and Continued Evolution)"
	if pa, pb := normKey(parenthetical.ReplaceAllString(a, "")), normKey(parenthetical.ReplaceAllString(b, "")); pa != "" && pa == pb {
		best = 0.95
	}
	ra, rb := []rune(ka), []rune(kb)
	sim := 1 - float64(osaDistance(ra, rb))/float64(max(len(ra), len(rb)))
	return max(best, sim)
}

// osaDistance is the edit distance between a and b, counting a swap of two
// neighbouring letters as one edit ("SNGL" for "SGNL").
func osaDistance(a, b []rune) int {
	d := make([][]int, len(a)+1)
	for i := range d {
		d[i] = make([]int, len(b)+1)
		d[i][0] = i
	}
	for j := range d[0] {
		d[0][j] = j
	}
	for i := 1; i <= len(a); i++ {
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			d[i][j] = min(d[i-1][j]+1, d[i][j-1]+1, d[i-1][j-1]+cost)
			if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				d[i][j] = min(d[i][j], d[i-2][j-2]+1)
			}
		}
	}
	return d[len(a)][len(b)]
}

// --- matching --------------------------------------------------------------

// minTitleSimilarity is how alike a song's title and a track's must be to
// count as the same song.
const minTitleSimilarity = 0.8

// minSongsMatched is the share of an album's titled songs that must be
// found in a release's track list for the album to match it.
const minSongsMatched = 0.8

type trackMatch struct {
	SongID      int
	Title       string
	Position    int
	RecordingID string
	// ByPosition is set for songs with no title, matched by track number.
	ByPosition bool
}

type releaseMatch struct {
	Release mbRelease
	Tracks  []trackMatch
	// Titled is how many of the album's songs have a title to match.
	Titled int
}

// matchedByTitle counts the songs matched by their titles.
func (m releaseMatch) matchedByTitle() int {
	n := 0
	for _, t := range m.Tracks {
		if !t.ByPosition {
			n++
		}
	}
	return n
}

// good says whether enough of the album's songs were found in the release.
func (m releaseMatch) good() bool {
	if m.Titled == 0 {
		return len(m.Tracks) > 0
	}
	n := m.matchedByTitle()
	return n > 0 && float64(n) >= minSongsMatched*float64(m.Titled)
}

// matchTracks pairs an album's songs with a release's tracks, each track
// with at most one song, most alike titles first. Songs with no title are
// matched by track number when the release has a single medium.
func matchTracks(songs []Song, rel mbRelease) releaseMatch {
	type track struct {
		title, recording string
		position         int
	}
	var tracks []track
	for _, m := range rel.Media {
		for _, t := range m.Tracks {
			tracks = append(tracks, track{t.Title, t.Recording.ID, t.Position})
		}
	}
	type pair struct {
		song, track int
		score       float64
	}
	var pairs []pair
	result := releaseMatch{Release: rel}
	for i, s := range songs {
		if strings.TrimSpace(s.Title) == "" {
			continue
		}
		result.Titled++
		for j, t := range tracks {
			if score := titleSimilarity(s.Title, t.title); score >= minTitleSimilarity {
				pairs = append(pairs, pair{i, j, score})
			}
		}
	}
	slices.SortStableFunc(pairs, func(a, b pair) int {
		switch {
		case a.score > b.score:
			return -1
		case a.score < b.score:
			return 1
		}
		return 0
	})
	songDone := map[int]bool{}
	trackDone := map[int]bool{}
	for _, p := range pairs {
		if songDone[p.song] || trackDone[p.track] {
			continue
		}
		songDone[p.song], trackDone[p.track] = true, true
		t := tracks[p.track]
		result.Tracks = append(result.Tracks, trackMatch{
			SongID: songs[p.song].ID, Title: t.title, Position: t.position, RecordingID: t.recording,
		})
	}
	if len(rel.Media) == 1 {
		for i, s := range songs {
			if strings.TrimSpace(s.Title) != "" || s.Track < 1 {
				continue
			}
			for j, t := range tracks {
				if t.position == s.Track && !trackDone[j] {
					trackDone[j], songDone[i] = true, true
					result.Tracks = append(result.Tracks, trackMatch{
						SongID: s.ID, Title: t.title, Position: t.position, RecordingID: t.recording, ByPosition: true,
					})
					break
				}
			}
		}
	}
	return result
}

// namesMatch says whether a release is by the artist and of the album.
func namesMatch(artist, album string, rel mbRelease) bool {
	if !artistMatches(artist, rel.ArtistCredit) {
		return false
	}
	albumKey := normKey(cleanAlbumName(album))
	return albumKey != "" &&
		(albumKey == normKey(cleanAlbumName(rel.Title)) || albumKey == normKey(cleanAlbumName(rel.ReleaseGroup.Title)))
}

// artistMatches says whether an artist credit is our artist: as it's
// written, or its one artist's name.
func artistMatches(artist string, credits []mbArtistCredit) bool {
	key := normKey(artist)
	return key != "" && (key == normKey(mbCreditName(credits)) || (len(credits) == 1 && normKey(credits[0].Artist.Name) == key))
}

// skipNames are artist and album names too vague to look up.
var skipNames = regexp.MustCompile(`(?i)^\s*\[?\s*(unknown|untitled|various|va|various artists|unknown artist|unknown album|no album)\s*\]?\s*$`)

// maxCandidates is how many search results are looked up in full.
const maxCandidates = 3

// findRelease searches MusicBrainz for an album and returns the best
// release whose names and tracks match, or ok=false.
func findRelease(ctx context.Context, mb *MusicBrainz, artist, album string, songs []Song) (releaseMatch, bool, error) {
	results, err := mb.SearchReleases(ctx, artist, cleanAlbumName(album), 10)
	if err != nil {
		return releaseMatch{}, false, err
	}
	var candidates []mbRelease
	for _, r := range results {
		if namesMatch(artist, album, r) {
			candidates = append(candidates, r)
		}
	}
	// releases with room for all our songs first, then by score
	slices.SortStableFunc(candidates, func(a, b mbRelease) int {
		fitA, fitB := a.TrackCount >= len(songs), b.TrackCount >= len(songs)
		if fitA != fitB {
			if fitA {
				return -1
			}
			return 1
		}
		return b.Score - a.Score
	})
	var best releaseMatch
	found := false
	for _, c := range candidates[:min(len(candidates), maxCandidates)] {
		rel, err := mb.Release(ctx, c.ID)
		if err != nil {
			return releaseMatch{}, false, err
		}
		m := matchTracks(songs, rel)
		if m.good() && (!found || len(m.Tracks) > len(best.Tracks)) {
			best, found = m, true
		}
		if found && m.matchedByTitle() == m.Titled {
			break
		}
	}
	return best, found, nil
}

// --- applying ----------------------------------------------------------------

// releaseYear is the year of a MusicBrainz date ("2000-07-19", "1988"), or "".
func releaseYear(date string) string {
	if len(date) < 4 {
		return ""
	}
	if y, err := strconv.Atoi(date[:4]); err != nil || y < 1000 {
		return ""
	}
	return date[:4]
}

func yearMissing(y string) bool { return y == "" || y == "0" }

// betterYear says whether a release group's first-release year should
// replace a year we have. It fills in missing years and moves them earlier,
// never later: a later "first release" means MusicBrainz only has a reissue.
func betterYear(ours, theirs string) bool {
	if theirs == "" || theirs == ours {
		return false
	}
	return yearMissing(ours) || theirs < ours
}

// placeholderTitle matches MusicBrainz's stand-ins for a missing title,
// such as "[untitled]" and "[unknown]".
var placeholderTitle = regexp.MustCompile(`^\[[^\]]*\]$`)

// betterTitle says whether a matched track's title should replace a song's.
// It keeps ours when it says more: "Desert of Ice (live)" against MusicBrainz's
// "Desert of Ice", or "Glacial Darkness (Astrofaes Cover)".
func betterTitle(ours, theirs string) bool {
	if theirs == ours || placeholderTitle.MatchString(strings.TrimSpace(theirs)) {
		return false
	}
	if strings.TrimSpace(ours) == "" {
		return true
	}
	oursBare := normKey(parenthetical.ReplaceAllString(ours, ""))
	return !(normKey(ours) != oursBare && oursBare == normKey(theirs))
}

type changeLog struct {
	tx      *gorm.DB
	albumID int
	source  string
	ref     string
	count   int
	// err is the first error from rejected, which can't return one
	err error
}

// rejected says whether this change was made before and undone, in which
// case it isn't made again.
func (c *changeLog) rejected(kind string, id int, field, newValue string) bool {
	var n int64
	err := c.tx.Model(&MetadataChange{}).
		Where("kind = ? AND object_id = ? AND field = ? AND new_value = ? AND undone_at IS NOT NULL", kind, id, field, newValue).
		Count(&n).Error
	if err != nil && c.err == nil {
		c.err = err
	}
	return n > 0 || err != nil
}

func (c *changeLog) add(kind string, id int, field, oldValue, newValue string) error {
	c.count++
	return c.tx.Create(&MetadataChange{
		AlbumID: c.albumID, Kind: kind, ObjectID: id, Field: field,
		OldValue: oldValue, NewValue: newValue, Source: c.source, SourceRef: c.ref,
	}).Error
}

// applyMatch writes what a matched release says about an album, its songs
// and its artist, logging every change. It returns how many fields changed.
func applyMatch(db *gorm.DB, album Album, songs []Song, m releaseMatch) (int, error) {
	rel := m.Release
	changes := 0
	err := db.Transaction(func(tx *gorm.DB) error {
		log := &changeLog{tx: tx, albumID: album.ID, source: sourceMusicBrainz, ref: rel.ID}
		err := tx.Model(&Album{}).Where("id = ?", album.ID).Updates(map[string]any{
			"mb_release_group_id": rel.ReleaseGroup.ID, "mb_release_id": rel.ID,
		}).Error
		if err != nil {
			return err
		}

		// the year of the first release, on the album and on its songs
		// that had no year or the album's old one
		if y := releaseYear(rel.ReleaseGroup.FirstReleaseDate); betterYear(album.Year.Year, y) && !log.rejected("album", album.ID, "year", y) {
			var year Year
			if err := tx.Where(Year{Year: y}).FirstOrCreate(&year).Error; err != nil {
				return err
			}
			if err := tx.Model(&Album{}).Where("id = ?", album.ID).Update("year_id", year.ID).Error; err != nil {
				return err
			}
			if err := log.add("album", album.ID, "year", album.Year.Year, y); err != nil {
				return err
			}
			for _, s := range songs {
				if s.YearID == year.ID || !(yearMissing(s.Year.Year) || s.YearID == album.YearID) || log.rejected("song", s.ID, "year", y) {
					continue
				}
				if err := tx.Model(&Song{}).Where("id = ?", s.ID).Update("year_id", year.ID).Error; err != nil {
					return err
				}
				if err := log.add("song", s.ID, "year", s.Year.Year, y); err != nil {
					return err
				}
			}
		}

		// song titles, track numbers and recording ids
		byID := map[int]Song{}
		for _, s := range songs {
			byID[s.ID] = s
		}
		for _, t := range m.Tracks {
			s := byID[t.SongID]
			updates := map[string]any{"mb_recording_id": t.RecordingID}
			if betterTitle(s.Title, t.Title) && !log.rejected("song", s.ID, "title", t.Title) {
				updates["title"] = t.Title
				if err := log.add("song", s.ID, "title", s.Title, t.Title); err != nil {
					return err
				}
			}
			// track numbers restart on each disc, so only fill them in, or
			// fix them on single-disc releases
			if t.Position != s.Track && (s.Track == 0 || len(rel.Media) == 1) &&
				!log.rejected("song", s.ID, "track", strconv.Itoa(t.Position)) {
				updates["track"] = t.Position
				if err := log.add("song", s.ID, "track", strconv.Itoa(s.Track), strconv.Itoa(t.Position)); err != nil {
					return err
				}
			}
			if err := tx.Model(&Song{}).Where("id = ?", s.ID).Updates(updates).Error; err != nil {
				return err
			}
		}

		// the album's name as the release group has it; renaming merges it
		// into the artist's album of that name, if there is one
		if name := canonicalAlbumName(album.Name, rel); name != album.Name && !log.rejected("album", album.ID, "name", name) {
			renamed, err := album.UpdateName(tx, name)
			if err != nil {
				return err
			}
			if err := log.add("album", album.ID, "name", album.Name, name); err != nil {
				return err
			}
			if renamed.ID != album.ID {
				if err := log.add("album", album.ID, "merged_into", "", strconv.Itoa(renamed.ID)); err != nil {
					return err
				}
			}
		}

		if err := applyArtist(tx, log, album.ArtistID, rel.ArtistCredit); err != nil {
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

// canonicalAlbumName is the release group's title, or the release's, if
// it's the same album name; otherwise the name is kept.
func canonicalAlbumName(name string, rel mbRelease) string {
	key := normKey(cleanAlbumName(name))
	for _, t := range []string{rel.ReleaseGroup.Title, rel.Title} {
		if t != "" && normKey(cleanAlbumName(t)) == key {
			return t
		}
	}
	return name
}

// applyArtist sets the artist's MusicBrainz id and canonical name, when a
// release or recording is credited to that one artist.
func applyArtist(tx *gorm.DB, log *changeLog, artistID int, credits []mbArtistCredit) error {
	if len(credits) != 1 {
		return nil
	}
	credit := credits[0].Artist
	var artist Artist
	if err := tx.First(&artist, artistID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}
	if normKey(artist.Name) != normKey(credit.Name) {
		return nil
	}
	if err := tx.Model(&Artist{}).Where("id = ?", artist.ID).Update("mb_artist_id", credit.ID).Error; err != nil {
		return err
	}
	if credit.Name == artist.Name || log.rejected("artist", artist.ID, "name", credit.Name) {
		return nil
	}
	renamed, err := artist.UpdateName(tx, credit.Name)
	if err != nil {
		return err
	}
	if err := log.add("artist", artist.ID, "name", artist.Name, credit.Name); err != nil {
		return err
	}
	if renamed.ID != artist.ID {
		return log.add("artist", artist.ID, "merged_into", "", strconv.Itoa(renamed.ID))
	}
	return nil
}

// String sums a run up.
func (s enrichStats) String() string {
	return fmt.Sprintf("looked up %d albums: %d matched, %d not found, %d skipped; %d songs on their own: %d matched; %d songs by audio: %d matched; %d covers looked for: %d found; %d duplicates merged; %d errors; %d changes",
		s.Albums, s.Matched, s.NoMatch, s.Skipped, s.Songs, s.SongsMatched, s.Fingerprints, s.FingerprintsMatched, s.Covers, s.CoversFound, s.Merged, s.Errors, s.Changes)
}

// --- running -----------------------------------------------------------------

// enrichAlbum looks one album up and applies the match, returning the
// lookup to record.
func enrichAlbum(ctx context.Context, db *gorm.DB, mb *MusicBrainz, albumID int) (AlbumLookup, int, error) {
	lookup := AlbumLookup{AlbumID: albumID}
	var album Album
	if err := db.Preload("Year").Preload("Artist").First(&album, albumID).Error; err != nil {
		return lookup, 0, err
	}
	if album.Artist.ID == 0 || strings.TrimSpace(album.Name) == "" || strings.TrimSpace(album.Artist.Name) == "" ||
		skipNames.MatchString(album.Name) || skipNames.MatchString(album.Artist.Name) {
		lookup.Status, lookup.Note = lookupSkipped, "no usable artist or album name"
		return lookup, 0, nil
	}
	var songs []Song
	if err := db.Preload("Year").Where("album_id = ?", albumID).Order("track, id").Find(&songs).Error; err != nil {
		return lookup, 0, err
	}
	m, ok, err := findRelease(ctx, mb, album.Artist.Name, album.Name, songs)
	if err != nil {
		return lookup, 0, err
	}
	if !ok {
		lookup.Status = lookupNoMatch
		return lookup, 0, nil
	}
	changes, err := applyMatch(db, album, songs, m)
	if err != nil {
		return lookup, 0, err
	}
	lookup.Status, lookup.MBReleaseID = lookupMatched, m.Release.ID
	lookup.Note = fmt.Sprintf("%d of %d songs matched", len(m.Tracks), len(songs))
	return lookup, changes, nil
}

// albumsToEnrich lists albums with songs that haven't been looked up, or
// whose lookup failed, oldest first.
func albumsToEnrich(db *gorm.DB, limit int) ([]int, error) {
	q := db.Model(&Album{}).
		Joins("LEFT JOIN album_lookups ON album_lookups.album_id = albums.id").
		Where("album_lookups.album_id IS NULL OR album_lookups.status = ?", lookupError).
		Where("EXISTS (SELECT 1 FROM songs WHERE songs.album_id = albums.id)").
		Order("albums.id")
	if limit > 0 {
		q = q.Limit(limit)
	}
	var ids []int
	err := q.Pluck("albums.id", &ids).Error
	return ids, err
}

type enrichStats struct {
	// Albums looked up, and how that went (Errors counts songs too).
	Albums, Matched, NoMatch, Skipped, Errors, Changes int
	// Songs looked up on their own, and how many matched.
	Songs, SongsMatched int
	// Songs identified by their audio, or not, and how many matched.
	Fingerprints, FingerprintsMatched int
	// Merged is how many duplicate artists and albums were merged at the
	// end (counted in Changes too).
	Merged int
	// Covers is how many albums' covers were looked for, and CoversFound how
	// many were added (counted in Changes too).
	Covers, CoversFound int
}

func (s *enrichStats) countAlbum(status string, changes int) {
	s.Albums++
	s.Changes += changes
	switch status {
	case lookupMatched:
		s.Matched++
	case lookupNoMatch:
		s.NoMatch++
	case lookupSkipped:
		s.Skipped++
	case lookupError:
		s.Errors++
	}
}

func (s *enrichStats) countSong(status string, changes int) {
	s.Songs++
	s.Changes += changes
	switch status {
	case lookupMatched:
		s.SongsMatched++
	case lookupError:
		s.Errors++
	}
}

func (s *enrichStats) countCover(status string, changes int) {
	s.Covers++
	s.Changes += changes
	switch status {
	case lookupMatched:
		s.CoversFound++
	case lookupError:
		s.Errors++
	}
}

func (s *enrichStats) countFingerprint(status string, changes int) {
	s.Fingerprints++
	s.Changes += changes
	switch status {
	case lookupMatched:
		s.FingerprintsMatched++
	case lookupError:
		s.Errors++
	}
}

// enrichSources is what enrichment looks things up with.
type enrichSources struct {
	mb *MusicBrainz
	// fp is nil if songs aren't identified by their audio.
	fp *Fingerprinter
	// covers is nil if covers aren't looked for.
	covers *CoverFinder
}

// enrich looks for covers for albums already looked up, then looks up albums
// that haven't been, each with its cover, then tries covers that failed
// again, then looks up songs on albums that didn't match, then the audio of
// songs still unmatched (at most limit in all, if it's above 0; an album and
// its cover are one). Then it merges duplicates, however many there are. It
// stops early, cleanly, when ctx is cancelled; running it again carries on.
func enrich(ctx context.Context, db *gorm.DB, src enrichSources, limit int, logf func(string, ...any)) (enrichStats, error) {
	return enrichBatch(ctx, db, src, limit, func(p enrichProgress) {
		logf("%d/%d %s %d: %s %s (%d changes)", p.Done, p.Total, p.Kind, p.ID, p.Status, p.Note, p.Changes)
	})
}

// enrichProgress is reported after each album or song of a batch.
type enrichProgress struct {
	// Done and Total count albums, covers, songs and fingerprints. Total grows when
	// the batch moves on to the next kind, once it knows what didn't match.
	Done, Total int
	Stats       enrichStats
	// What was just looked up ("album", "cover", "song" or "fingerprint"), how it
	// went, and how many changes it made.
	Kind         string
	ID           int
	Status, Note string
	Changes      int
}

// enrichPhase is one kind of lookup in a batch.
type enrichPhase struct {
	kind string
	list func(limit int) ([]int, error)
	// lookUp looks one up and records how it went. Its error is only for
	// something gone, or a failure that should stop the batch.
	lookUp func(id int) (status, note string, changes int, err error)
	count  func(status string, changes int)
}

// enrichBatch is enrich, calling progress after each lookup.
func enrichBatch(ctx context.Context, db *gorm.DB, src enrichSources, limit int, progress func(enrichProgress)) (enrichStats, error) {
	var stats enrichStats
	mb, fp := src.mb, src.fp
	coverPhase := func(failed bool) enrichPhase {
		return enrichPhase{
			kind: "cover",
			list: func(limit int) ([]int, error) { return albumsToCover(db, failed, limit) },
			lookUp: func(id int) (string, string, int, error) {
				l, changes, err := lookUpCover(ctx, db, src.covers, id)
				return l.Status, l.Note, changes, err
			},
			count: stats.countCover,
		}
	}
	var phases []enrichPhase
	if src.covers != nil {
		phases = append(phases, coverPhase(false))
	}
	phases = append(phases, enrichPhase{
		kind: "album",
		list: func(limit int) ([]int, error) { return albumsToEnrich(db, limit) },
		lookUp: func(id int) (string, string, int, error) {
			l, changes, err := lookUpAlbum(ctx, db, mb, id)
			if err != nil || l.Status == lookupError || src.covers == nil {
				return l.Status, l.Note, changes, err
			}
			cover, added, looked, err := lookUpMissingCover(ctx, db, src.covers, id)
			if looked {
				stats.countCover(cover.Status, added)
			}
			if errors.Is(err, gorm.ErrRecordNotFound) {
				err = nil // the album itself was looked up
			}
			return l.Status, l.Note, changes, err
		},
		count: stats.countAlbum,
	})
	if src.covers != nil {
		// after the albums, so that covers that keep failing don't use up
		// every batch
		phases = append(phases, coverPhase(true))
	}
	phases = append(phases, enrichPhase{
		kind: "song",
		list: func(limit int) ([]int, error) { return songsToEnrich(db, limit) },
		lookUp: func(id int) (string, string, int, error) {
			l, changes, err := lookUpSong(ctx, db, mb, id)
			return l.Status, l.Note, changes, err
		},
		count: stats.countSong,
	})
	if fp != nil {
		phases = append(phases, enrichPhase{
			kind: "fingerprint",
			list: func(limit int) ([]int, error) { return songsToFingerprint(db, limit) },
			lookUp: func(id int) (string, string, int, error) {
				l, changes, err := lookUpFingerprint(ctx, db, mb, fp, id)
				return l.Status, l.Note, changes, err
			},
			count: stats.countFingerprint,
		})
	}

	done, total := 0, 0
	for _, phase := range phases {
		left := 0
		if limit > 0 {
			if left = limit - done; left <= 0 {
				break
			}
		}
		ids, err := phase.list(left)
		if err != nil {
			return stats, err
		}
		total += len(ids)
		for _, id := range ids {
			if ctx.Err() != nil {
				return stats, nil
			}
			status, note, changes, err := phase.lookUp(id)
			switch {
			case errors.Is(err, gorm.ErrRecordNotFound):
				total--
				continue // merged into another album earlier in this run
			case ctx.Err() != nil:
				return stats, nil
			case err != nil:
				return stats, err
			}
			done++
			phase.count(status, changes)
			progress(enrichProgress{Done: done, Total: total, Stats: stats, Kind: phase.kind, ID: id,
				Status: status, Note: note, Changes: changes})
		}
	}
	if ctx.Err() != nil {
		return stats, nil
	}
	merged, err := mergeDuplicates(ctx, db)
	stats.Merged = merged
	stats.Changes += merged
	return stats, err
}

// lookUpAlbum looks one album up, applies a match and records the lookup,
// whether or not it was looked up before. A failed lookup is recorded as
// an error, to be tried again; the error returned is only for a missing
// album or a database failure.
func lookUpAlbum(ctx context.Context, db *gorm.DB, mb *MusicBrainz, id int) (AlbumLookup, int, error) {
	lookup, changes, err := enrichAlbum(ctx, db, mb, id)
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

// runEnrich is `luister -enrich`. MusicBrainz asks clients to identify
// themselves with a way to contact whoever runs them, which comes from
// LUISTER_MB_CONTACT (an email address or URL). Ctrl-C stops it cleanly.
func runEnrich(db *gorm.DB, limit int) {
	contact := strings.TrimSpace(os.Getenv("LUISTER_MB_CONTACT"))
	if contact == "" {
		log.Fatal("-enrich needs LUISTER_MB_CONTACT: an email address or URL MusicBrainz can use to contact you")
	}
	fp, reason := newFingerprinterFromEnv()
	if fp == nil {
		log.Printf("not identifying songs by their audio: %s", reason)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	release, err := acquireEnrichLock(ctx, db)
	if err != nil {
		log.Fatalf("can't start: %v (from the web app, or another -enrich)", err)
	}
	defer release()
	stats, err := enrich(ctx, db, enrichSources{NewMusicBrainz(contact), fp, NewCoverFinder(contact)}, limit, log.Printf)
	log.Print(stats)
	if err != nil {
		log.Fatal(err)
	}
}
