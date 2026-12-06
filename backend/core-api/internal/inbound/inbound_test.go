package inbound

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
	"unicode/utf8"

	"golang.org/x/time/rate"

	"national_security_platform/backend/core-api/internal/geo"
)

func TestParseSMS(t *testing.T) {
	cases := []struct{ in, typ, detail string }{
		{"FIRE Makola market smoke", "FIRE", "Makola market smoke"},
		{"fire! makola", "FIRE", "makola"},
		{"Report fire at Makola", "FIRE", "at Makola"},
		{"Feu au marché central", "FIRE", "au marché central"},
		{"Au secours je suis à Lomé", "SOS", "je suis à Lomé"},
		{"HELP", "SOS", ""},
		{"Enlèvement près de l'école", "KIDNAPPING", "près de l'école"},
		{"robbers on the highway near Ho", "ARMED_ROBBERY", "on the highway near Ho"},
		{"medical emergency at the station", "MEDICAL", "at the station"},
		{"Ajali barabarani", "ROAD_CRASH", "barabarani"},
		{"there are men with guns", "OTHER", "there are men with guns"},
		{"  ", "OTHER", ""},
	}
	for _, c := range cases {
		r := ParseSMS(c.in)
		if r.Type != c.typ || r.Detail != c.detail {
			t.Errorf("%q: got %s %q, want %s %q", c.in, r.Type, r.Detail, c.typ, c.detail)
		}
	}
}

type fakeAreas struct{ l1, l2 []geo.Area }

func (f fakeAreas) Areas(_ context.Context, level int) ([]geo.Area, error) {
	if level == 1 {
		return f.l1, nil
	}
	return f.l2, nil
}

func pt(lon, lat float64) *[2]float64 { return &[2]float64{lon, lat} }

func ghana() *Places {
	l1 := []geo.Area{
		{ID: "r-ga", Name: "Greater Accra", Level: 1, Center: pt(-0.2, 5.6)},
		{ID: "r-vo", Name: "Volta", Level: 1, Center: pt(0.5, 6.6)},
	}
	for _, n := range []string{"Ashanti", "Central", "Eastern", "Western", "Northern", "Upper East", "Upper West", "Bono", "Bono East", "Ahafo", "Oti", "Savannah", "North East", "Western North"} {
		l1 = append(l1, geo.Area{ID: "r-" + n, Name: n, Level: 1, Center: pt(-1, 7)})
	}
	l2 := []geo.Area{
		{ID: "d-acc", Name: "Accra Metropolitan", Level: 2, ParentID: "r-ga", Center: pt(-0.21, 5.55)},
		{ID: "d-tema", Name: "Tema Metropolitan", Level: 2, ParentID: "r-ga", Center: pt(0.0, 5.67)},
		{ID: "d-ho", Name: "Ho Municipal", Level: 2, ParentID: "r-vo", Center: pt(0.47, 6.6)},
	}
	return &Places{Source: fakeAreas{l1, l2}}
}

func TestPlacesMatchTheCountrysOwnAreas(t *testing.T) {
	p, ctx := ghana(), context.Background()
	if m := p.Match(ctx, "fire near the market in Accra Metropolitan"); m == nil || m.Level2ID != "d-acc" || m.Level1Name != "Greater Accra" {
		t.Fatalf("full district name: %+v", m)
	}
	if m := p.Match(ctx, "robbers on the road to ho, hurry"); m == nil || m.Level2ID != "d-ho" || m.Name() != "Ho Municipal, Volta" {
		t.Fatalf("short district name: %+v", m)
	}
	if m := p.Match(ctx, "flooding across Greater Accra"); m == nil || m.Level1ID != "r-ga" || m.Level2ID != "" {
		t.Fatalf("region name: %+v", m)
	}
	if m := p.Match(ctx, "help me please"); m != nil {
		t.Fatalf("matched a place in %q: %+v", "help me please", m)
	}
	if m := p.Match(ctx, "whole word only: Hoping"); m != nil {
		t.Fatalf("matched inside a word: %+v", m)
	}
}

func TestUSSDMenu(t *testing.T) {
	m := Menu{Places: ghana(), Level1: "Region", Level2: "District", Lang: "en"}
	ctx := context.Background()
	step := func(path string) Outcome { return m.Step(ctx, path) }

	first := step("")
	if first.End || !strings.Contains(first.Reply, "1 Fire") || !strings.Contains(first.Reply, "8 Something else") {
		t.Fatalf("first screen: %q", first.Reply)
	}
	regions := step("1")
	if regions.End || !strings.HasPrefix(regions.Reply, "Where? Choose the Region:") || !strings.Contains(regions.Reply, "0 More") {
		t.Fatalf("regions screen: %q", regions.Reply)
	}
	for _, path := range []string{"", "1", "1*0", "1*0*0", "1*1"} {
		if r := step(path).Reply; utf8.RuneCountInString(r) > 182 {
			t.Fatalf("screen %q is %d characters, over a USSD screen", path, utf8.RuneCountInString(r))
		}
	}
	districts := step("1*1")
	if !strings.Contains(districts.Reply, "1 Accra Metropolitan") || !strings.Contains(districts.Reply, "3 I don't know") {
		t.Fatalf("districts of Greater Accra: %q", districts.Reply)
	}
	confirm := step("1*1*1")
	if confirm.End || !strings.Contains(confirm.Reply, "Fire, Accra Metropolitan, Greater Accra") {
		t.Fatalf("confirm screen: %q", confirm.Reply)
	}
	sent := step("1*1*1*1")
	if !sent.End || sent.Submit == nil || sent.Submit.Type != "FIRE" || sent.Submit.Place.Level2ID != "d-acc" {
		t.Fatalf("send: %+v", sent)
	}
	if c := step("1*1*1*2"); !c.End || c.Submit != nil {
		t.Fatalf("cancel: %+v", c)
	}
	// "I don't know" for the district keeps the region.
	if s := step("1*1*3*1"); s.Submit == nil || s.Submit.Place.Level1ID != "r-ga" || s.Submit.Place.Level2ID != "" {
		t.Fatalf("unknown district: %+v", s.Submit)
	}
	// Paging forward and back lands on the same choices.
	if a, b := step("1*0*00*2").Reply, step("1*2").Reply; a != b {
		t.Fatalf("back did not return to the first page:\n%s\n---\n%s", a, b)
	}
	// "I don't know" for the region sends no place.
	pages := list{header: "Where? Choose the Region:", options: areaNames(m.Places.Level1(ctx), "I don't know")}.pages("More", "Back")
	path := "1"
	for i := 0; i < len(pages)-1; i++ {
		path += "*0"
	}
	last := pages[len(pages)-1]
	path += "*" + itoa(len(last)) + "*1"
	if s := step(path); s.Submit == nil || s.Submit.Place != nil {
		t.Fatalf("unknown region (%s): %+v", path, s)
	}
	if bad := step("9"); !bad.End || bad.Submit != nil {
		t.Fatalf("a choice not on the list: %+v", bad)
	}
	// A country with no areas loaded goes straight to the confirmation.
	empty := Menu{Places: &Places{Source: fakeAreas{}}, Lang: "fr"}
	if r := empty.Step(ctx, "2"); r.End || !strings.Contains(r.Reply, "Urgence médicale") {
		t.Fatalf("no areas: %q", r.Reply)
	}
}

func itoa(n int) string { return string(rune('0' + n)) }

func TestServiceRepliesAndLimits(t *testing.T) {
	var got []Submission
	fail := false
	svc := &Service{Places: ghana(), Emergency: "112", Menu: Menu{Level1: "Region", Level2: "District"},
		Submit: func(_ context.Context, phone, channel string, s Submission, detail string) (string, error) {
			if fail {
				return "", errors.New("database down")
			}
			got = append(got, s)
			return "AB12CD34", nil
		},
		limitFn: func() *rate.Limiter { return rate.NewLimiter(0, 2) },
	}
	ctx := context.Background()
	r := svc.SMS(ctx, "+233200000001", "FIRE Makola market, Accra Metropolitan")
	if !strings.Contains(r, "AB12CD34") || !strings.Contains(r, "Accra Metropolitan, Greater Accra") || !strings.Contains(r, "Call 112") {
		t.Fatalf("reply: %q", r)
	}
	if got[0].Type != "FIRE" || got[0].Place == nil {
		t.Fatalf("submitted %+v", got[0])
	}
	if r := svc.SMS(ctx, "+233200000001", "THEFT phone stolen"); !strings.Contains(r, "Add the town") {
		t.Fatalf("no place: %q", r)
	}
	if r := svc.SMS(ctx, "+233200000001", "FIRE again"); !strings.Contains(r, "Too many") {
		t.Fatalf("third report not limited: %q", r)
	}
	if r := svc.SMS(ctx, "+233200000001", "SOS"); !strings.Contains(r, "Help request received") {
		t.Fatalf("an SOS was limited: %q", r)
	}
	if r := svc.SMS(ctx, "+233200000002", ""); !strings.Contains(r, "Send the kind of incident") {
		t.Fatalf("empty text: %q", r)
	}
	if r := svc.USSD(ctx, "+233200000003", ""); !strings.HasPrefix(r, "CON ") {
		t.Fatalf("USSD first screen: %q", r)
	}
	if r := svc.USSD(ctx, "+233200000003", "1*1*1*1"); !strings.HasPrefix(r, "END Report received (ref AB12CD34)") {
		t.Fatalf("USSD send: %q", r)
	}
	fail = true
	if r := svc.USSD(ctx, "+233200000004", "1*1*1*1"); !strings.HasPrefix(r, "END Sorry") {
		t.Fatalf("USSD failure: %q", r)
	}
	if maskPhone("+233200000004") != "*********0004" {
		t.Fatal(maskPhone("+233200000004"))
	}
}

func TestTwilioSignature(t *testing.T) {
	form := url.Values{"From": {"+233200000001"}, "Body": {"FIRE Ho"}, "MessageSid": {"SM1"}}
	u := "https://api.example.gov/api/v1/inbound/sms/twilio"
	sig := TwilioSignature("tok", u, form)
	if !ValidTwilioSignature("tok", u, form, sig) {
		t.Fatal("own signature rejected")
	}
	form.Set("Body", "FIRE Accra")
	if ValidTwilioSignature("tok", u, form, sig) {
		t.Fatal("changed body accepted")
	}
	if ValidTwilioSignature("", u, form, sig) || ValidTwilioSignature("tok", u, form, "") {
		t.Fatal("missing token or signature accepted")
	}
}
