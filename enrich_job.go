package main

// Running enrichment from the web app: one batch at a time in the
// background, plus lookups of single albums. A Postgres advisory lock keeps
// it from running at the same time as `luister -enrich` (or another
// server), which would double the requests to MusicBrainz.

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"sync"
	"time"

	"gorm.io/gorm"
)

// enrichLockKey identifies the advisory lock ("luis").
const enrichLockKey = 0x6c756973

// ErrEnrichBusy is returned when enrichment is already running.
var ErrEnrichBusy = errors.New("enrichment is already running")

// ErrEnrichUnavailable is returned when there's no MusicBrainz contact.
var ErrEnrichUnavailable = errors.New("enrichment needs LUISTER_MB_CONTACT set: an email address or URL MusicBrainz can use to contact you")

// inProcessLock stands in for the advisory lock on databases without one
// (SQLite, in tests).
var inProcessLock sync.Mutex

// acquireEnrichLock takes the enrichment lock without waiting. It returns
// ErrEnrichBusy if something else holds it.
func acquireEnrichLock(ctx context.Context, db *gorm.DB) (release func(), err error) {
	if db.Dialector.Name() != "postgres" {
		if !inProcessLock.TryLock() {
			return nil, ErrEnrichBusy
		}
		return inProcessLock.Unlock, nil
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	// advisory locks belong to a connection, so hold one for the run
	conn, err := sqlDB.Conn(ctx)
	if err != nil {
		return nil, err
	}
	var ok bool
	if err := conn.QueryRowContext(ctx, "SELECT pg_try_advisory_lock($1)", enrichLockKey).Scan(&ok); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if !ok {
		_ = conn.Close()
		return nil, ErrEnrichBusy
	}
	return func() { unlockAndClose(conn) }, nil
}

func unlockAndClose(conn *sql.Conn) {
	if _, err := conn.ExecContext(context.Background(), "SELECT pg_advisory_unlock($1)", enrichLockKey); err != nil {
		log.Printf("releasing the enrichment lock: %v", err)
	}
	_ = conn.Close()
}

// EnrichStatus is what the web app shows about batch runs.
type EnrichStatus struct {
	// Available is false without a MusicBrainz contact.
	Available bool
	Running   bool
	// Stopping is set once a stop was asked for, until the run ends.
	Stopping   bool
	StartedAt  *time.Time
	FinishedAt *time.Time
	// Limit is how many albums the run was asked to look up (0: all).
	Limit int
	// Done and Total are albums and songs looked up so far, of those the
	// run has.
	Done, Total int
	Stats       enrichStats
	// Error is why the last run stopped early, if it did.
	Error string
}

// EnrichJob runs enrichment in the background for the web app.
type EnrichJob struct {
	db *gorm.DB
	// mb is nil when there's no MusicBrainz contact.
	mb *MusicBrainz
	// fp is nil when songs can't be identified by their audio, and
	// fpReason says why.
	fp       *Fingerprinter
	fpReason string
	// covers is nil when covers aren't looked for.
	covers *CoverFinder

	mu     sync.Mutex
	status EnrichStatus
	cancel context.CancelFunc
	done   chan struct{}
}

func NewEnrichJob(db *gorm.DB, mb *MusicBrainz) *EnrichJob {
	return &EnrichJob{db: db, mb: mb, status: EnrichStatus{Available: mb != nil}}
}

// UseFingerprinter sets how songs are identified by their audio, or if fp is
// nil, why they aren't. Call it before the job is used.
func (j *EnrichJob) UseFingerprinter(fp *Fingerprinter, reason string) {
	j.fp, j.fpReason = fp, reason
}

// UseCovers sets how covers are found. Call it before the job is used.
func (j *EnrichJob) UseCovers(c *CoverFinder) { j.covers = c }

func (j *EnrichJob) Status() EnrichStatus {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.status
}

// Remaining is how much a batch would look up.
type Remaining struct {
	Albums, Songs int64
	// Fingerprints is how many songs would be identified by their audio (0
	// when that isn't available).
	Fingerprints int64
	// Covers is how many albums would have their cover looked for.
	Covers int64
	// Duplicates is how many artists and albums would be merged.
	Duplicates int64
}

// Remaining counts what a batch would look up. More songs come up as
// albums, and then songs, are looked up and don't match.
func (j *EnrichJob) Remaining() (Remaining, error) {
	var out Remaining
	albums, err := albumsToEnrich(j.db, 0)
	if err != nil {
		return out, err
	}
	songs, err := songsToEnrich(j.db, 0)
	if err != nil {
		return out, err
	}
	out.Albums, out.Songs = int64(len(albums)), int64(len(songs))
	if j.fp != nil {
		fingerprints, err := songsToFingerprint(j.db, 0)
		if err != nil {
			return out, err
		}
		out.Fingerprints = int64(len(fingerprints))
	}
	if j.covers != nil {
		covers, err := albumsToCover(j.db, 0)
		if err != nil {
			return out, err
		}
		out.Covers = int64(len(covers))
	}
	duplicates, err := countDuplicates(j.db)
	out.Duplicates = int64(duplicates)
	return out, err
}

// Start begins a batch of up to limit albums (0: all that are left) in the
// background.
func (j *EnrichJob) Start(limit int) (EnrichStatus, error) {
	if j.mb == nil {
		return j.Status(), ErrEnrichUnavailable
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.status.Running {
		return j.status, ErrEnrichBusy
	}
	ctx, cancel := context.WithCancel(context.Background())
	release, err := acquireEnrichLock(ctx, j.db)
	if err != nil {
		cancel()
		return j.status, err
	}
	now := time.Now()
	j.status = EnrichStatus{Available: true, Running: true, StartedAt: &now, Limit: limit}
	j.cancel = cancel
	j.done = make(chan struct{})
	go j.run(ctx, limit, release)
	return j.status, nil
}

func (j *EnrichJob) run(ctx context.Context, limit int, release func()) {
	defer close(j.done)
	defer release()
	log.Printf("enrichment started (limit %d)", limit)
	stats, err := enrichBatch(ctx, j.db, enrichSources{j.mb, j.fp, j.covers}, limit, func(p enrichProgress) {
		j.mu.Lock()
		j.status.Done, j.status.Total, j.status.Stats = p.Done, p.Total, p.Stats
		j.mu.Unlock()
	})
	j.mu.Lock()
	defer j.mu.Unlock()
	now := time.Now()
	j.status.Running, j.status.Stopping, j.status.FinishedAt = false, false, &now
	j.status.Stats = stats
	if err != nil {
		j.status.Error = err.Error()
	}
	log.Printf("enrichment finished: %v (%v)", stats, err)
}

// Stop asks a running batch to stop after the album it's on.
func (j *EnrichJob) Stop() EnrichStatus {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.status.Running && j.cancel != nil {
		j.cancel()
		j.status.Stopping = true
	}
	return j.status
}

// Wait waits for a running batch to end (for tests and shutdown).
func (j *EnrichJob) Wait() {
	j.mu.Lock()
	done := j.done
	j.mu.Unlock()
	if done != nil {
		<-done
	}
}

// AlbumLookupResult is what looking one album up did.
type AlbumLookupResult struct {
	Lookup  AlbumLookup
	Changes int
	// Songs is what looking its songs up one by one did, when the album
	// didn't match.
	Songs albumSongLookups
	// Fingerprints is what identifying the songs still unmatched by their
	// audio did.
	Fingerprints albumSongLookups
	// CoverAdded is set if it had no cover and one was found.
	CoverAdded bool
}

// LookUpAlbum looks one album up now, even if it was looked up before, and
// if it doesn't match, its songs one by one, by name and then by audio. Then
// it looks for a cover if it has none. It can run alongside this server's
// own batch (they share the MusicBrainz client, so its pacing),
// but not alongside another process's.
func (j *EnrichJob) LookUpAlbum(ctx context.Context, id int) (AlbumLookupResult, error) {
	var out AlbumLookupResult
	if j.mb == nil {
		return out, ErrEnrichUnavailable
	}
	if !j.Status().Running {
		release, err := acquireEnrichLock(ctx, j.db)
		if err != nil {
			return out, err
		}
		defer release()
	}
	out, err := j.lookUpAlbumMetadata(ctx, id)
	if err != nil || j.covers == nil {
		return out, err
	}
	survivor, err := survivingAlbum(j.db, id)
	if err != nil {
		return out, err
	}
	var album Album
	if err := j.db.First(&album, survivor).Error; err != nil || album.CoverHash != "" {
		return out, err
	}
	_, changes, err := lookUpCover(ctx, j.db, j.covers, survivor)
	out.CoverAdded = changes > 0
	out.Changes += changes
	return out, err
}

// lookUpAlbumMetadata is LookUpAlbum but for the lock and the cover.
func (j *EnrichJob) lookUpAlbumMetadata(ctx context.Context, id int) (AlbumLookupResult, error) {
	var out AlbumLookupResult
	lookup, changes, err := lookUpAlbum(ctx, j.db, j.mb, id)
	out.Lookup, out.Changes = lookup, changes
	if err != nil || (lookup.Status != lookupNoMatch && lookup.Status != lookupSkipped) {
		return out, err
	}
	out.Songs, err = lookUpAlbumSongs(ctx, j.db, j.mb, id)
	out.Changes += out.Songs.Changes
	if err != nil || j.fp == nil {
		return out, err
	}
	out.Fingerprints, err = fingerprintAlbumSongs(ctx, j.db, j.mb, j.fp, id)
	out.Changes += out.Fingerprints.Changes
	if errors.Is(err, errAcoustIDRefused) {
		// what was looked up by name still stands
		log.Printf("identifying the songs of album %d: %v", id, err)
		out.Lookup.Note, err = err.Error(), nil
	}
	return out, err
}

// survivingAlbum is the album id an album was merged into, following
// merges, or the id itself if it wasn't.
func survivingAlbum(db *gorm.DB, id int) (int, error) {
	for range 10 {
		var n int64
		if err := db.Model(&Album{}).Where("id = ?", id).Count(&n).Error; err != nil || n > 0 {
			return id, err
		}
		var c MetadataChange
		err := db.Where("kind = 'album' AND field = 'merged_into' AND object_id = ?", id).Order("id desc").First(&c).Error
		if err != nil {
			return id, err
		}
		next, err := parseID(c.NewValue)
		if err != nil {
			return id, err
		}
		id = next
	}
	return id, nil
}
