// Command geo-import loads a country's administrative areas, so its
// deployment shows its own regions and districts (or states and LGAs,
// counties and sub-counties) on the map, in reports and in safety scores.
//
// Every country already has a built-in outline and map view; this adds the
// areas inside it, from geoBoundaries (open licences, gbOpen release) or from
// the country's own official GeoJSON files:
//
//	geo-import -country GH -level 1          # regions, from geoBoundaries
//	geo-import -country GH -level 2          # districts (after level 1)
//	geo-import -country GH -all              # outline, regions and districts
//	geo-import -country GH -level 1 -file regions.geojson -source "Ghana Statistical Service"
//	geo-import -country GH -level 0 -file ghana.geojson   # official national outline
//
// It reads DATABASE_URL and runs the migrations first. Areas already in the
// database with the same code or name are updated in place; the country's
// other areas of that level are retired unless -keep is given.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"national_security_platform/backend/core-api/internal/db"
	"national_security_platform/backend/core-api/internal/geo"
)

const defaultURL = "https://media.githubusercontent.com/media/wmgeolab/geoBoundaries/main/releaseData/gbOpen/{ISO3}/ADM{LEVEL}/geoBoundaries-{ISO3}-ADM{LEVEL}_simplified.geojson"

func main() {
	country := flag.String("country", os.Getenv("NSP_COUNTRY"), "ISO 3166-1 code of the country (alpha-2 or alpha-3)")
	level := flag.Int("level", 1, "0 = national outline, 1 = first level (states, regions), 2 = second level (LGAs, districts)")
	all := flag.Bool("all", false, "load levels 0, 1 and 2 from geoBoundaries")
	file := flag.String("file", "", "GeoJSON file to load instead of downloading from geoBoundaries")
	url := flag.String("url", envOr("NSP_GEO_URL", defaultURL), "download address; {ISO3} and {LEVEL} are filled in")
	source := flag.String("source", "", "name of the source, shown with the map (default: geoboundaries or the file name)")
	nameField := flag.String("name-field", "", "property holding the area name (default: try shapeName, ADMn_EN, NAME_n, name)")
	codeField := flag.String("code-field", "", "property holding the area code (default: try shapeISO, ADMn_PCODE, GID_n, shapeID)")
	keep := flag.Bool("keep", false, "keep the country's other areas of this level instead of retiring them")
	flag.Parse()

	c, ok := geo.Lookup(*country)
	if !ok {
		log.Fatalf("unknown country %q: give an ISO 3166-1 code such as GH or GHA", *country)
	}
	if *all && *file != "" {
		log.Fatal("-all downloads from geoBoundaries; give -level with -file")
	}
	if err := db.InitDB(); err != nil {
		log.Fatalf("database: %v", err)
	}
	if err := db.RunMigrations(); err != nil {
		log.Fatalf("migrations: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	store := geo.Store{Pool: db.Pool}

	levels := []int{*level}
	if *all {
		levels = []int{0, 1, 2}
	}
	for _, lv := range levels {
		raw, src, err := read(c, lv, *file, *url, *source)
		if err != nil {
			if *all && lv == 2 {
				log.Printf("%s level 2: %v (skipped: geoBoundaries has no second level for every country)", c.Name, err)
				continue
			}
			log.Fatalf("%s level %d: %v", c.Name, lv, err)
		}
		features, err := geo.ParseFeatures(raw, lv, *nameField, *codeField)
		if err != nil {
			log.Fatalf("%s level %d: %v", c.Name, lv, err)
		}
		switch lv {
		case 0:
			if err := store.SetOutline(ctx, c.ISO2, src, features); err != nil {
				log.Fatalf("%s outline: %v", c.Name, err)
			}
			fmt.Printf("%s: national outline loaded from %s\n", c.Name, src)
		case 1, 2:
			imp := store.ImportLevel1
			if lv == 2 {
				imp = store.ImportLevel2
			}
			res, err := imp(ctx, c.ISO2, src, features, !*keep)
			if err != nil {
				log.Fatalf("%s level %d: %v", c.Name, lv, err)
			}
			l := geo.AdminLabels(c.ISO2)
			name := l.Level1Plural
			if lv == 2 {
				name = l.Level2Plural
			}
			fmt.Printf("%s: %d %s from %s (%d new, %d updated, %d retired)\n", c.Name, res.Added+res.Updated, strings.ToLower(name), src, res.Added, res.Updated, res.Retired)
		default:
			log.Fatalf("level must be 0, 1 or 2")
		}
	}
}

func read(c *geo.Country, level int, file, urlTemplate, source string) ([]byte, string, error) {
	if file != "" {
		raw, err := os.ReadFile(file)
		if source == "" {
			source = "file:" + file[strings.LastIndex(file, "/")+1:]
		}
		return raw, source, err
	}
	u := strings.NewReplacer("{ISO3}", c.ISO3, "{LEVEL}", fmt.Sprint(level)).Replace(urlTemplate)
	if source == "" {
		source = "geoboundaries"
	}
	client := &http.Client{Timeout: 5 * time.Minute}
	resp, err := client.Get(u)
	if err != nil {
		return nil, source, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, source, fmt.Errorf("%s: %s", u, resp.Status)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 512<<20))
	return raw, source, err
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
