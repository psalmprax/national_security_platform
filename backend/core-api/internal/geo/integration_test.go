package geo

// Integration test against a real CockroachDB. It runs when the environment
// names one (CI starts it in a container):
//
//	NSP_TEST_DATABASE_URL=postgresql://root@localhost:26257/defaultdb?sslmode=disable

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"national_security_platform/backend/core-api/internal/db"
	"national_security_platform/backend/core-api/internal/models"
)

func requireDB(t *testing.T) Store {
	t.Helper()
	url := os.Getenv("NSP_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("NSP_TEST_DATABASE_URL not set")
	}
	os.Setenv("DATABASE_URL", url)
	if err := db.RunMigrations(); err != nil {
		t.Fatalf("migrations: %s", strings.Join(strings.Fields(err.Error()), " "))
	}
	if db.Pool == nil {
		if err := db.InitDB(); err != nil {
			t.Fatalf("database: %v", err)
		}
	}
	return Store{Pool: db.Pool}
}

func square(w, s, e, n float64) string {
	return fmt.Sprintf(`{"type":"Polygon","coordinates":[[[%g,%g],[%g,%g],[%g,%g],[%g,%g],[%g,%g]]]}`, w, s, e, s, e, n, w, n, w, s)
}

// A made-up country with two regions side by side and three districts.
const testCountry = "ZT"

func TestCountryAreasEndToEnd(t *testing.T) {
	st := requireDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	regions := []Feature{
		{Name: "West Region", Code: "ZT-W", Geometry: []byte(square(10, 10, 11, 11))},
		{Name: "East Region", Code: "ZT-E", Geometry: []byte(`{"type":"MultiPolygon","coordinates":[[[[11,10],[12,10],[12,11],[11,11],[11,10]]],[[[12.5,10],[12.7,10],[12.7,10.2],[12.5,10.2],[12.5,10]]]]}`)},
		{Name: "Old Region", Code: "ZT-O", Geometry: []byte(square(20, 20, 21, 21))},
	}
	res, err := st.ImportLevel1(ctx, testCountry, "test", regions, true)
	if err != nil {
		t.Fatalf("level 1: %v", err)
	}
	if res.Added+res.Updated != 3 {
		t.Fatalf("level 1 result %+v", res)
	}
	// Importing again replaces: Old Region is dropped from the new set.
	res, err = st.ImportLevel1(ctx, testCountry, "test", regions[:2], true)
	if err != nil || res.Updated != 2 || res.Retired != 1 {
		t.Fatalf("re-import: %+v %v", res, err)
	}

	districts := []Feature{
		{Name: "Riverside", Geometry: []byte(square(10, 10, 10.5, 11))},
		{Name: "Hilltop", Geometry: []byte(square(10.5, 10, 11, 11))},
		{Name: "Harbour", Geometry: []byte(square(11, 10, 12, 11))},
	}
	if _, err := st.ImportLevel2(ctx, testCountry, "test", districts, true); err != nil {
		t.Fatalf("level 2: %v", err)
	}

	l1, err := st.Areas(ctx, testCountry, 1, true, 0.01)
	if err != nil || strings.Join(SortedNames(l1), ",") != "East Region,West Region" {
		t.Fatalf("level 1 areas %v %v", SortedNames(l1), err)
	}
	for _, a := range l1 {
		if a.Center == nil || len(a.Geometry) == 0 || a.Source != "test" {
			t.Fatalf("%s has no centre or outline: %+v", a.Name, a)
		}
		if _, err := BoundsOf(a.Geometry); err != nil {
			t.Fatalf("%s outline unreadable: %v (%s)", a.Name, err, a.Geometry)
		}
	}
	l2, err := st.Areas(ctx, testCountry, 2, false, 0)
	if err != nil || len(l2) != 3 {
		t.Fatalf("level 2 areas %+v %v", l2, err)
	}
	parent := map[string]string{}
	for _, a := range l2 {
		parent[a.Name] = a.ParentName
		if a.Geometry != nil {
			t.Fatalf("geometry sent when not asked for")
		}
	}
	if parent["Riverside"] != "West Region" || parent["Hilltop"] != "West Region" || parent["Harbour"] != "East Region" {
		t.Fatalf("districts placed in %v", parent)
	}

	// Registration only accepts this country's areas, the second inside the first.
	var west, east, riverside string
	for _, a := range l1 {
		if a.Name == "West Region" {
			west = a.ID
		} else {
			east = a.ID
		}
	}
	for _, a := range l2 {
		if a.Name == "Riverside" {
			riverside = a.ID
		}
	}
	if err := st.CheckAreas(ctx, testCountry, west, riverside); err != nil {
		t.Fatalf("valid areas refused: %v", err)
	}
	if err := st.CheckAreas(ctx, testCountry, "", ""); err != nil {
		t.Fatalf("no areas refused: %v", err)
	}
	if st.CheckAreas(ctx, testCountry, east, riverside) == nil {
		t.Fatal("a district accepted under the wrong region")
	}
	if st.CheckAreas(ctx, "NG", west, "") == nil {
		t.Fatal("another country's region accepted")
	}

	sum, err := st.Summary(ctx, testCountry)
	if err != nil || sum.Level1 != 2 || sum.Level2 != 3 || strings.Join(sum.Sources, ",") != "test" {
		t.Fatalf("summary %+v %v", sum, err)
	}
	// Nigeria's seeded areas stay Nigeria's and are not mixed in.
	if ng, err := st.Summary(ctx, "NG"); err != nil || ng.Level1 == 0 {
		t.Fatalf("Nigeria summary %+v %v", ng, err)
	}

	if err := st.SetOutline(ctx, testCountry, "test survey", []Feature{{Geometry: []byte(square(10, 10, 11, 11))}, {Geometry: []byte(square(11, 10, 12.7, 11))}}); err != nil {
		t.Fatalf("outline: %v", err)
	}
	outline, src, err := st.Outline(ctx, testCountry)
	if err != nil || src != "test survey" {
		t.Fatalf("outline %s %v", src, err)
	}
	if b, err := BoundsOf(outline); err != nil || b != [4]float64{10, 10, 12.7, 11} {
		t.Fatalf("outline bounds %v %v", b, err)
	}

	var scored int
	if err := st.Pool.QueryRow(ctx, `SELECT count(*) FROM lga_safety_scores WHERE country = $1`, testCountry).Scan(&scored); err != nil || scored != 3 {
		t.Fatalf("safety scores for %d districts (%v), want 3", scored, err)
	}

	// Incidents get their place names from this country's areas.
	user := uuid.New()
	if _, err := st.Pool.Exec(ctx, `INSERT INTO users (id, phone_number, full_name, role, clearance_level, status)
		VALUES ($1, $2, 'Geo test', 'CITIZEN', 'UNCLASSIFIED', 'ACTIVE')`, user, fmt.Sprintf("+999%09d", time.Now().UnixNano()%1e9)); err != nil {
		t.Fatalf("user: %v", err)
	}
	inside := &models.Alert{ID: uuid.New(), UserID: user, Status: "PENDING", PriorityClass: "ROUTINE", Latitude: 10.5, Longitude: 11.5,
		LocationSource: "GPS", ImpactRadiusMeters: 100, AlertType: "THEFT", ClassificationLevel: "UNCLASSIFIED"}
	nearCoast := &models.Alert{ID: uuid.New(), UserID: user, Status: "PENDING", PriorityClass: "ROUTINE", Latitude: 10.5, Longitude: 9.95,
		LocationSource: "GPS", ImpactRadiusMeters: 100, AlertType: "THEFT", ClassificationLevel: "UNCLASSIFIED"}
	unknown := &models.Alert{ID: uuid.New(), UserID: user, Status: "PENDING", PriorityClass: "ROUTINE",
		LocationSource: "UNKNOWN", ImpactRadiusMeters: 100, AlertType: "THEFT", ClassificationLevel: "UNCLASSIFIED"}
	for _, a := range []*models.Alert{inside, nearCoast, unknown} {
		if err := db.CreateAlert(ctx, a); err != nil {
			t.Fatalf("alert: %v", err)
		}
	}
	defer st.Pool.Exec(context.Background(), `DELETE FROM alerts WHERE user_id = $1`, user)

	prev := db.AreaCountry
	db.AreaCountry = testCountry
	defer func() { db.AreaCountry = prev }()
	alerts, err := db.GetRecentAlerts(ctx, 200, "TOP_SECRET")
	if err != nil {
		t.Fatalf("recent alerts: %v", err)
	}
	got := map[uuid.UUID]models.Alert{}
	for _, a := range alerts {
		got[a.ID] = a
	}
	place := func(a models.Alert) string { return *a.LGAName + " / " + *a.StateName }
	if a, ok := got[inside.ID]; !ok || place(a) != "Harbour / East Region" {
		t.Fatalf("inside: %v %v", ok, a)
	}
	// 5 km off the west coast: the nearest district and region within 25 km.
	if a := got[nearCoast.ID]; place(a) != "Riverside / West Region" {
		t.Fatalf("near the coast: %s", place(a))
	}
	if a := got[unknown.ID]; a.LocationSource != "UNKNOWN" || a.Latitude != 0 || place(a) != "Unknown / Unknown" {
		t.Fatalf("no position: %s %s %v", a.LocationSource, place(a), a.Latitude)
	}
	var stored *string
	if err := st.Pool.QueryRow(ctx, `SELECT ST_AsText(location) FROM alerts WHERE id = $1`, unknown.ID).Scan(&stored); err != nil || stored != nil {
		t.Fatalf("an incident with no position was stored at %v (%v)", stored, err)
	}
}
