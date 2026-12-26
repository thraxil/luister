package main

import (
	"net/http"
	"time"
)

// topLimit is how many songs, artists, albums and tags the stats list.
const topLimit = 10

// GET /api/stats?days=n&tz=Europe/London returns the most played songs,
// artists, albums and tags in the last n days, today included, and the
// number of plays over time. Without days, it covers all plays. Days start
// at midnight in the time zone tz (default UTC).
func (s Server) apiStats(w http.ResponseWriter, r *http.Request) {
	days, ok := intParam(w, r, "days", 0, 1, 3650)
	if !ok {
		return
	}
	loc, err := time.LoadLocation(r.URL.Query().Get("tz"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "tz must be a time zone, such as Europe/London")
		return
	}
	now := time.Now().In(loc)
	var from time.Time
	if days > 0 {
		from = startOfDay(now).AddDate(0, 0, 1-days)
	}
	st, err := s.Store.PlayStats(from, topLimit)
	if err != nil {
		apiError(w, err)
		return
	}

	type songPlays struct {
		Song  songJSON `json:"song"`
		Plays int      `json:"plays"`
	}
	type artistPlays struct {
		Artist refJSON `json:"artist"`
		Plays  int     `json:"plays"`
	}
	type albumPlays struct {
		Album albumJSON `json:"album"`
		Plays int       `json:"plays"`
	}
	type tagPlays struct {
		Name  string `json:"name"`
		Plays int    `json:"plays"`
	}
	resp := struct {
		Plays int `json:"plays"`
		// Unit is what each period is: "day", "week" or "month".
		Unit    string        `json:"unit"`
		Periods []playPeriod  `json:"periods"`
		Songs   []songPlays   `json:"songs"`
		Artists []artistPlays `json:"artists"`
		Albums  []albumPlays  `json:"albums"`
		Tags    []tagPlays    `json:"tags"`
	}{
		Plays:   len(st.Times),
		Unit:    "day",
		Periods: []playPeriod{},
		Songs:   make([]songPlays, len(st.Songs)),
		Artists: make([]artistPlays, len(st.Artists)),
		Albums:  make([]albumPlays, len(st.Albums)),
		Tags:    make([]tagPlays, len(st.Tags)),
	}
	if len(st.Times) > 0 {
		if from.IsZero() {
			from = st.Times[0].In(loc)
		}
		resp.Unit, resp.Periods = playPeriods(st.Times, from, now)
	}
	for i, p := range st.Songs {
		resp.Songs[i] = songPlays{toSong(p.Song), p.Plays}
	}
	for i, p := range st.Artists {
		resp.Artists[i] = artistPlays{refJSON{ID: p.Artist.ID, Name: p.Artist.Name}, p.Plays}
	}
	for i, p := range st.Albums {
		resp.Albums[i] = albumPlays{toAlbum(p.Album), p.Plays}
	}
	for i, p := range st.Tags {
		resp.Tags[i] = tagPlays(p)
	}
	writeJSON(w, http.StatusOK, resp)
}

// GET /api/stats/rediscover lists up to 20 playable songs rated 4 or 5 that
// have been played, but not in the last year: best rated first, then those
// left alone the longest.
func (s Server) apiRediscover(w http.ResponseWriter, r *http.Request) {
	songs, err := s.Store.RediscoverSongs(time.Now().AddDate(-1, 0, 0), 20)
	if err != nil {
		apiError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Songs []songJSON `json:"songs"`
	}{toSongs(songs)})
}
