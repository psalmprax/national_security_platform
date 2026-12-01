package warnings

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

// A CAP 1.2 message as a meteorological agency publishes it (shaped on the
// standard's own examples).
const metAlert = `<?xml version="1.0" encoding="UTF-8"?>
<alert xmlns="urn:oasis:names:tc:emergency:cap:1.2">
  <identifier>GMet-2026-1201-001</identifier>
  <sender>warnings@meteo.example.gov</sender>
  <sent>2026-12-01T10:00:00-00:00</sent>
  <status>Actual</status>
  <msgType>Alert</msgType>
  <scope>Public</scope>
  <info>
    <language>fr-FR</language>
    <category>Met</category>
    <event>Orages violents</event>
    <urgency>Expected</urgency>
    <severity>Severe</severity>
    <certainty>Likely</certainty>
    <headline>Avis d'orages violents</headline>
    <area><areaDesc>Côte</areaDesc><polygon>5.5,-0.3 5.7,-0.3 5.7,0.1 5.5,0.1 5.5,-0.3</polygon></area>
  </info>
  <info>
    <language>en-US</language>
    <category>Met</category>
    <event>Severe thunderstorms</event>
    <responseType>Shelter</responseType>
    <urgency>Expected</urgency>
    <severity>Severe</severity>
    <certainty>Likely</certainty>
    <expires>2026-12-01T18:00:00+00:00</expires>
    <senderName>Meteorological Agency</senderName>
    <headline>Severe thunderstorm warning for the coast</headline>
    <instruction>Stay indoors and away from windows.</instruction>
    <area>
      <areaDesc>Coastal districts</areaDesc>
      <polygon>5.5,-0.3 5.7,-0.3 5.7,0.1 5.5,0.1 5.5,-0.3</polygon>
      <circle>6.6,0.47 15</circle>
      <geocode><valueName>ISO3166-2</valueName><value>GH-AA</value></geocode>
    </area>
  </info>
</alert>`

func TestParseCAP(t *testing.T) {
	a, err := ParseCAP([]byte(metAlert))
	if err != nil {
		t.Fatal(err)
	}
	if a.Identifier != "GMet-2026-1201-001" || len(a.Info) != 2 || a.Info[1].ResponseType[0] != "Shelter" {
		t.Fatalf("parsed %+v", a)
	}
	if in := pickInfo(a, "en"); in.Event != "Severe thunderstorms" {
		t.Fatalf("English info not chosen: %s", in.Event)
	}
	if in := pickInfo(a, "fr"); in.Event != "Orages violents" {
		t.Fatalf("French info not chosen: %s", in.Event)
	}
	ring, _ := ParseCAPPolygon(a.Info[1].Area[0].Polygon[0])
	if ring[0] != [2]float64{-0.3, 5.5} {
		t.Fatalf("CAP polygon is lat,lon; GeoJSON lon,lat: %v", ring[0])
	}
	c, _ := ParseCAPCircle(a.Info[1].Area[0].Circle[0])
	if c.Lat != 6.6 || c.Lon != 0.47 || c.RadiusKM != 15 {
		t.Fatalf("circle %+v", c)
	}

	bad := map[string]string{
		"status":     strings.Replace(metAlert, "<status>Actual</status>", "<status>Real</status>", 1),
		"category":   strings.Replace(metAlert, "<category>Met</category>", "<category>Weather</category>", 1),
		"severity":   strings.Replace(metAlert, "<severity>Severe</severity>", "<severity>High</severity>", 1),
		"open ring":  strings.Replace(metAlert, "5.5,0.1 5.5,-0.3</polygon>", "5.5,0.1 5.4,-0.3</polygon>", 1),
		"identifier": strings.Replace(metAlert, "GMet-2026-1201-001", "GMet 2026", 1),
		"references": strings.Replace(metAlert, "<msgType>Alert</msgType>", "<msgType>Cancel</msgType>", 1),
		"namespace":  strings.Replace(metAlert, "cap:1.2", "cap:1.1", 1),
		"time":       strings.Replace(metAlert, "2026-12-01T10:00:00-00:00", "yesterday", 1),
	}
	for what, doc := range bad {
		if _, err := ParseCAP([]byte(doc)); err == nil {
			t.Errorf("a CAP message with a bad %s was accepted", what)
		}
	}
	refs := ParseReferences("a@x,ID-1,2026-12-01T10:00:00-00:00 b@y,ID-2,2026-12-01T11:00:00-00:00 junk")
	if len(refs) != 2 || refs[1].Identifier != "ID-2" {
		t.Fatalf("references %+v", refs)
	}
}

func TestCAPTimesUseMinusZeroForUTC(t *testing.T) {
	ts := time.Date(2026, 12, 1, 10, 0, 0, 500, time.UTC)
	if got := CAPTime(ts); got != "2026-12-01T10:00:00-00:00" {
		t.Fatalf("got %s", got)
	}
	lagos := time.FixedZone("WAT", 3600)
	if got := CAPTime(ts.In(lagos)); got != "2026-12-01T11:00:00+01:00" {
		t.Fatalf("got %s", got)
	}
	if _, err := ParseCAPTime("2026-12-01T10:00:00Z"); err != nil {
		t.Fatal("Z should be accepted on input")
	}
}

func sampleWarning() *Warning {
	onset := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	return &Warning{
		ID: uuid.MustParse("7a0c6a51-3f4e-4f21-9a43-5f0a8e2b0c11"), Identifier: "NSP-GH-7A0C6A51", Sender: "nsp-gh",
		Sent: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC), Status: "Actual", MsgType: "Alert",
		Category: []string{"Safety"}, Event: "Flash flooding", ResponseType: []string{"Evacuate"},
		Urgency: "Immediate", Severity: "Extreme", Certainty: "Observed",
		Headline: "Flash flooding: leave low ground now", Instruction: "Move to higher ground.",
		Onset: &onset, Expires: time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC), AreaDesc: "Accra Metropolitan",
		Area: json.RawMessage(`{"type":"MultiPolygon","coordinates":[[[[-0.3,5.5],[-0.1,5.5],[-0.1,5.7],[-0.3,5.5]]]]}`),
	}
}

func TestOwnWarningsAreValidCAP(t *testing.T) {
	w := sampleWarning()
	doc, err := w.ToCAP(false).Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(doc), `<alert xmlns="urn:oasis:names:tc:emergency:cap:1.2">`) ||
		!strings.Contains(string(doc), "<polygon>5.5,-0.3 5.5,-0.1 5.7,-0.1 5.5,-0.3</polygon>") ||
		!strings.Contains(string(doc), "<sent>2026-12-01T09:00:00-00:00</sent>") {
		t.Fatalf("CAP out:\n%s", doc)
	}
	back, err := ParseCAP(doc)
	if err != nil {
		t.Fatalf("our own CAP does not validate: %v\n%s", err, doc)
	}
	if back.Info[0].Event != "Flash flooding" || back.Info[0].Area[0].AreaDesc != "Accra Metropolitan" {
		t.Fatalf("round trip %+v", back.Info[0])
	}

	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	w.CancelledAt = &now
	cancel, err := ParseCAP(mustMarshal(t, w.ToCAP(true)))
	if err != nil {
		t.Fatal(err)
	}
	if cancel.MsgType != "Cancel" || cancel.References != "nsp-gh,NSP-GH-7A0C6A51,2026-12-01T09:00:00-00:00" || cancel.Identifier == w.Identifier {
		t.Fatalf("cancel message %+v", cancel)
	}
}

func mustMarshal(t *testing.T, a *CAPAlert) []byte {
	b, err := a.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestLongRingsAreThinned(t *testing.T) {
	var coords [][2]float64
	for i := 0; i < 2000; i++ {
		coords = append(coords, [2]float64{float64(i) / 1000, float64(i%7) / 1000})
	}
	coords = append(coords, coords[0])
	g, _ := json.Marshal(map[string]any{"type": "Polygon", "coordinates": [][][2]float64{coords}})
	r := Rings(g)
	if len(r) != 1 || len(r[0]) > maxRingPoints || r[0][0] != r[0][len(r[0])-1] {
		t.Fatalf("thinned ring: %d points, closed=%v", len(r[0]), r[0][0] == r[0][len(r[0])-1])
	}
}

func TestFeedOutAndIn(t *testing.T) {
	w := *sampleWarning()
	cancelled := *sampleWarning()
	cancelled.ID = uuid.New()
	now := time.Now()
	cancelled.CancelledAt = &now
	feed, err := Feed("Ghana public warnings", "https://api.example.gov/api/v1/cap/alerts", "https://api.example.gov/api/v1/cap/alerts", "nsp-gh", []Warning{w, cancelled}, now)
	if err != nil {
		t.Fatal(err)
	}
	links := FeedLinks(feed)
	if len(links) != 3 || !strings.HasSuffix(links[2], "/cancel") {
		t.Fatalf("our feed's links: %v\n%s", links, feed)
	}
	rss := `<rss version="2.0"><channel><item><link>https://met.example/cap/1.xml</link></item><item><enclosure url="https://met.example/cap/2.xml"/></item></channel></rss>`
	if l := FeedLinks([]byte(rss)); len(l) != 2 || l[1] != "https://met.example/cap/2.xml" {
		t.Fatalf("RSS links %v", l)
	}
	if FeedLinks([]byte(metAlert)) != nil {
		t.Fatal("a CAP document read as a feed")
	}
}

func TestPollerFetchesEachDocumentOnce(t *testing.T) {
	var mu sync.Mutex
	fetched := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		fetched[r.URL.Path]++
		mu.Unlock()
		switch r.URL.Path {
		case "/feed":
			w.Write([]byte(`<feed xmlns="http://www.w3.org/2005/Atom"><entry><link href="/cap/1.xml"/></entry><entry><link type="application/cap+xml" href="cap/2"/></entry></feed>`))
		case "/single":
			w.Write([]byte(metAlert))
		default:
			w.Write([]byte(metAlert))
		}
	}))
	defer srv.Close()
	var imported []string
	p := &Poller{Feeds: ParseFeeds(srv.URL + "/feed, " + srv.URL + "/single ftp://nope"),
		Import: func(_ context.Context, doc []byte, source string) error {
			imported = append(imported, source)
			return nil
		}}
	if len(p.Feeds) != 2 {
		t.Fatalf("feeds %v", p.Feeds)
	}
	for i := 0; i < 2; i++ {
		for _, f := range p.Feeds {
			if err := p.Poll(context.Background(), f); err != nil {
				t.Fatal(err)
			}
		}
	}
	if fetched["/cap/1.xml"] != 1 || fetched["/cap/2"] != 1 || fetched["/feed"] != 2 {
		t.Fatalf("fetches %v", fetched)
	}
	if len(imported) != 4 { // two feed entries once, the single document twice
		t.Fatalf("imported %v", imported)
	}
}

func TestOperatorWarningsAreChecked(t *testing.T) {
	ok := Input{Event: "Flooding", Severity: "Severe", Headline: "Flooding on the river", Areas: []string{uuid.NewString()}}
	if err := ok.Validate(); err != nil || ok.Urgency != "Immediate" || ok.ExpiresInHours != 24 || ok.Status != "Actual" {
		t.Fatalf("defaults: %+v %v", ok, err)
	}
	cases := map[string]Input{
		"no area":          {Event: "x", Severity: "Severe", Headline: "x"},
		"no headline":      {Event: "x", Severity: "Severe", WholeCountry: true},
		"bad severity":     {Event: "x", Severity: "Huge", Headline: "x", WholeCountry: true},
		"unknown severity": {Event: "x", Severity: "Unknown", Headline: "x", WholeCountry: true},
		"too long":         {Event: "x", Severity: "Minor", Headline: "x", WholeCountry: true, ExpiresInHours: 200},
		"bad circle":       {Event: "x", Severity: "Minor", Headline: "x", Circle: &CircleInput{Lat: 95, Lon: 0, RadiusKM: 1}},
		"bad polygon":      {Event: "x", Severity: "Minor", Headline: "x", Polygon: json.RawMessage(`{"type":"Point"}`)},
		"bad area id":      {Event: "x", Severity: "Minor", Headline: "x", Areas: []string{"lagos"}},
		"bad status":       {Event: "x", Severity: "Minor", Headline: "x", WholeCountry: true, Status: "Draft"},
	}
	for what, in := range cases {
		if err := in.Validate(); err == nil {
			t.Errorf("%s accepted", what)
		}
	}
}

type fakePush struct {
	mu   sync.Mutex
	sent []string
}

func (f *fakePush) Send(_ context.Context, token, title, body string, data map[string]string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, token+"|"+title+"|"+data["kind"])
	return nil
}

func TestDeliveryGoesToTheCountrysTopic(t *testing.T) {
	var subjects []string
	var last PhoneMessage
	d := &Deliverer{Tenant: "gh", Publish: func(s string, b []byte) error {
		subjects = append(subjects, s)
		return json.Unmarshal(b, &last)
	}}
	w := sampleWarning()
	d.Deliver(context.Background(), w, false)
	if subjects[0] != "nsp.v1.gh.warnings" || last.Kind != "warning" || last.Warning.Headline != w.Headline {
		t.Fatalf("published %v %+v", subjects, last)
	}
	d.Deliver(context.Background(), w, true)
	if last.Kind != "cancel" {
		t.Fatalf("cancel published as %s", last.Kind)
	}
	w.Status = "Exercise"
	d.Deliver(context.Background(), w, false)
	if subjects[2] != "nsp.v1.gh.warnings.exercise" {
		t.Fatalf("an exercise reached the public topic: %v", subjects)
	}
	if Topic("gh") != "nsp/v1/gh/warnings" {
		t.Fatal(Topic("gh"))
	}
}
