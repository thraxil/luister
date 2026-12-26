package main

import (
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"
)

func TestPickRatings(t *testing.T) {
	// asking for more than there are gets every song
	counts := map[int]int{0: 2, 1: 1, 5: 3}
	if got := pickRatings(counts, 10, rand.IntN); !reflect.DeepEqual(got, counts) {
		t.Errorf("got %v, want %v", got, counts)
	}
	if got := pickRatings(nil, 5, rand.IntN); len(got) != 0 {
		t.Errorf("no songs: got %v", got)
	}

	// Every value intN can return, once each: ratings come up in exact
	// proportion to their weights times how many songs have them.
	total := 2*10 + 1*4 + 3*16
	got := map[int]int{}
	for x := range total {
		for r, k := range pickRatings(counts, 1, func(n int) int {
			if n != total {
				t.Fatalf("intN(%d), want %d", n, total)
			}
			return x
		}) {
			got[r] += k
		}
	}
	if want := map[int]int{0: 20, 1: 4, 5: 48}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestRatingWeight(t *testing.T) {
	if ratingWeight(5) != 4*ratingWeight(1) {
		t.Errorf("5 stars weighs %d, 1 star %d; want four times as much", ratingWeight(5), ratingWeight(1))
	}
	if ratingWeight(0) != ratingWeight(3) {
		t.Errorf("unrated weighs %d, 3 stars %d; want the same", ratingWeight(0), ratingWeight(3))
	}
}

func TestAPIRandomFilters(t *testing.T) {
	// Foil is rated 4 and tagged ambient and idm; Montreal is unrated and
	// untagged; both have files. Unreleased has none.
	l := newLibrary(t)
	if err := NewServer(l.db).Store.SetSongTags(l.noFile.ID, []string{"ambient", "lost"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	l.db.Create(&Play{SongID: l.foil.ID, CreatedAt: now.AddDate(0, 0, -100)})
	l.db.Create(&Play{SongID: l.foil.ID, CreatedAt: now.AddDate(0, 0, -10)})

	for _, tc := range []struct {
		query string
		want  []string
	}{
		{"tag=ambient", []string{"Foil"}},
		{"tag=lost", []string{}},
		{"tag=nosuchtag", []string{}},
		{"tag=", []string{"Foil", "Montreal"}},
		{"tag=ambient&rating=0", []string{}},
		{"weighted=1", []string{"Foil", "Montreal"}},
		{"weighted=1&tag=idm", []string{"Foil"}},
		{"weighted=1&tag=lost", []string{}},
		{"notPlayedDays=7", []string{"Foil", "Montreal"}},
		{"notPlayedDays=30", []string{"Montreal"}},
		{"notPlayedDays=30&weighted=1", []string{"Montreal"}},
		{"notPlayedDays=30&tag=ambient", []string{}},
	} {
		var resp struct{ Songs []songJSON }
		wantStatus(t, l.do(t, "GET", "/api/random?n=10&"+tc.query, "", &resp), 200)
		got := songTitles(resp.Songs)
		slices.Sort(got)
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.query, got, tc.want)
		}
		for _, s := range resp.Songs {
			if s.AudioURL == "" || s.Artist.Name == "" {
				t.Errorf("%s: incomplete song %+v", tc.query, s)
			}
		}
	}

	var one struct{ Songs []songJSON }
	wantStatus(t, l.do(t, "GET", "/api/random?n=1&weighted=1", "", &one), 200)
	if len(one.Songs) != 1 {
		t.Errorf("n=1: got %v", songTitles(one.Songs))
	}

	for _, bad := range []string{"weighted=yes", "notPlayedDays=0", "notPlayedDays=x"} {
		wantStatus(t, l.do(t, "GET", "/api/random?"+bad, "", nil), 400)
	}
}
