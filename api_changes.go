package main

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

type changeJSON struct {
	ID        int64     `json:"id,string"`
	CreatedAt time.Time `json:"createdAt"`
	Kind      string    `json:"kind"`
	Field     string    `json:"field"`
	OldValue  string    `json:"oldValue"`
	NewValue  string    `json:"newValue"`
	Current   string    `json:"current"`
	Source    string    `json:"source"`
	SourceURL string    `json:"sourceUrl"`
	// CoverURL is the cover added, for changes to covers.
	CoverURL string     `json:"coverUrl"`
	UndoneAt *time.Time `json:"undoneAt"`
	Undoable bool       `json:"undoable"`
	Reason   string     `json:"reason"`
	// Object is the song, album or artist changed; Album and Artist are the
	// album whose lookup made the change and its artist. Each is null when
	// it no longer exists.
	Object *refJSON `json:"object"`
	Album  *refJSON `json:"album"`
	Artist *refJSON `json:"artist"`
}

// musicBrainzURL is the page of a change's SourceRef: "recording/<id>" for
// a recording, or a bare release id.
func musicBrainzURL(ref string) string {
	if strings.Contains(ref, "/") {
		return "https://musicbrainz.org/" + ref
	}
	return "https://musicbrainz.org/release/" + ref
}

func toRef(r *NamedRef) *refJSON {
	if r == nil {
		return nil
	}
	return &refJSON{ID: r.ID, Name: r.Name}
}

func toChanges(views []ChangeView) []changeJSON {
	out := make([]changeJSON, len(views))
	for i, v := range views {
		url := ""
		if (v.Source == sourceMusicBrainz || v.Source == sourceAcoustID || v.Source == sourceCoverArt) && v.SourceRef != "" {
			url = musicBrainzURL(v.SourceRef)
		}
		cover := ""
		if v.Field == "cover" {
			cover = coverURL(v.NewValue)
		}
		out[i] = changeJSON{
			ID: v.ID, CreatedAt: v.CreatedAt, Kind: v.Kind, Field: v.Field,
			OldValue: v.OldValue, NewValue: v.NewValue, Current: v.Current,
			Source: v.Source, SourceURL: url, CoverURL: cover, UndoneAt: v.UndoneAt, Undoable: v.Undoable, Reason: v.Reason,
			Object: toRef(v.Object), Album: toRef(v.Album), Artist: toRef(v.Artist),
		}
	}
	return out
}

// choiceParam reads an optional query parameter that must be one of
// choices, responding 400 if it isn't.
func choiceParam(w http.ResponseWriter, r *http.Request, name string, choices ...string) (string, bool) {
	v := r.URL.Query().Get(name)
	if v == "" || slices.Contains(choices, v) {
		return v, true
	}
	writeError(w, http.StatusBadRequest, name+" must be one of: "+strings.Join(choices, ", "))
	return "", false
}

// idParam reads an optional id query parameter, responding 400 if it's
// present but not an id.
func idParam(w http.ResponseWriter, r *http.Request, name string) (int, bool) {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return 0, true
	}
	id, err := parseID(raw)
	if err != nil {
		writeError(w, http.StatusBadRequest, name+" must be an id")
		return 0, false
	}
	return id, true
}

// GET /api/changes?kind=&field=&album=&artist=&status=&page=&perPage= lists
// metadata changes, newest first. status is active (the default: not
// undone), undone or all.
func (s Server) apiChanges(w http.ResponseWriter, r *http.Request) {
	var f ChangeFilter
	var ok bool
	if f.Kind, ok = choiceParam(w, r, "kind", "album", "artist", "song"); !ok {
		return
	}
	if f.Field, ok = choiceParam(w, r, "field", "name", "title", "year", "track", "artist", "cover", "merged_into"); !ok {
		return
	}
	if f.Status, ok = choiceParam(w, r, "status", changesActive, changesUndone, changesAll); !ok {
		return
	}
	if f.AlbumID, ok = idParam(w, r, "album"); !ok {
		return
	}
	if f.ArtistID, ok = idParam(w, r, "artist"); !ok {
		return
	}
	page, ok := intParam(w, r, "page", 1, 1, 1<<30)
	if !ok {
		return
	}
	perPage, ok := intParam(w, r, "perPage", 100, 1, 500)
	if !ok {
		return
	}
	views, total, err := s.Store.Changes(f, (page-1)*perPage, perPage)
	if err != nil {
		apiError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Changes []changeJSON `json:"changes"`
		Page    int          `json:"page"`
		PerPage int          `json:"perPage"`
		Total   int64        `json:"total"`
	}{toChanges(views), page, perPage, total})
}

const maxUndo = 1000

// POST /api/changes/undo {"ids": ["id", ...]} puts back the old values. It
// responds with the changes as they are afterwards, and errors (by id) for
// any that couldn't be undone, such as merges or fields changed since.
func (s Server) apiUndoChanges(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IDs []string `json:"ids"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if len(body.IDs) == 0 || len(body.IDs) > maxUndo {
		writeError(w, http.StatusBadRequest, "ids must list 1 to "+strconv.Itoa(maxUndo)+" changes")
		return
	}
	ids := make([]int64, len(body.IDs))
	for i, raw := range body.IDs {
		id, err := parseID(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		ids[i] = int64(id)
	}
	views, failed, err := s.Store.UndoChanges(ids)
	if err != nil {
		apiError(w, err)
		return
	}
	errs := make(map[string]string, len(failed))
	for id, msg := range failed {
		errs[strconv.FormatInt(id, 10)] = msg
	}
	writeJSON(w, http.StatusOK, struct {
		Changes []changeJSON      `json:"changes"`
		Errors  map[string]string `json:"errors"`
	}{toChanges(views), errs})
}
