package main

// Reviewing and undoing the metadata changes enrichment made (see enrich.go).

import (
	"errors"
	"fmt"
	"strconv"
	"time"

	"gorm.io/gorm"
)

// ChangeFilter narrows a list of changes. Zero values match everything,
// except Status, which defaults to changes that haven't been undone.
type ChangeFilter struct {
	Kind  string // album, artist or song
	Field string // name, title, year, track, artist, cover or merged_into
	// AlbumID is the album whose lookup made the changes.
	AlbumID int
	// ArtistID is an artist: changes to them, duplicates merged into them,
	// and changes from their albums.
	ArtistID int
	Status   string // active (the default), undone or all
}

const (
	changesActive = "active"
	changesUndone = "undone"
	changesAll    = "all"
)

// NamedRef is a song, album or artist as a change shows it.
type NamedRef struct {
	ID   int
	Name string
}

// ChangeView is a change with what it changed, as things are now.
type ChangeView struct {
	MetadataChange
	// Object is the song, album or artist changed, or nil if it's gone
	// (merged into another one).
	Object *NamedRef
	// Album is the album whose lookup made the change, and Artist its
	// artist, or nil if the album is gone.
	Album  *NamedRef
	Artist *NamedRef
	// Current is the field's value now.
	Current  string
	Undoable bool
	// Reason says why it can't be undone, if it can't and wasn't.
	Reason string
}

func (s *DBStore) Changes(f ChangeFilter, offset, limit int) ([]ChangeView, int64, error) {
	q := s.DB.Model(&MetadataChange{})
	if f.Kind != "" {
		q = q.Where("kind = ?", f.Kind)
	}
	if f.Field != "" {
		q = q.Where("field = ?", f.Field)
	}
	if f.AlbumID != 0 {
		q = q.Where("album_id = ?", f.AlbumID)
	}
	if f.ArtistID != 0 {
		q = q.Where("album_id IN (SELECT id FROM albums WHERE artist_id = ?) OR (kind = 'artist' AND (object_id = ? OR (field = 'merged_into' AND new_value = ?)))",
			f.ArtistID, f.ArtistID, strconv.Itoa(f.ArtistID))
	}
	switch f.Status {
	case changesAll:
	case changesUndone:
		q = q.Where("undone_at IS NOT NULL")
	default:
		q = q.Where("undone_at IS NULL")
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var changes []MetadataChange
	if err := q.Order("created_at desc, id desc").Offset(offset).Limit(limit).Find(&changes).Error; err != nil {
		return nil, 0, err
	}
	views, err := s.changeViews(s.DB, changes)
	return views, total, err
}

// changeViews looks up what a list of changes changed, as it is now.
func (s *DBStore) changeViews(db *gorm.DB, changes []MetadataChange) ([]ChangeView, error) {
	ids := map[string][]int{}
	for _, c := range changes {
		ids[c.Kind] = append(ids[c.Kind], c.ObjectID)
		ids["album"] = append(ids["album"], c.AlbumID)
	}
	songs := map[int]Song{}
	if len(ids["song"]) > 0 {
		var found []Song
		if err := db.Preload("Year").Preload("Artist").Where("id IN ?", ids["song"]).Find(&found).Error; err != nil {
			return nil, err
		}
		for _, x := range found {
			songs[x.ID] = x
		}
	}
	albums := map[int]Album{}
	if len(ids["album"]) > 0 {
		var found []Album
		if err := db.Preload("Year").Where("id IN ?", ids["album"]).Find(&found).Error; err != nil {
			return nil, err
		}
		for _, x := range found {
			albums[x.ID] = x
			ids["artist"] = append(ids["artist"], x.ArtistID)
		}
	}
	artists := map[int]Artist{}
	if len(ids["artist"]) > 0 {
		var found []Artist
		if err := db.Where("id IN ?", ids["artist"]).Find(&found).Error; err != nil {
			return nil, err
		}
		for _, x := range found {
			artists[x.ID] = x
		}
	}

	views := make([]ChangeView, len(changes))
	for i, c := range changes {
		v := ChangeView{MetadataChange: c}
		if a, ok := albums[c.AlbumID]; ok {
			v.Album = &NamedRef{a.ID, a.Name}
			if ar, ok := artists[a.ArtistID]; ok {
				v.Artist = &NamedRef{ar.ID, ar.Name}
			}
		}
		current, exists := "", false
		switch c.Kind {
		case "song":
			if x, ok := songs[c.ObjectID]; ok {
				exists = true
				v.Object = &NamedRef{x.ID, x.Title}
				current = map[string]string{"title": x.Title, "track": strconv.Itoa(x.Track), "year": x.Year.Year, "artist": x.Artist.Name}[c.Field]
			}
		case "album":
			if x, ok := albums[c.ObjectID]; ok {
				exists = true
				v.Object = &NamedRef{x.ID, x.Name}
				current = map[string]string{"name": x.Name, "year": x.Year.Year, "cover": x.CoverHash}[c.Field]
			}
		case "artist":
			if x, ok := artists[c.ObjectID]; ok {
				exists = true
				v.Object = &NamedRef{x.ID, x.Name}
				current = map[string]string{"name": x.Name}[c.Field]
			}
		}
		v.Current = current
		switch {
		case c.UndoneAt != nil:
		case c.Field == "merged_into":
			v.Reason = "Merges can't be undone."
		case !exists:
			v.Reason = fmt.Sprintf("The %s has since been merged into another one.", c.Kind)
		case current != c.NewValue:
			if v.Reason = fmt.Sprintf("It has changed since, to %q.", current); c.Field == "cover" {
				v.Reason = "The cover has changed since."
			}
		default:
			v.Undoable = true
		}
		views[i] = v
	}
	return views, nil
}

// cantUndo is the error for a change that can't be undone, with the reason.
type cantUndo struct{ reason string }

func (e cantUndo) Error() string { return "can't undo: " + e.reason }

// UndoChanges puts back the old values of changes, each on its own. It
// returns the changes as they are afterwards, and why any couldn't be
// undone, by id.
func (s *DBStore) UndoChanges(ids []int64) ([]ChangeView, map[int64]string, error) {
	failed := map[int64]string{}
	for _, id := range ids {
		err := s.DB.Transaction(func(tx *gorm.DB) error {
			var c MetadataChange
			if err := tx.First(&c, id).Error; err != nil {
				return err
			}
			if c.UndoneAt != nil {
				return nil
			}
			views, err := s.changeViews(tx, []MetadataChange{c})
			if err != nil {
				return err
			}
			if !views[0].Undoable {
				return cantUndo{views[0].Reason}
			}
			if err := undo(tx, c); err != nil {
				return err
			}
			now := time.Now()
			return tx.Model(&MetadataChange{}).Where("id = ?", c.ID).Update("undone_at", &now).Error
		})
		var cant cantUndo
		switch {
		case err == nil:
		case errors.Is(err, gorm.ErrRecordNotFound):
			failed[id] = "No such change."
		case errors.As(err, &cant):
			failed[id] = cant.reason
		default:
			return nil, nil, err
		}
	}
	var changes []MetadataChange
	if err := s.DB.Where("id IN ?", ids).Order("created_at desc, id desc").Find(&changes).Error; err != nil {
		return nil, nil, err
	}
	views, err := s.changeViews(s.DB, changes)
	return views, failed, err
}

// undo puts a change's old value back. The caller has checked the field
// still holds the change's new value.
func undo(tx *gorm.DB, c MetadataChange) error {
	switch c.Kind + " " + c.Field {
	case "song title":
		return tx.Model(&Song{}).Where("id = ?", c.ObjectID).Update("title", c.OldValue).Error
	case "song track":
		track, err := strconv.Atoi(c.OldValue)
		if err != nil {
			return fmt.Errorf("change %d: bad track %q", c.ID, c.OldValue)
		}
		return tx.Model(&Song{}).Where("id = ?", c.ObjectID).Update("track", track).Error
	case "song artist":
		// not FirstOrCreate with a struct, which would ignore a blank name
		var artist Artist
		if err := tx.Where("name = ?", c.OldValue).Order("id").Limit(1).Find(&artist).Error; err != nil {
			return err
		}
		if artist.ID == 0 {
			artist.Name = c.OldValue
			if err := tx.Create(&artist).Error; err != nil {
				return err
			}
		}
		return tx.Model(&Song{}).Where("id = ?", c.ObjectID).Update("artist_id", artist.ID).Error
	case "song year", "album year":
		var year Year
		if err := tx.Where(Year{Year: c.OldValue}).FirstOrCreate(&year).Error; err != nil {
			return err
		}
		model := any(&Song{})
		if c.Kind == "album" {
			model = &Album{}
		}
		return tx.Model(model).Where("id = ?", c.ObjectID).Update("year_id", year.ID).Error
	case "album cover":
		return tx.Model(&Album{}).Where("id = ?", c.ObjectID).Update("cover_hash", c.OldValue).Error
	case "album name":
		return tx.Model(&Album{}).Where("id = ?", c.ObjectID).Update("name", c.OldValue).Error
	case "artist name":
		// artist names are unique
		var n int64
		if err := tx.Model(&Artist{}).Where("name = ? AND id <> ?", c.OldValue, c.ObjectID).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return cantUndo{fmt.Sprintf("Another artist is already called %q.", c.OldValue)}
		}
		return tx.Model(&Artist{}).Where("id = ?", c.ObjectID).Update("name", c.OldValue).Error
	}
	return cantUndo{fmt.Sprintf("Changes to %s %s can't be undone.", c.Kind, c.Field)}
}
