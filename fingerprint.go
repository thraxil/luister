package main

// Identifying songs by their audio, for songs that matching by name
// (enrich.go, enrich_songs.go) couldn't place, such as demos with bad tags.
// The song's file is downloaded from hakmes, fingerprinted with
// chromaprint's fpcalc and looked up on AcoustID, which answers with
// MusicBrainz recordings. A song that's identified is changed like one
// matched by name, and also moved to the recording's artist if its own is
// wrong.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"
)

// FingerprintLookup records that a song's audio was looked up, so enrichment
// can stop and resume. Songs with status "error" are tried again.
type FingerprintLookup struct {
	SongID        int `gorm:"primaryKey;autoIncrement:false"`
	UpdatedAt     time.Time
	Status        string `gorm:"index"` // matched, no_match, skipped, error
	MBRecordingID string
	Note          string
}

// audioFingerprint is what fpcalc says about a file.
type audioFingerprint struct {
	// Duration of the whole file, in seconds.
	Duration    float64 `json:"duration"`
	Fingerprint string  `json:"fingerprint"`
}

// Fingerprinter identifies songs by their audio.
type Fingerprinter struct {
	AcoustID *AcoustID
	// Client downloads files from hakmes.
	Client *http.Client
	// Calc fingerprints the audio file at path. It returns errBadAudio if
	// the file can't be decoded.
	Calc func(ctx context.Context, path string) (audioFingerprint, error)
}

// newFingerprinterFromEnv returns nil, and the reason, if anything needed to
// identify songs by their audio is missing.
func newFingerprinterFromEnv() (*Fingerprinter, string) {
	appKey := strings.TrimSpace(os.Getenv("LUISTER_ACOUSTID_KEY"))
	userKey := strings.TrimSpace(os.Getenv("LUISTER_ACOUSTID_USER_KEY"))
	if appKey == "" || userKey == "" {
		return nil, "LUISTER_ACOUSTID_KEY and LUISTER_ACOUSTID_USER_KEY need to be set, to an application's and a user's API key from acoustid.org."
	}
	fpcalc, err := exec.LookPath("fpcalc")
	if err != nil {
		return nil, "Chromaprint's fpcalc needs to be installed."
	}
	return &Fingerprinter{
		AcoustID: NewAcoustID(appKey, userKey),
		Client:   &http.Client{Timeout: 5 * time.Minute},
		Calc:     fpcalcRunner(fpcalc),
	}, ""
}

// errBadAudio is when a song's file is missing or can't be fingerprinted,
// which trying again won't change.
var errBadAudio = errors.New("no usable audio")

// fpcalcRunner fingerprints files with the fpcalc program.
func fpcalcRunner(program string) func(context.Context, string) (audioFingerprint, error) {
	return func(ctx context.Context, path string) (audioFingerprint, error) {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		var fp audioFingerprint
		var stderr strings.Builder
		cmd := exec.CommandContext(ctx, program, "-json", path)
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if ctx.Err() != nil {
			return fp, fmt.Errorf("fpcalc: %w", ctx.Err())
		}
		var exit *exec.ExitError
		if err != nil && !errors.As(err, &exit) {
			return fp, err
		}
		// it exits with an error after decoding a damaged file as far as it
		// can, but a fingerprint of that much is still good
		if json.Unmarshal(out, &fp) == nil && fp.Fingerprint != "" && fp.Duration >= 1 {
			return fp, nil
		}
		return audioFingerprint{}, fmt.Errorf("%w: %s", errBadAudio, strings.TrimSpace(stderr.String()))
	}
}

// fingerprint downloads a file and fingerprints it.
func (f *Fingerprinter) fingerprint(ctx context.Context, file File) (audioFingerprint, error) {
	var none audioFingerprint
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, file.HakmesURL(), nil)
	if err != nil {
		return none, err
	}
	resp, err := f.Client.Do(req)
	if err != nil {
		return none, err
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return none, fmt.Errorf("%w: the file isn't in hakmes", errBadAudio)
	default:
		return none, fmt.Errorf("hakmes: %s", resp.Status)
	}
	tmp, err := os.CreateTemp("", "luister-audio-*")
	if err != nil {
		return none, err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, err = io.Copy(tmp, resp.Body)
	if err := errors.Join(err, tmp.Close()); err != nil {
		return none, err
	}
	return f.Calc(ctx, tmp.Name())
}

// --- choosing a recording ----------------------------------------------------

const (
	// minFingerprintScore is how alike fingerprints must be to be the same
	// recording.
	minFingerprintScore = 0.9
	// minSourceShare is the share of submissions that must agree on the
	// song, when our tags don't settle it. Popular audio has a few stray
	// links to other songs.
	minSourceShare = 0.8
	// minSourcesToOverrule is how many submissions it takes to believe
	// AcoustID when both our artist and title say otherwise.
	minSourcesToOverrule = 2
)

// identifiedRecording picks the recording a song is from AcoustID's results:
// one that agrees with its artist and title if there is one, otherwise the
// song nearly all submissions say it is. If there's none, note says why.
func identifiedRecording(artist, title string, results []acoustIDResult) (rec acoustIDRecording, note string, ok bool) {
	var recs []acoustIDRecording
	// a recording can be in several clusters, so add up its submissions
	index := map[string]int{}
	for _, res := range results {
		if res.Score < minFingerprintScore {
			continue
		}
		for _, r := range res.Recordings {
			if normKey(r.Title) == "" || placeholderTitle.MatchString(strings.TrimSpace(r.Title)) ||
				normKey(mbCreditName(r.credits())) == "" {
				continue
			}
			r.Sources = max(r.Sources, 1)
			if i, ok := index[r.ID]; ok {
				recs[i].Sources += r.Sources
				continue
			}
			index[r.ID] = len(recs)
			recs = append(recs, r)
		}
	}
	if len(recs) == 0 {
		return rec, "", false
	}
	// the most submitted first, so it's picked among equals
	slices.SortStableFunc(recs, func(a, b acoustIDRecording) int { return b.Sources - a.Sources })

	best := 0.0
	for _, r := range recs {
		if s := songTitleSimilarity(title, r.Title); s >= minSongTitleSimilarity && s > best && artistMatches(artist, r.credits()) {
			rec, best = r, s
		}
	}
	if best > 0 {
		return rec, "", true
	}

	// the same song can be several recordings
	song := func(r acoustIDRecording) string {
		return normKey(mbCreditName(r.credits())) + "\x00" + normKey(r.Title)
	}
	sources, total := map[string]int{}, 0
	for _, r := range recs {
		sources[song(r)] += r.Sources
		total += r.Sources
	}
	rec = recs[0]
	for _, r := range recs {
		if sources[song(r)] > sources[song(rec)] {
			rec = r
		}
	}
	n := sources[song(rec)]
	if float64(n) < minSourceShare*float64(total) {
		return rec, "the audio is linked to several different songs", false
	}
	if n < minSourcesToOverrule && !vagueName(artist) && !vagueName(title) &&
		!creditIncludes(artist, rec.credits()) && titleSimilarity(title, rec.Title) < minTitleSimilarity {
		return rec, fmt.Sprintf("only one submission says it's %q by %s", rec.Title, mbCreditName(rec.credits())), false
	}
	return rec, "", true
}

// vagueName says whether an artist's name or a title says nothing.
func vagueName(s string) bool { return normKey(s) == "" || skipNames.MatchString(s) }

var featuring = regexp.MustCompile(`(?i)\s+[\(\[]?(?:feat|ft|featuring)\b.*$`)

// creditIncludes says whether our artist is an artist credit, or one of the
// artists in it, or the credit with guests added.
func creditIncludes(artist string, credits []mbArtistCredit) bool {
	if artistMatches(artist, credits) {
		return true
	}
	key := normKey(featuring.ReplaceAllString(artist, ""))
	if key == "" {
		return false
	}
	for _, c := range credits {
		if key == normKey(c.Name) || key == normKey(c.Artist.Name) {
			return true
		}
	}
	return false
}

// --- applying ----------------------------------------------------------------

// betterArtist finds, or makes, the artist a song should be moved to, and
// logs the change. The artist has no id if the song's own artist is right.
func betterArtist(tx *gorm.DB, log *changeLog, song Song, credits []mbArtistCredit) (Artist, error) {
	var none, artist Artist
	name := strings.TrimSpace(mbCreditName(credits))
	if vagueName(name) || creditIncludes(song.Artist.Name, credits) {
		return none, nil
	}
	mbID := ""
	if len(credits) == 1 {
		mbID = credits[0].Artist.ID
	}
	if mbID != "" {
		if err := tx.Where("mb_artist_id = ?", mbID).Order("id").Limit(1).Find(&artist).Error; err != nil {
			return none, err
		}
	}
	for _, match := range []string{"name = ?", "LOWER(name) = LOWER(?)"} {
		if artist.ID != 0 {
			break
		}
		if err := tx.Where(match, name).Order("id").Limit(1).Find(&artist).Error; err != nil {
			return none, err
		}
	}
	if artist.ID == song.ArtistID && artist.ID != 0 {
		return none, nil
	}
	if artist.ID != 0 {
		name = artist.Name
	}
	if log.rejected("song", song.ID, "artist", name) {
		return none, nil
	}
	if artist.ID == 0 {
		artist = Artist{Name: name, MBArtistID: mbID}
		if err := tx.Create(&artist).Error; err != nil {
			return none, err
		}
	}
	return artist, log.add("song", song.ID, "artist", song.Artist.Name, name)
}

// --- running -----------------------------------------------------------------

// fingerprintSong looks one song's audio up and applies the match, returning
// the lookup to record.
func fingerprintSong(ctx context.Context, db *gorm.DB, mb *MusicBrainz, fp *Fingerprinter, songID int) (FingerprintLookup, int, error) {
	lookup := FingerprintLookup{SongID: songID}
	var song Song
	err := db.Preload("Year").Preload("Artist").
		Preload("Files", func(db *gorm.DB) *gorm.DB { return db.Where("hash <> ''").Order("id") }).
		First(&song, songID).Error
	if err != nil {
		return lookup, 0, err
	}
	if len(song.Files) == 0 {
		lookup.Status, lookup.Note = lookupSkipped, "no file"
		return lookup, 0, nil
	}
	var results []acoustIDResult
	audio, err := fp.fingerprint(ctx, song.Files[0])
	if err == nil {
		results, err = fp.AcoustID.Lookup(ctx, audio)
	}
	if errors.Is(err, errBadAudio) || errors.Is(err, errBadFingerprint) {
		lookup.Status, lookup.Note = lookupSkipped, err.Error()
		return lookup, 0, nil
	}
	if err != nil {
		return lookup, 0, err
	}
	found, note, ok := identifiedRecording(song.Artist.Name, song.Title, results)
	if !ok {
		lookup.Status, lookup.Note = lookupNoMatch, note
		return lookup, 0, nil
	}
	// MusicBrainz has the year, and the names as they are now
	rec, err := mb.Recording(ctx, found.ID)
	if errors.Is(err, ErrNotFound) {
		lookup.Status, lookup.Note = lookupNoMatch, "its recording is no longer in MusicBrainz"
		return lookup, 0, nil
	}
	if err != nil {
		return lookup, 0, err
	}
	changes, err := applySongMatch(db, song, rec, sourceAcoustID)
	if err != nil {
		return lookup, 0, err
	}
	lookup.Status, lookup.MBRecordingID = lookupMatched, rec.ID
	return lookup, changes, nil
}

// lookUpFingerprint looks one song's audio up, applies a match and records
// the lookup. A failed lookup is recorded as an error, to be tried again;
// the error returned is only for a missing song, a database failure, or
// AcoustID refusing our API keys.
func lookUpFingerprint(ctx context.Context, db *gorm.DB, mb *MusicBrainz, fp *Fingerprinter, id int) (FingerprintLookup, int, error) {
	lookup, changes, err := fingerprintSong(ctx, db, mb, fp, id)
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound), errors.Is(err, errAcoustIDRefused):
		return lookup, 0, err
	case ctx.Err() != nil:
		return lookup, 0, ctx.Err()
	case err != nil:
		lookup.Status, lookup.Note = lookupError, err.Error()
	}
	return lookup, changes, db.Save(&lookup).Error
}

// unidentifiedSongs starts a query for songs with a file and no recording.
// Unlike unmatchedSongs, they needn't have a title.
func unidentifiedSongs(db *gorm.DB) *gorm.DB {
	return db.Model(&Song{}).
		Where("(songs.mb_recording_id IS NULL OR songs.mb_recording_id = '')").
		Where("EXISTS (SELECT 1 FROM files WHERE files.song_id = songs.id AND files.hash <> '')")
}

// songsToFingerprint lists songs whose audio to look up: those that matching
// by name is done with and didn't place, whose audio hasn't been looked up
// (or failed), oldest first. Songs on a matched album aren't looked up by
// name on their own, nor are songs with no title.
func songsToFingerprint(db *gorm.DB, limit int) ([]int, error) {
	q := unidentifiedSongs(db).
		Joins("JOIN album_lookups ON album_lookups.album_id = songs.album_id").
		Joins("LEFT JOIN song_lookups ON song_lookups.song_id = songs.id").
		Joins("LEFT JOIN fingerprint_lookups ON fingerprint_lookups.song_id = songs.id").
		Where("album_lookups.status <> ?", lookupError).
		Where("(album_lookups.status = ? OR songs.title = '' OR song_lookups.status IN ?)",
			lookupMatched, []string{lookupNoMatch, lookupSkipped}).
		Where("(fingerprint_lookups.song_id IS NULL OR fingerprint_lookups.status = ?)", lookupError).
		Order("songs.id")
	if limit > 0 {
		q = q.Limit(limit)
	}
	var ids []int
	err := q.Pluck("songs.id", &ids).Error
	return ids, err
}

// fingerprintAlbumSongs looks up the audio of each of an album's songs that
// has no recording, whether or not it was looked up before. It stops at the
// first error lookUpFingerprint returns.
func fingerprintAlbumSongs(ctx context.Context, db *gorm.DB, mb *MusicBrainz, fp *Fingerprinter, albumID int) (albumSongLookups, error) {
	var out albumSongLookups
	var ids []int
	if err := unidentifiedSongs(db).Where("album_id = ?", albumID).Order("track, id").Pluck("id", &ids).Error; err != nil {
		return out, err
	}
	for _, id := range ids {
		lookup, changes, err := lookUpFingerprint(ctx, db, mb, fp, id)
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
