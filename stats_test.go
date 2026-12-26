package main

import (
	"fmt"
	"reflect"
	"testing"
	"time"
)

func TestPlayPeriods(t *testing.T) {
	london, err := time.LoadLocation("Europe/London")
	if err != nil {
		t.Fatal(err)
	}
	at := func(s string) time.Time {
		tm, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return tm
	}

	// The clocks go forward on 29 March 2026: 23:30 UTC on the 29th is
	// already the 30th in London.
	unit, got := playPeriods(
		[]time.Time{at("2026-03-28T10:00:00Z"), at("2026-03-29T23:30:00Z")},
		time.Date(2026, 3, 28, 0, 0, 0, 0, london), at("2026-03-31T12:00:00Z"))
	want := []playPeriod{
		{"2026-03-28", "2026-03-28", 1},
		{"2026-03-29", "2026-03-29", 0},
		{"2026-03-30", "2026-03-30", 1},
		{"2026-03-31", "2026-03-31", 0},
	}
	if unit != "day" || !reflect.DeepEqual(got, want) {
		t.Errorf("days: got %s %v, want %v", unit, got, want)
	}

	// 1 January 2025 is a Wednesday; weeks run from Monday to Sunday
	unit, got = playPeriods(
		[]time.Time{at("2025-01-05T12:00:00Z"), at("2025-01-06T12:00:00Z"), at("2025-12-31T12:00:00Z")},
		at("2025-01-01T00:00:00Z"), at("2025-12-31T18:00:00Z"))
	if unit != "week" || len(got) != 53 {
		t.Fatalf("weeks: got %d of %s", len(got), unit)
	}
	if want := (playPeriod{"2025-01-01", "2025-01-05", 1}); got[0] != want {
		t.Errorf("first week: got %v, want %v", got[0], want)
	}
	if want := (playPeriod{"2025-01-06", "2025-01-12", 1}); got[1] != want {
		t.Errorf("second week: got %v, want %v", got[1], want)
	}
	if want := (playPeriod{"2025-12-29", "2025-12-31", 1}); got[52] != want {
		t.Errorf("last week: got %v, want %v", got[52], want)
	}

	unit, got = playPeriods([]time.Time{at("2020-01-31T12:00:00Z")},
		at("2020-01-31T12:00:00Z"), at("2023-02-10T12:00:00Z"))
	if unit != "month" || len(got) != 38 {
		t.Fatalf("months: got %d of %s", len(got), unit)
	}
	if want := (playPeriod{"2020-02-01", "2020-02-29", 0}); got[1] != want {
		t.Errorf("second month: got %v, want %v", got[1], want)
	}
}

type statsResp struct {
	Plays   int
	Unit    string
	Periods []playPeriod
	Songs   []struct {
		Song  songJSON
		Plays int
	}
	Artists []struct {
		Artist refJSON
		Plays  int
	}
	Albums []struct {
		Album albumJSON
		Plays int
	}
	Tags []struct {
		Name  string
		Plays int
	}
}

func TestAPIStats(t *testing.T) {
	l := newLibrary(t)
	var empty statsResp
	wantStatus(t, l.do(t, "GET", "/api/stats", "", &empty), 200)
	if empty.Plays != 0 || empty.Songs == nil || empty.Periods == nil {
		t.Errorf("no plays: got %+v", empty)
	}

	other := Artist{Name: "Boards of Canada"}
	l.db.Create(&other)
	roygbiv := Song{Title: "Roygbiv", ArtistID: other.ID} // on no album
	l.db.Create(&roygbiv)
	now := time.Now().UTC()
	play := func(s Song, daysAgo ...int) {
		for _, d := range daysAgo {
			l.db.Create(&Play{SongID: s.ID, CreatedAt: now.AddDate(0, 0, -d)})
		}
	}
	play(l.foil, 0, 100, 101, 102)
	play(l.montreal, 1, 2)
	play(roygbiv, 0, 1, 3)
	l.db.Create(&Play{SongID: 999, CreatedAt: now}) // a song that's gone

	summary := func(r statsResp) string {
		out := fmt.Sprint(r.Plays, " ")
		for _, s := range r.Songs {
			out += fmt.Sprint(s.Song.Title, s.Plays, " ")
		}
		for _, a := range r.Artists {
			out += fmt.Sprint(a.Artist.Name, a.Plays, " ")
		}
		for _, a := range r.Albums {
			out += fmt.Sprint(a.Album.Name, a.Plays, " ")
		}
		for _, tag := range r.Tags {
			out += fmt.Sprint(tag.Name, tag.Plays, " ")
		}
		return out
	}
	for _, tc := range []struct{ query, want string }{
		{"", "9 Foil4 Roygbiv3 Montreal2 Autechre6 Boards of Canada3 Amber6 idm4 ambient4 "},
		{"?days=30", "6 Roygbiv3 Montreal2 Foil1 Autechre3 Boards of Canada3 Amber3 idm1 ambient1 "},
	} {
		var resp statsResp
		wantStatus(t, l.do(t, "GET", "/api/stats"+tc.query, "", &resp), 200)
		// equally played tags come in id order
		if got := summary(resp); got != tc.want {
			t.Errorf("%q:\n got %s\nwant %s", tc.query, got, tc.want)
		}
		sum := 0
		for _, p := range resp.Periods {
			sum += p.Plays
		}
		if sum != resp.Plays {
			t.Errorf("%q: periods add up to %d, want %d", tc.query, sum, resp.Plays)
		}
		if tc.query != "" && (len(resp.Periods) != 30 || resp.Unit != "day") {
			t.Errorf("%q: got %d periods of a %s", tc.query, len(resp.Periods), resp.Unit)
		}
	}

	wantStatus(t, l.do(t, "GET", "/api/stats?days=0", "", nil), 400)
	wantStatus(t, l.do(t, "GET", "/api/stats?tz=Mars/Olympus", "", nil), 400)
	wantStatus(t, l.do(t, "GET", "/api/stats?tz=America/New_York", "", nil), 200)
}

func TestAPIRediscover(t *testing.T) {
	l := newLibrary(t)
	now := time.Now()
	year := func(n int) time.Time { return now.AddDate(-n, 0, -5) }
	add := func(title string, rating int, file bool, plays ...time.Time) {
		s := Song{Title: title, Rating: rating, ArtistID: l.artist.ID, AlbumID: l.album.ID}
		l.db.Create(&s)
		if file {
			l.db.Create(&File{SongID: s.ID, Filename: "a.mp3", Hash: title})
		}
		for _, p := range plays {
			l.db.Create(&Play{SongID: s.ID, CreatedAt: p})
		}
	}
	add("four, long ago", 4, true, year(3))
	add("five", 5, true, year(1))
	add("five, long ago", 5, true, year(2), year(4))
	add("played lately", 5, true, year(2), now.AddDate(0, -1, 0))
	add("never played", 5, true)
	add("three", 3, true, year(2))
	add("no file", 5, false, year(2))

	var resp struct{ Songs []songJSON }
	wantStatus(t, l.do(t, "GET", "/api/stats/rediscover", "", &resp), 200)
	if want := []string{"five, long ago", "five", "four, long ago"}; !reflect.DeepEqual(songTitles(resp.Songs), want) {
		t.Errorf("got %v, want %v", songTitles(resp.Songs), want)
	}
}

func TestAPIPlayCounts(t *testing.T) {
	l := newLibrary(t)
	now := time.Now()
	for i := range 12 {
		l.db.Create(&Play{SongID: l.foil.ID, CreatedAt: now.AddDate(0, 0, -i)})
	}

	var song songDetailJSON
	wantStatus(t, l.do(t, "GET", fmt.Sprintf("/api/songs/%d", l.foil.ID), "", &song), 200)
	if song.Plays != 12 || len(song.RecentPlays) != 10 || !song.RecentPlays[0].Equal(now) {
		t.Errorf("got %d plays, recently %v", song.Plays, song.RecentPlays)
	}
	song = songDetailJSON{}
	wantStatus(t, l.do(t, "GET", fmt.Sprintf("/api/songs/%d", l.montreal.ID), "", &song), 200)
	if song.Plays != 0 || song.RecentPlays == nil || len(song.RecentPlays) != 0 {
		t.Errorf("unplayed: got %d plays, recently %v", song.Plays, song.RecentPlays)
	}

	// lists of songs count plays too
	var album albumDetailJSON
	wantStatus(t, l.do(t, "GET", fmt.Sprintf("/api/albums/%d", l.album.ID), "", &album), 200)
	if album.Songs[0].Plays != 12 || album.Songs[1].Plays != 0 {
		t.Errorf("album: got %+v", album.Songs)
	}
	var index struct{ RecentPlays []playJSON }
	wantStatus(t, l.do(t, "GET", "/api/index", "", &index), 200)
	if index.RecentPlays[0].Song.Plays != 12 {
		t.Errorf("recent plays: got %+v", index.RecentPlays[0])
	}
}
