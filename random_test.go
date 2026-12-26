package main

import (
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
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

func TestPickWeightedAlbum(t *testing.T) {
	// averaging 1 star, 3 and 5: weights 4, 10 and 16, whatever their sizes
	albums := []albumRatings{{1, 10, 10}, {2, 3, 1}, {3, 10, 2}}
	got := make([]int, len(albums))
	for x := range 30 {
		got[pickWeightedAlbum(albums, (float64(x)+0.5)/30)]++
	}
	if want := []int{4, 10, 16}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestAPIRandomAlbum(t *testing.T) {
	// Amber has Foil (track 1, rated 4, tagged) and Montreal (2, unrated).
	// Add a track with no file, which is never picked, and songs that
	// aren't on a real album: one on a blank-named album, one on none.
	l := newLibrary(t)
	l.db.Create(&Song{Title: "Silverside", Track: 3, ArtistID: l.artist.ID, AlbumID: l.album.ID})
	blank := Album{Name: " ", ArtistID: l.artist.ID}
	l.db.Create(&blank)
	for _, albumID := range []int{blank.ID, 0} {
		loose := Song{Title: "Loose", Rating: 2, ArtistID: l.artist.ID, AlbumID: albumID}
		l.db.Create(&loose)
		l.db.Create(&File{SongID: loose.ID, Filename: "loose.mp3", Hash: "123"})
	}
	l.db.Create(&Play{SongID: l.foil.ID, CreatedAt: time.Now().AddDate(0, 0, -10)})

	pick := func(query string) []string {
		t.Helper()
		var resp struct{ Songs []songJSON }
		wantStatus(t, l.do(t, "GET", "/api/random/album?"+query, "", &resp), 200)
		for _, s := range resp.Songs {
			if s.AudioURL == "" || s.Artist.Name == "" || s.Album.Name == "" {
				t.Errorf("%s: incomplete song %+v", query, s)
			}
		}
		return songTitles(resp.Songs)
	}
	for _, tc := range []struct {
		query string
		want  []string
	}{
		{"", []string{"Foil", "Montreal"}},
		{"weighted=1", []string{"Foil", "Montreal"}},
		{"rating=0", []string{"Montreal"}},
		{"rating=4", []string{"Foil"}},
		{"rating=2", []string{}},
		{"tag=ambient", []string{"Foil"}},
		{"tag=ambient&rating=0", []string{}},
		{"notPlayedDays=30", []string{"Montreal"}},
	} {
		if got := pick(tc.query); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%q: got %v, want %v", tc.query, got, tc.want)
		}
	}

	// with a second album, each pick is one or the other, never a mix
	other := Album{Name: "Tri Repetae", ArtistID: l.artist.ID}
	l.db.Create(&other)
	for i, title := range []string{"Dael", "Clipper"} {
		song := Song{Title: title, Track: i + 1, Rating: 5, ArtistID: l.artist.ID, AlbumID: other.ID}
		l.db.Create(&song)
		l.db.Create(&File{SongID: song.ID, Filename: title + ".mp3", Hash: title})
	}
	seen := map[string]bool{}
	for range 100 {
		seen[strings.Join(pick(""), ",")] = true
	}
	if want := map[string]bool{"Foil,Montreal": true, "Dael,Clipper": true}; !reflect.DeepEqual(seen, want) {
		t.Errorf("got %v, want %v", seen, want)
	}

	for _, bad := range []string{"rating=6", "weighted=yes", "notPlayedDays=0"} {
		wantStatus(t, l.do(t, "GET", "/api/random/album?"+bad, "", nil), 400)
	}
}
