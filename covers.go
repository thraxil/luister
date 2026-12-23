package main

// Album covers. An album matched to a MusicBrainz release group gets the
// Cover Art Archive's front cover; one that isn't, or has none there, gets
// the picture embedded in one of its files. The image is uploaded to hakmes,
// where the files are, and its key saved on the album.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif" // covers can be GIFs
	"image/jpeg"
	_ "image/png" // or PNGs
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/dhowden/tag"
	xdraw "golang.org/x/image/draw"
	"gorm.io/gorm"
)

const coverArtArchiveBase = "https://coverartarchive.org"

const (
	// sourceCoverArt is a cover from the Cover Art Archive.
	sourceCoverArt = "coverartarchive"
	// sourceFile is a cover embedded in one of the album's files.
	sourceFile = "file"
)

// CoverLookup records that an album's cover was looked for, so enrichment
// can stop and resume. Albums with status "error" are tried again.
type CoverLookup struct {
	AlbumID   int `gorm:"primaryKey;autoIncrement:false"`
	UpdatedAt time.Time
	Status    string `gorm:"index"` // matched, no_match, error
	Source    string
	Note      string
}

// CoverFinder finds album covers and stores them in hakmes.
type CoverFinder struct {
	// Base is the Cover Art Archive's root, without a trailing slash.
	Base      string
	UserAgent string
	pacer
	Retries int
	Client  *http.Client
}

// NewCoverFinder returns a finder for the real Cover Art Archive. contact is
// as for NewMusicBrainz, whose sister project it is.
func NewCoverFinder(contact string) *CoverFinder {
	return &CoverFinder{
		Base: coverArtArchiveBase, UserAgent: "luister ( " + contact + " )",
		pacer: pacer{Gap: time.Second}, Retries: 3,
		Client: &http.Client{Timeout: time.Minute},
	}
}

// archived fetches a release group's front cover, 500 pixels across. It
// returns ErrNotFound if there isn't one.
func (c *CoverFinder) archived(ctx context.Context, releaseGroupID string) ([]byte, error) {
	resp, body, err := c.do(ctx, c.Client, c.Retries, func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet,
			c.Base+"/release-group/"+url.PathEscape(releaseGroupID)+"/front-500", nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", c.UserAgent)
		return req, nil
	})
	switch {
	case err != nil:
		return nil, err
	case resp.StatusCode == http.StatusNotFound:
		return nil, ErrNotFound
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("cover art archive: %s", resp.Status)
	}
	return body, nil
}

// embedded reads the picture in a file's tags. It returns ErrNotFound if
// there isn't one, or the file is missing or its tags can't be read.
func (c *CoverFinder) embedded(ctx context.Context, file File) (picture []byte, err error) {
	r := &rangeReader{ctx: ctx, client: c.Client, url: file.HakmesURL()}
	// the tag library trusts lengths it reads, and this isn't worth
	// taking the server down for
	defer func() {
		if p := recover(); p != nil {
			picture, err = nil, fmt.Errorf("%w: bad tags: %v", ErrNotFound, p)
		}
	}()
	m, err := tag.ReadFrom(r)
	if r.err != nil {
		return nil, r.err
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNotFound, err)
	}
	if p := m.Picture(); p != nil && len(p.Data) > 0 {
		return p.Data, nil
	}
	return nil, ErrNotFound
}

// --- reading part of a file ----------------------------------------------------

const (
	// rangeSize is how much of a file is fetched at a time. Most tags with
	// a picture fit in one or two.
	rangeSize = 256 << 10
	// maxRangeBytes is the most read of one file.
	maxRangeBytes = 16 << 20
)

// rangeReader reads a file over HTTP a range at a time, so that its tags can
// be read without downloading the rest of it.
type rangeReader struct {
	ctx    context.Context
	client *http.Client
	url    string

	offset  int64
	size    int64 // of the file, once start is set
	start   int64 // of buf in the file
	buf     []byte
	started bool
	fetched int64
	// err is a failure to fetch, as opposed to a problem with the tags.
	err error
}

func (r *rangeReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if r.started && r.offset >= r.size {
		return 0, io.EOF
	}
	if !r.started || r.offset < r.start || r.offset >= r.start+int64(len(r.buf)) {
		if err := r.fetch(); err != nil {
			return 0, err
		}
		if r.offset >= r.start+int64(len(r.buf)) {
			return 0, io.EOF
		}
	}
	n := copy(p, r.buf[r.offset-r.start:])
	r.offset += int64(n)
	return n, nil
}

func (r *rangeReader) Seek(offset int64, whence int) (int64, error) {
	switch whence {
	case io.SeekCurrent:
		offset += r.offset
	case io.SeekEnd:
		if !r.started {
			if err := r.fetch(); err != nil {
				return 0, err
			}
		}
		offset += r.size
	}
	if offset < 0 {
		return 0, errors.New("seek before the start")
	}
	r.offset = offset
	return offset, nil
}

// fetch reads the range at offset into buf.
func (r *rangeReader) fetch() error {
	if r.err != nil {
		return r.err
	}
	if r.fetched >= maxRangeBytes {
		return errors.New("the tags are too long")
	}
	fail := func(err error) error {
		r.err = err
		return err
	}
	req, err := http.NewRequestWithContext(r.ctx, http.MethodGet, r.url, nil)
	if err != nil {
		return fail(err)
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", r.offset, r.offset+rangeSize-1))
	resp, err := r.client.Do(req)
	if err != nil {
		return fail(err)
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusPartialContent:
	case http.StatusNotFound, http.StatusRequestedRangeNotSatisfiable:
		return fail(fmt.Errorf("%w: hakmes: %s", ErrNotFound, resp.Status))
	default:
		return fail(fmt.Errorf("hakmes: reading a range: %s", resp.Status))
	}
	_, total, _ := strings.Cut(resp.Header.Get("Content-Range"), "/")
	size, err := strconv.ParseInt(total, 10, 64)
	if err != nil {
		return fail(fmt.Errorf("hakmes: bad Content-Range %q", resp.Header.Get("Content-Range")))
	}
	buf, err := io.ReadAll(io.LimitReader(resp.Body, rangeSize))
	if err != nil {
		return fail(err)
	}
	r.start, r.buf, r.size, r.started = r.offset, buf, size, true
	r.fetched += int64(len(buf))
	return nil
}

// --- images --------------------------------------------------------------------

const (
	// coverSize is how many pixels across covers are.
	coverSize = 500
	// maxCoverBytes is the most an image can be and still be kept as it is.
	maxCoverBytes = 500 << 10
	// minCoverPixels and maxCoverPixels bound a usable image's sides.
	minCoverPixels = 50
	maxCoverPixels = 8000
)

// errBadImage is when something isn't an image that can be a cover.
var errBadImage = errors.New("not a usable image")

// prepareCover checks that data is an image browsers can show, and scales
// it down if it's big. It returns the image, its type and file extension.
func prepareCover(data []byte) (out []byte, mimeType, ext string, err error) {
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, "", "", fmt.Errorf("%w: %v", errBadImage, err)
	}
	w, h := config.Width, config.Height
	if min(w, h) < minCoverPixels || max(w, h) > maxCoverPixels {
		return nil, "", "", fmt.Errorf("%w: %d by %d pixels", errBadImage, w, h)
	}
	// decoding also makes sure it's whole
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, "", "", fmt.Errorf("%w: %v", errBadImage, err)
	}
	if max(w, h) <= coverSize*6/5 && len(data) <= maxCoverBytes {
		ext = map[string]string{"jpeg": ".jpg", "png": ".png", "gif": ".gif"}[format]
		return data, "image/" + format, ext, nil
	}
	if longest := max(w, h); longest > coverSize {
		w, h = max(1, w*coverSize/longest), max(1, h*coverSize/longest)
	}
	scaled := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(scaled, scaled.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	xdraw.CatmullRom.Scale(scaled, scaled.Bounds(), img, img.Bounds(), draw.Over, nil)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, scaled, &jpeg.Options{Quality: 88}); err != nil {
		return nil, "", "", err
	}
	return buf.Bytes(), "image/jpeg", ".jpg", nil
}

// upload stores an image in hakmes and returns its key. hakmes serves it
// with the type it's given here.
func (c *CoverFinder) upload(ctx context.Context, data []byte, mimeType, ext string) (string, error) {
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreatePart(textproto.MIMEHeader{
		"Content-Disposition": {`form-data; name="file"; filename="cover` + ext + `"`},
		"Content-Type":        {mimeType},
	})
	if err != nil {
		return "", err
	}
	if _, err := part.Write(data); err != nil {
		return "", err
	}
	if err := form.Close(); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, HakmesBase+"/", &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", form.FormDataContentType())
	resp, err := c.Client.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("uploading to hakmes: %s", resp.Status)
	}
	var out struct {
		Key string `json:"key"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
		return "", fmt.Errorf("uploading to hakmes: %w", err)
	}
	if out.Key == "" {
		return "", errors.New("uploading to hakmes: no key in the response")
	}
	return out.Key, nil
}

// --- running -------------------------------------------------------------------

// maxCoverFiles is how many of an album's files are looked in for a cover.
const maxCoverFiles = 3

// findCover looks for an album's cover and saves the first that will do,
// returning the lookup to record and whether it added one. A cover that was
// undone isn't used again, but one from elsewhere can be.
func findCover(ctx context.Context, db *gorm.DB, c *CoverFinder, albumID int) (CoverLookup, int, error) {
	lookup := CoverLookup{AlbumID: albumID, Status: lookupNoMatch}
	var album Album
	if err := db.First(&album, albumID).Error; err != nil {
		return lookup, 0, err
	}
	type source struct {
		name, ref string
		fetch     func() ([]byte, error)
	}
	var sources []source
	if id := album.MBReleaseGroupID; id != "" {
		sources = append(sources, source{sourceCoverArt, "release-group/" + id, func() ([]byte, error) { return c.archived(ctx, id) }})
	}
	var files []File
	err := db.Select("files.*").Joins("JOIN songs ON songs.id = files.song_id").
		Where("songs.album_id = ? AND files.hash <> ''", albumID).
		Order("songs.track, songs.id, files.id").Limit(maxCoverFiles).Find(&files).Error
	if err != nil {
		return lookup, 0, err
	}
	for _, f := range files {
		sources = append(sources, source{sourceFile, "", func() ([]byte, error) { return c.embedded(ctx, f) }})
	}

	for _, src := range sources {
		data, err := src.fetch()
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return lookup, 0, err
		}
		data, mimeType, ext, err := prepareCover(data)
		if errors.Is(err, errBadImage) {
			continue
		}
		if err != nil {
			return lookup, 0, err
		}
		key, err := c.upload(ctx, data, mimeType, ext)
		if err != nil {
			return lookup, 0, err
		}
		added := false
		err = db.Transaction(func(tx *gorm.DB) error {
			log := &changeLog{tx: tx, albumID: albumID, source: src.name, ref: src.ref}
			if log.rejected("album", albumID, "cover", key) {
				return log.err
			}
			// not if it got one in the meantime
			res := tx.Model(&Album{}).Where("id = ? AND (cover_hash IS NULL OR cover_hash = '')", albumID).Update("cover_hash", key)
			if res.Error != nil || res.RowsAffected == 0 {
				return res.Error
			}
			added = true
			return log.add("album", albumID, "cover", "", key)
		})
		if err != nil {
			return lookup, 0, err
		}
		if added {
			lookup.Status, lookup.Source = lookupMatched, src.name
			return lookup, 1, nil
		}
	}
	return lookup, 0, nil
}

// lookUpCover looks for an album's cover and records the lookup. A failed
// one is recorded as an error, to be tried again; the error returned is
// only for a missing album or a database failure.
func lookUpCover(ctx context.Context, db *gorm.DB, c *CoverFinder, id int) (CoverLookup, int, error) {
	lookup, changes, err := findCover(ctx, db, c, id)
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

// lookUpMissingCover is lookUpCover for an album that was just looked up on
// MusicBrainz, which may have merged it into another. looked is false if it
// already has a cover.
func lookUpMissingCover(ctx context.Context, db *gorm.DB, c *CoverFinder, id int) (lookup CoverLookup, changes int, looked bool, err error) {
	survivor, err := survivingAlbum(db, id)
	if err != nil {
		return lookup, 0, false, err
	}
	var album Album
	if err := db.First(&album, survivor).Error; err != nil || album.CoverHash != "" {
		return lookup, 0, false, err
	}
	lookup, changes, err = lookUpCover(ctx, db, c, survivor)
	return lookup, changes, err == nil, err
}

// albumsToCover lists albums whose cover to look for: those without one that
// were looked up on MusicBrainz, matched or not, and haven't had their cover
// looked for, oldest first. If failed is set it's those whose cover was
// looked for but that failed, instead.
func albumsToCover(db *gorm.DB, failed bool, limit int) ([]int, error) {
	tried := "cover_lookups.album_id IS NULL"
	if failed {
		tried = "cover_lookups.status = '" + lookupError + "'"
	}
	q := db.Model(&Album{}).
		Joins("JOIN album_lookups ON album_lookups.album_id = albums.id").
		Joins("LEFT JOIN cover_lookups ON cover_lookups.album_id = albums.id").
		Where("(albums.cover_hash IS NULL OR albums.cover_hash = '')").
		Where("album_lookups.status <> ?", lookupError).
		Where(tried).
		Where("EXISTS (SELECT 1 FROM songs WHERE songs.album_id = albums.id)").
		Order("albums.id")
	if limit > 0 {
		q = q.Limit(limit)
	}
	var ids []int
	err := q.Pluck("albums.id", &ids).Error
	return ids, err
}

// coverURL is where a cover is, or "" if there's none.
func coverURL(hash string) string {
	if hash == "" {
		return ""
	}
	return hakmesURL(hash, "")
}
