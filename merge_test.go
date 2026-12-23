package main

import (
	"context"
	"reflect"
	"strconv"
	"testing"
	"time"

	"gorm.io/gorm"
)

func artistNames(t *testing.T, db *gorm.DB) []string {
	t.Helper()
	var names []string
	if err := db.Model(&Artist{}).Order("id").Pluck("name", &names).Error; err != nil {
		t.Fatal(err)
	}
	return names
}

func TestMergeDuplicateArtists(t *testing.T) {
	undone := time.Now()
	for _, c := range []struct {
		name    string
		artists []Artist // ids are 1, 2, 3...; artist n has n songs
		undone  *MetadataChange
		want    []string
	}{
		{"the same id, keeping the one with most songs", []Artist{{Name: "Fall", MBArtistID: "a"}, {Name: "The Fall", MBArtistID: "a"}}, nil, []string{"The Fall"}},
		{"unmatched, by case and spacing", []Artist{{Name: "Ken Mode", MBArtistID: "a"}, {Name: "KEN  mode "}, {Name: "KenMode"}}, nil, []string{"Ken Mode"}},
		{"not by The", []Artist{{Name: "The Darkness", MBArtistID: "a"}, {Name: "Darkness"}}, nil, []string{"The Darkness", "Darkness"}},
		{"not by punctuation", []Artist{{Name: "Sun O)))", MBArtistID: "a"}, {Name: "Sun O"}}, nil, []string{"Sun O)))", "Sun O"}},
		{"neither matched", []Artist{{Name: "Isis"}, {Name: "ISIS"}}, nil, []string{"Isis", "ISIS"}},
		{"different ids", []Artist{{Name: "Isis", MBArtistID: "a"}, {Name: "ISIS", MBArtistID: "b"}}, nil, []string{"Isis", "ISIS"}},
		{"a name two artists have", []Artist{{Name: "Isis", MBArtistID: "a"}, {Name: "ISIS", MBArtistID: "b"}, {Name: "isis"}}, nil, []string{"Isis", "ISIS", "isis"}},
		{"unmatched, by the name of one of several", []Artist{{Name: "Fall", MBArtistID: "a"}, {Name: "The Fall", MBArtistID: "a"}, {Name: "FALL"}}, nil, []string{"The Fall"}},
		{"vague names", []Artist{{Name: "Unknown", MBArtistID: "a"}, {Name: "unknown"}, {Name: ""}, {Name: " "}}, nil, []string{"Unknown", "unknown", "", " "}},
		{"renaming it was undone", []Artist{{Name: "Isis", MBArtistID: "a"}, {Name: "ISIS"}},
			&MetadataChange{Kind: "artist", ObjectID: 2, Field: "name", OldValue: "ISIS", NewValue: "Isis", UndoneAt: &undone}, []string{"Isis", "ISIS"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			db := SetupTestDB(t)
			songs := 0
			for i, a := range c.artists {
				a.ID = i + 1
				db.Create(&a)
				for range a.ID {
					db.Create(&Song{Title: "x", ArtistID: a.ID})
					songs++
				}
			}
			if c.undone != nil {
				db.Create(c.undone)
			}
			planned, err := countDuplicates(db)
			if err != nil {
				t.Fatal(err)
			}
			n, err := mergeDuplicates(context.Background(), db)
			if err != nil {
				t.Fatal(err)
			}
			if got := artistNames(t, db); !reflect.DeepEqual(got, c.want) {
				t.Errorf("left with %q, want %q", got, c.want)
			}
			if n != len(c.artists)-len(c.want) || planned != n {
				t.Errorf("merged %d, planned %d", n, planned)
			}
			// no song is left without its artist
			if got := count(t, db, &Song{}, "artist_id IN (SELECT id FROM artists)"); got != int64(songs) {
				t.Errorf("%d of %d songs have an artist", got, songs)
			}
			if left, _ := countDuplicates(db); left != 0 {
				t.Errorf("%d duplicates left", left)
			}
		})
	}
}

func TestMergeDuplicateAlbums(t *testing.T) {
	l := newCelestialLibrary(t, "Celestial")
	matched := Artist{ID: bigID + 800, Name: "Isis", MBArtistID: isisMBID}
	l.db.Create(&matched)
	// one release group: on ISIS (with 11 songs), on Isis, and by someone else
	l.db.Model(&Album{}).Where("id = ?", l.album.ID).Update("mb_release_group_id", "rg")
	copied := Album{ID: bigID + 801, Name: "Celestial (Tour Edition)", ArtistID: matched.ID, MBReleaseGroupID: "rg"}
	l.db.Create(&copied)
	song := Song{ID: bigID + 802, Title: "Glisten", ArtistID: matched.ID, AlbumID: copied.ID}
	l.db.Create(&song)
	other := Artist{ID: bigID + 803, Name: "Neurosis"}
	l.db.Create(&other)
	theirs := Album{ID: bigID + 804, Name: "Celestial", ArtistID: other.ID, MBReleaseGroupID: "rg"}
	l.db.Create(&theirs)
	// the same name isn't enough: matching by songs told them apart
	unmatched := Album{ID: bigID + 805, Name: "Celestial", ArtistID: matched.ID}
	l.db.Create(&unmatched)

	n, err := mergeDuplicates(context.Background(), l.db)
	if err != nil || n != 2 {
		t.Fatalf("merged %d, %v", n, err)
	}
	// ISIS joined Isis, which brought the two albums together
	var albums []int
	l.db.Model(&Album{}).Order("id").Pluck("id", &albums)
	if want := []int{l.album.ID, theirs.ID, unmatched.ID}; !reflect.DeepEqual(albums, want) {
		t.Errorf("albums %v, want %v", albums, want)
	}
	if n := count(t, l.db, &Song{}, "album_id = ? AND artist_id = ?", l.album.ID, matched.ID); n != 12 {
		t.Errorf("%d songs on the album, want 12", n)
	}
	if id, err := survivingAlbum(l.db, copied.ID); err != nil || id != l.album.ID {
		t.Errorf("survivingAlbum: %d, %v", id, err)
	}

	// both are on the changes page, under the artist, and say what went
	api, _ := enrichServer(t, l, nil)
	var p changesPage
	wantStatus(t, api.do(t, "GET", "/api/changes?artist="+strconv.Itoa(matched.ID), "", &p), 200)
	got := map[string]string{}
	for _, c := range p.Changes {
		got[c.Kind+" "+c.OldValue] = c.SourceURL
		if c.Field != "merged_into" || c.Undoable || c.Reason == "" || (c.Album != nil) != (c.Kind == "album") {
			t.Errorf("change %+v", c)
		}
	}
	want := map[string]string{
		"artist ISIS":                    "https://musicbrainz.org/artist/" + isisMBID,
		"album Celestial (Tour Edition)": "https://musicbrainz.org/release-group/rg",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("changes %v, want %v", got, want)
	}
}

func TestEnrichMergesAtTheEnd(t *testing.T) {
	l := newCelestialLibrary(t, "Celestial")
	// ISIS will be matched, and renamed Isis; isis has nothing that can be
	dup := Artist{ID: bigID + 900, Name: "isis"}
	l.db.Create(&dup)
	mb, _ := newTestMusicBrainz(t, &fakeMusicBrainz{search: "search-isis-celestial.json", release: "release-isis-celestial.json"})
	api, job := enrichServer(t, l, mb)

	// the limit is for lookups only
	var st enrichStatusJSON
	wantStatus(t, api.do(t, "POST", "/api/enrich", `{"limit": 1}`, nil), 202)
	job.Wait()
	wantStatus(t, api.do(t, "GET", "/api/enrich", "", &st), 200)
	if st.Done != 1 || st.Merged != 1 || st.Duplicates != 0 || st.Error != "" {
		t.Errorf("got %+v", st)
	}
	if got := artistNames(t, l.db); !reflect.DeepEqual(got, []string{"Isis"}) {
		t.Errorf("artists %q", got)
	}

	// with nothing to look up, a run still merges
	l.db.Create(&Artist{ID: bigID + 901, Name: "I s i s"})
	wantStatus(t, api.do(t, "GET", "/api/enrich", "", &st), 200)
	if st.Remaining != 0 || st.Duplicates != 1 {
		t.Errorf("before: %+v", st)
	}
	wantStatus(t, api.do(t, "POST", "/api/enrich", `{}`, nil), 202)
	job.Wait()
	wantStatus(t, api.do(t, "GET", "/api/enrich", "", &st), 200)
	if st.Merged != 1 || st.Changes != 1 || st.Duplicates != 0 {
		t.Errorf("after: %+v", st)
	}
}
