package main

import (
	"bytes"
	"encoding/csv"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/dhowden/tag"
	"github.com/gorilla/mux"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/prometheus/client_golang/prometheus/promhttp"
)

var HakmesBase string

func main() {
	var imp = flag.Bool("import", false, "import from csv")
	var str = flag.Bool("strip", false, "strip nulls")
	var debug = flag.Bool("debug", false, "log every SQL statement")
	flag.Parse()

	dbaddr, ok := os.LookupEnv("LUISTER_DB_URL")
	if !ok {
		log.Fatal("Required LUISTER_DB_URL not set")
	}

	hakmesBase, ok := os.LookupEnv("LUISTER_HAKMES_BASE")
	if !ok {
		log.Fatal("Required LUISTER_HAKMES_BASE not set")
	}
	HakmesBase = hakmesBase

	// Albums with no artist have artist_id 0, so AutoMigrate must not add the
	// albums->artists foreign key (it fails on those rows and luister won't start).
	db, err := gorm.Open(postgres.Open(dbaddr), &gorm.Config{
		DisableForeignKeyConstraintWhenMigrating: true,
	})
	if err != nil {
		log.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		log.Fatal(err)
	}
	defer func() {
		_ = sqlDB.Close()
	}()

	err = migrate(db)
	if err != nil {
		log.Fatal(err)
	}
	if *debug {
		db = db.Debug()
	}
	if *imp {
		importcsv(db)
		return
	}
	if *str {
		stripnulls(db)
		return
	}

	s := Server{DB: db, Store: &DBStore{DB: db}}
	r := mux.NewRouter()
	r.HandleFunc("/", s.IndexHandler)
	r.HandleFunc("/vue/", s.VueHandler)
	r.HandleFunc("/s/{song}/", s.SongHandler).Methods("GET")
	r.HandleFunc("/s/{song}/", s.EditSongHandler).Methods("POST")
	r.HandleFunc("/s/{song}/tag/", s.TagSongHandler).Methods("POST")
	r.HandleFunc("/p/{song}/", s.PlayHandler).Methods("POST")
	r.HandleFunc("/r/{song}/", s.RatingHandler).Methods("POST")
	r.HandleFunc("/al/{album}/", s.AlbumHandler).Methods("GET")
	r.HandleFunc("/al/{album}/", s.EditAlbumHandler).Methods("POST")
	r.HandleFunc("/ar/{artist}/", s.ArtistHandler).Methods("GET")
	r.HandleFunc("/ar/{artist}/", s.EditArtistHandler).Methods("POST")
	r.HandleFunc("/t/{tag}/", s.TagHandler)
	r.HandleFunc("/t/", s.TagsHandler)
	r.HandleFunc("/ar/", s.ArtistsHandler)
	r.HandleFunc("/search/", s.SearchHandler)
	r.HandleFunc("/random/", s.RandomHandler)

	r.HandleFunc("/api/tags/", s.TagsAPIHandler)
	r.HandleFunc("/api/tags/{tag}/", s.TagAPIHandler)
	r.HandleFunc("/api/random/", s.SingleRandomHandler)
	r.HandleFunc("/api/randomPlaylist/", s.RandomPlaylistHandler)
	r.HandleFunc("/api/recentlyPlayed/", s.RecentlyPlayedAPIHandler)

	r.PathPrefix("/dist/").Handler(http.StripPrefix("/dist/", http.FileServer(http.Dir("./frontend/dist/"))))
	r.Handle("/metrics", promhttp.Handler())

	log.Fatal(http.ListenAndServe(":8009", r))
}

func migrate(db *gorm.DB) error {
	err := db.AutoMigrate(
		&Artist{},
		&Year{},
		&Album{},
		&Song{},
		&File{},
		&Play{},
		&Tag{},
	)
	if err != nil {
		return err
	}
	if err := ensureUniqueNames(db); err != nil {
		return err
	}

	fmt.Println("migrated")
	return nil
}

// ensureUniqueNames merges artists and tags that share a name, then adds
// unique indexes on those names. Merging is what renaming one of them to the
// other's name would do. A failed index creation (eg. a name too long for a
// btree index) is logged rather than stopping luister from starting.
func ensureUniqueNames(db *gorm.DB) error {
	if err := dedupe(db, &Artist{}, mergeArtist); err != nil {
		return fmt.Errorf("merging duplicate artists: %w", err)
	}
	if err := dedupe(db, &Tag{}, mergeTag); err != nil {
		return fmt.Errorf("merging duplicate tags: %w", err)
	}
	for _, stmt := range []string{
		"CREATE UNIQUE INDEX IF NOT EXISTS idx_artists_name ON artists (name)",
		"CREATE UNIQUE INDEX IF NOT EXISTS idx_tags_name ON tags (name)",
	} {
		if err := db.Exec(stmt).Error; err != nil {
			log.Printf("could not create unique index (%s): %v", stmt, err)
		}
	}
	return nil
}

// dedupe merges every group of rows of model with the same name into the row
// with the lowest id.
func dedupe(db *gorm.DB, model any, merge func(tx *gorm.DB, from, to int) error) error {
	var names []string
	err := db.Model(model).Group("name").Having("count(*) > 1").Pluck("name", &names).Error
	if err != nil {
		return err
	}
	for _, name := range names {
		err := db.Transaction(func(tx *gorm.DB) error {
			var ids []int
			if err := tx.Model(model).Where("name = ?", name).Order("id").Pluck("id", &ids).Error; err != nil {
				return err
			}
			for _, id := range ids[1:] {
				if err := merge(tx, id, ids[0]); err != nil {
					return err
				}
			}
			log.Printf("merged %d duplicates of %q into id %d", len(ids)-1, name, ids[0])
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func stripnulls(db *gorm.DB) {
	// song titles
	var songs []Song
	db.Find(&songs)
	for idx, song := range songs {
		trimmed := strings.Trim(song.Title, "\x00")
		if trimmed != song.Title {
			fmt.Printf("fixing song [%d]: %s (%X)\n", idx, song.Title, song.Title)
			if _, err := song.UpdateTitle(db, trimmed); err != nil {
				log.Printf("failed to fix song %d: %v", song.ID, err)
			}

		}
	}
	// albums
	var albums []Album
	db.Find(&albums)
	for idx, album := range albums {
		trimmed := strings.Trim(album.Name, "\x00")
		if trimmed != album.Name {
			fmt.Printf("fixing album [%d]: %s (%X)\n", idx, album.Name, album.Name)
			if _, err := album.UpdateName(db, trimmed); err != nil {
				log.Printf("failed to fix album %d: %v", album.ID, err)
			}
		}
	}

	// artists
	var artists []Artist
	db.Find(&artists)
	for idx, artist := range artists {
		trimmed := strings.Trim(artist.Name, "\x00")
		if trimmed != artist.Name {
			fmt.Printf("fixing artist [%d]: %s (%X)\n", idx, artist.Name, artist.Name)
			if _, err := artist.UpdateName(db, trimmed); err != nil {
				log.Printf("failed to fix artist %d: %v", artist.ID, err)
			}
		}
	}

}

func importcsv(db *gorm.DB) {
	// if an "import.csv" file exists, import from it
	if _, err := os.Stat("import.csv"); os.IsNotExist(err) {
		fmt.Println("no file to import")
	}
	fmt.Println("importing from import.csv...")
	file, err := os.Open("import.csv")
	if err != nil {
		log.Fatal(err)
	}
	r := csv.NewReader(file)
	for {
		record, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			log.Fatal(err)
		}
		filename := record[0]
		sha1 := record[1]
		size := record[2]

		// don't care about CAP
		importFile(db, filename, sha1, size)
	}

	fmt.Println("done importing from import.csv")
}

func importFile(db *gorm.DB, filename, sha1 string, size string) {
	// skip if we already have this file
	var cnt int64
	db.Model(&File{}).Where("filename = ?", filename).Or("hash = ?", sha1).Count(&cnt)
	if cnt > 0 {
		fmt.Println("already have it")
		return
	}
	ext := filepath.Ext(filename)
	// skip some obvious/common non music files
	if ext == ".nfo" || ext == ".jpg" || ext == ".jpeg" || ext == ".sfv" || ext == ".m3u" || ext == ".txt" || ext == ".ini" {
		return
	}
	// get the file from hakmes
	url := hakmesURL(sha1, ext)
	data, err := getFromHakmes(url)
	if err != nil {
		fmt.Println("failed to retrieve file from hakmes", err)
		return
	}

	// parse out id3 tags
	dreader := bytes.NewReader(data)
	fmt.Println(filename, url)
	m, err := tag.ReadFrom(dreader)
	if err != nil {
		fmt.Println("failed to read tags", err)
		return
	}
	fmt.Println("----------------")
	fmt.Println("Format", m.Format())
	fmt.Println("FileType", m.FileType())
	fmt.Println("Title", m.Title())
	fmt.Println("Album", m.Album())
	fmt.Println("Artist", m.Artist())
	fmt.Println("Year", m.Year())
	track, _ := m.Track()
	disc, _ := m.Disc()
	fmt.Println("Track", track)
	fmt.Println("Disc", disc)

	// insert record(s) into DB

	var year Year
	db.FirstOrCreate(&year, Year{Year: fmt.Sprintf("%d", m.Year())})

	var artist Artist
	db.FirstOrCreate(&artist, Artist{Name: m.Artist()})

	var album Album
	db.FirstOrCreate(&album, Album{Name: m.Album(), Year: year, ArtistID: artist.ID})

	var song Song
	db.FirstOrCreate(&song, Song{
		Title:    m.Title(),
		ArtistID: artist.ID,
		AlbumID:  album.ID,
		Year:     year,
		Track:    track,
	})

	i, err := strconv.Atoi(size)
	if err != nil {
		i = 0
	}
	var file File
	db.FirstOrCreate(&file, File{
		SongID:   song.ID,
		Filename: filename,
		Format:   string(m.Format()),
		Filetype: string(m.FileType()),
		Hash:     sha1,
		Filesize: i,
	})
}

func hakmesURL(sha1, ext string) string {
	return HakmesBase + "/file/" + sha1 + "/file" + ext
}

func getFromHakmes(url string) ([]byte, error) {
	c := http.Client{}
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}

	resp, err := c.Do(req)

	if err != nil {
		return nil, err
	}
	if resp.Status != "200 OK" {
		return nil, errors.New("404, probably")
	}
	b, _ := io.ReadAll(resp.Body)
	return b, nil
}
