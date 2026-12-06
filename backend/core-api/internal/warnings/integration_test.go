package warnings

// Integration tests against a real CockroachDB (CI starts one):
//
//	NSP_TEST_DATABASE_URL=postgresql://root@localhost:26257/defaultdb?sslmode=disable

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"national_security_platform/backend/core-api/internal/db"
	"national_security_platform/backend/core-api/internal/geo"
)

var dbOnce sync.Once
var dbErr error

func requireDB(t *testing.T) {
	t.Helper()
	url := os.Getenv("NSP_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("NSP_TEST_DATABASE_URL not set")
	}
	dbOnce.Do(func() {
		os.Setenv("DATABASE_URL", url)
		if dbErr = db.RunMigrations(); dbErr == nil {
			dbErr = db.InitDB()
		}
	})
	if dbErr != nil {
		t.Fatalf("database: %v", dbErr)
	}
}

func square(x0, y0, x1, y1 float64) json.RawMessage {
	return json.RawMessage(fmt.Sprintf(`{"type":"Polygon","coordinates":[[[%g,%g],[%g,%g],[%g,%g],[%g,%g],[%g,%g]]]}`, x0, y0, x1, y0, x1, y1, x0, y1, x0, y0))
}

const testCountry = "XW" // user-assigned code: never a real country

func TestWarningsLifecycle(t *testing.T) {
	requireDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	gs := geo.Store{Pool: db.Pool}
	stamp := fmt.Sprint(time.Now().UnixNano() % 1e9)
	if _, err := gs.ImportLevel1(ctx, testCountry, "test", []geo.Feature{
		{Name: "XW North " + stamp, Code: "XW-N" + stamp, Geometry: square(30, 1, 32, 2)},
		{Name: "XW South " + stamp, Code: "XW-S" + stamp, Geometry: square(30, 0, 32, 1)},
	}, true); err != nil {
		t.Fatal(err)
	}
	if _, err := gs.ImportLevel2(ctx, testCountry, "test", []geo.Feature{
		{Name: "XW Harbour " + stamp, Code: "XW-H" + stamp, Geometry: square(30, 0, 31, 1)},
		{Name: "XW Hills " + stamp, Code: "XW-L" + stamp, Geometry: square(31, 0, 32, 1)},
	}, true); err != nil {
		t.Fatal(err)
	}
	l2, err := gs.Areas(ctx, testCountry, 2, false, 0)
	if err != nil {
		t.Fatal(err)
	}
	var harbour string
	for _, a := range l2 {
		if strings.HasPrefix(a.Name, "XW Harbour "+stamp) {
			harbour = a.ID
		}
	}
	if harbour == "" {
		t.Fatalf("test district not imported: %+v", l2)
	}
	outline := square(30, 0, 32, 2)
	st := &Store{Pool: db.Pool, Tenant: "xw" + stamp, Country: testCountry, Sender: "nsp-xw",
		Outline: func(context.Context) json.RawMessage { return outline }}

	// People: one last seen in the harbour district, one elsewhere; both
	// with a phone registered for push notifications.
	inside, outside := uuid.New(), uuid.New()
	for _, u := range []struct {
		id       uuid.UUID
		lon, lat float64
	}{{inside, 30.5, 0.5}, {outside, 31.5, 1.5}} {
		if _, err := db.Pool.Exec(ctx, `INSERT INTO users (id, phone_number, role, status, last_known_location)
			VALUES ($1, $2, 'CITIZEN', 'ACTIVE', ST_SetSRID(ST_MakePoint($3, $4), 4326))`,
			u.id, fmt.Sprintf("+999%d", time.Now().UnixNano()%1e10), u.lon, u.lat); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Pool.Exec(ctx, `INSERT INTO push_tokens (token, user_id) VALUES ($1, $2)`, "tok-"+u.id.String(), u.id); err != nil {
			t.Fatal(err)
		}
	}

	w, err := st.Create(ctx, Input{Event: "Flash flooding", Severity: "Extreme", Headline: "Flash flooding: leave low ground",
		Instruction: "Move to higher ground now.", ResponseType: "Evacuate", Areas: []string{harbour}}, uuid.Nil)
	if err != nil {
		t.Fatal(err)
	}
	if w.AreaDesc != "XW Harbour "+stamp || len(Rings(w.Area)) == 0 || !strings.HasPrefix(w.Identifier, "NSP-XW") {
		t.Fatalf("warning %+v", w)
	}
	if _, err := st.Create(ctx, Input{Event: "x", Severity: "Minor", Headline: "x", Areas: []string{uuid.NewString()}}, uuid.Nil); err == nil {
		t.Fatal("an area from no country's list was accepted")
	}

	push := &fakePush{}
	var published []string
	d := &Deliverer{Pool: db.Pool, Tenant: st.Tenant, Push: push, Publish: func(s string, b []byte) error {
		published = append(published, s)
		return nil
	}}
	if n := d.Deliver(ctx, w, false); n != 1 || len(push.sent) != 1 || !strings.HasPrefix(push.sent[0], "tok-"+inside.String()) {
		t.Fatalf("pushed %d: %v", n, push.sent)
	}
	if len(published) != 1 || published[0] != Subject(st.Tenant) {
		t.Fatalf("published %v", published)
	}

	lat, lon := 0.5, 30.5
	list, err := st.List(ctx, true, true, &lat, &lon, 50)
	if err != nil || len(list) != 1 || list[0].Here == nil || !*list[0].Here {
		t.Fatalf("active warnings at the harbour: %+v %v", list, err)
	}
	lat, lon = 1.5, 31.5
	list, _ = st.List(ctx, true, true, &lat, &lon, 50)
	if len(list) != 1 || *list[0].Here {
		t.Fatalf("a place outside the area was told it is inside: %+v", list)
	}

	// Whole country, and a circle.
	whole, err := st.Create(ctx, Input{Event: "Heat", Severity: "Moderate", Headline: "Heatwave", WholeCountry: true, Status: "Exercise"}, uuid.Nil)
	if err != nil || whole.AreaDesc != "Whole country" {
		t.Fatalf("whole country: %+v %v", whole, err)
	}
	circle, err := st.Create(ctx, Input{Event: "Gas leak", Severity: "Severe", Headline: "Gas leak near the depot",
		Circle: &CircleInput{Lat: 1.5, Lon: 31.5, RadiusKM: 2}}, uuid.Nil)
	if err != nil || !strings.HasPrefix(circle.AreaDesc, "Within 2 km") {
		t.Fatalf("circle: %+v %v", circle, err)
	}
	list, _ = st.List(ctx, true, true, nil, nil, 50)
	if len(list) != 2 { // the exercise is not public
		t.Fatalf("public warnings: %d", len(list))
	}

	if c, err := st.Cancel(ctx, w.ID, uuid.Nil); err != nil || c.CancelledAt == nil {
		t.Fatalf("cancel: %+v %v", c, err)
	}
	if _, err := st.Cancel(ctx, w.ID, uuid.Nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cancelling twice: %v", err)
	}
	list, _ = st.List(ctx, true, true, nil, nil, 50)
	if len(list) != 1 || list[0].ID != circle.ID {
		t.Fatalf("after cancelling: %+v", list)
	}

	// CAP from another agency: inside the country it is kept once; outside
	// it is not kept; an update withdraws what it replaces.
	capDoc := func(id, msgType, refs, polygon string) *CAPAlert {
		a := &CAPAlert{Identifier: id, Sender: "met-" + stamp + "@example.gov", Sent: CAPTime(time.Now()), Status: "Actual",
			MsgType: msgType, Scope: "Public", References: refs,
			Info: []CAPInfo{{Category: []string{"Met"}, Event: "Storm", Urgency: "Expected", Severity: "Severe", Certainty: "Likely",
				Headline: "Storm " + id, Area: []CAPArea{{AreaDesc: "Coast", Polygon: []string{polygon}}}}}}
		return a
	}
	in := "0.2,30.2 0.2,30.8 0.8,30.8 0.8,30.2 0.2,30.2"
	far := "50.2,10.2 50.2,10.8 50.8,10.8 50.8,10.2 50.2,10.2"
	first := capDoc("S-1", "Alert", "", in)
	res, err := st.Import(ctx, first, mustMarshal(t, first), "https://met.example/cap/1", "en")
	if err != nil || !res.New || res.Warning.Source != "CAP" {
		t.Fatalf("import: %+v %v", res, err)
	}
	res, err = st.Import(ctx, first, mustMarshal(t, first), "https://met.example/cap/1", "en")
	if err != nil || res.New {
		t.Fatalf("second import of the same message: %+v %v", res, err)
	}
	outsideDoc := capDoc("S-FAR", "Alert", "", far)
	if _, err := st.Import(ctx, outsideDoc, mustMarshal(t, outsideDoc), "", "en"); !errors.Is(err, ErrNotForUs) {
		t.Fatalf("a warning for elsewhere: %v", err)
	}
	update := capDoc("S-2", "Update", first.Sender+",S-1,"+first.Sent, in)
	res, err = st.Import(ctx, update, mustMarshal(t, update), "", "en")
	if err != nil || !res.New || len(res.Cancelled) != 1 || res.Cancelled[0].Identifier != "S-1" {
		t.Fatalf("update: %+v %v", res, err)
	}
	cancelDoc := &CAPAlert{Identifier: "S-3", Sender: first.Sender, Sent: CAPTime(time.Now()), Status: "Actual", MsgType: "Cancel",
		Scope: "Public", References: first.Sender + ",S-2," + update.Sent}
	res, err = st.Import(ctx, cancelDoc, mustMarshal(t, cancelDoc), "", "en")
	if err != nil || len(res.Cancelled) != 1 || res.Cancelled[0].Identifier != "S-2" {
		t.Fatalf("cancel: %+v %v", res, err)
	}
}
