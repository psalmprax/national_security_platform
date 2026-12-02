package geo

import (
	"encoding/json"
	"testing"
)

func locatorFor(t *testing.T, code string) *Locator {
	t.Helper()
	c, ok := Lookup(code)
	if !ok {
		t.Fatalf("no %s", code)
	}
	return NewLocator(c, nil)
}

func TestOutsideNamesTheNeighbour(t *testing.T) {
	cases := []struct {
		home     string
		place    string
		lat, lon float64
		want     string // "" = the deployment's own country (or nobody's)
	}{
		{"GH", "Accra", 5.6037, -0.187, ""},
		{"GH", "Kpalimé, Togo, 10 km from the border", 6.90, 0.63, "TG"},
		{"GH", "Ouagadougou", 12.37, -1.52, "BF"},
		{"GH", "Gulf of Guinea", 4.0, -1.0, ""},
		{"NG", "Kano", 12.0, 8.52, ""},
		{"NG", "Parakou, Benin", 9.34, 2.62, "BJ"},
		{"NG", "Maroua, Cameroon", 10.59, 14.32, "CM"},
		{"KE", "Kampala", 0.3476, 32.5825, "UG"},
		{"US", "Seattle (outline runs past 180°)", 47.6, -122.3, ""},
		{"US", "Vancouver", 49.28, -123.12, "CA"},
		{"FR", "Cayenne, French Guiana, is still France", 4.93, -52.33, ""},
		{"FR", "Geneva", 46.2, 6.14, "CH"},
		{"GH", "Maroua, Cameroon, far from Ghana", 10.59, 14.32, "CM"},
	}
	for _, c := range cases {
		iso2, name, out := locatorFor(t, c.home).Outside(c.lon, c.lat)
		if iso2 != c.want || out != (c.want != "") {
			t.Errorf("%s deployment, %s: got %q %q %v, want %q", c.home, c.place, iso2, name, out, c.want)
		}
	}
	if _, _, out := locatorFor(t, "GH").Outside(0, 0); out {
		t.Error("0,0 (no position) was placed in a country")
	}
	var nilLocator *Locator
	if _, _, out := nilLocator.Outside(1, 1); out {
		t.Error("nil locator placed a point")
	}
}

func TestAnImportedOutlineDecidesWhatIsHome(t *testing.T) {
	gh, _ := Lookup("GH")
	// An official outline that (wrongly, for the test) stops at 0°E.
	own := json.RawMessage(`{"type":"Polygon","coordinates":[[[-3.3,4.7],[0,4.7],[0,11.2],[-3.3,11.2],[-3.3,4.7]]]}`)
	l := NewLocator(gh, own)
	if _, _, out := l.Outside(-1.6, 6.7); out {
		t.Error("Kumasi is inside the official outline")
	}
	// East of 0°E is outside the official outline but in no neighbour's
	// built-in outline either: nobody else's.
	if _, _, out := l.Outside(0.5, 7.5); out {
		t.Error("a point in Ghana outside the official outline was given to a neighbour")
	}
}

func TestNeighboursAreClippedAroundTheMap(t *testing.T) {
	for _, code := range []string{"GH", "US", "FJ", "RU"} {
		l := locatorFor(t, code)
		ns := l.Neighbours()
		if len(ns) == 0 {
			t.Errorf("%s: no neighbours", code)
			continue
		}
		for _, n := range ns {
			var g struct {
				Type        string          `json:"type"`
				Coordinates [][][][]float64 `json:"coordinates"`
			}
			if err := json.Unmarshal(n.Outline, &g); err != nil || g.Type != "MultiPolygon" {
				t.Fatalf("%s/%s: %v", code, n.ISO2, err)
			}
			for _, poly := range g.Coordinates {
				for _, ring := range poly {
					if len(ring) < 4 || ring[0][0] != ring[len(ring)-1][0] || ring[0][1] != ring[len(ring)-1][1] {
						t.Fatalf("%s/%s: open or tiny ring %v", code, n.ISO2, ring)
					}
					for _, p := range ring {
						if p[0] < l.frame[0]-0.005 || p[0] > l.frame[2]+0.005 || p[1] < l.frame[1]-0.005 || p[1] > l.frame[3]+0.005 { // within rounding
							t.Fatalf("%s/%s: point %v outside the frame %v", code, n.ISO2, p, l.frame)
						}
					}
				}
			}
		}
	}
	has := func(code string, want ...string) {
		got := map[string]bool{}
		for _, n := range locatorFor(t, code).Neighbours() {
			got[n.ISO2] = true
		}
		for _, w := range want {
			if !got[w] {
				t.Errorf("%s: %s missing from neighbours %v", code, w, got)
			}
		}
		if got[code] {
			t.Errorf("%s is its own neighbour", code)
		}
	}
	has("GH", "TG", "BF", "CI")
	has("NG", "BJ", "NE", "TD", "CM")
	has("US", "CA", "MX", "RU") // Russia across the Bering Strait
}

func TestClipRing(t *testing.T) {
	sq := [][2]float64{{0, 0}, {10, 0}, {10, 10}, {0, 10}, {0, 0}}
	got := clipRing(sq, [4]float64{5, -1, 20, 5})
	if len(got) != 5 || got[0] != got[len(got)-1] {
		t.Fatalf("clipped %v", got)
	}
	for _, p := range got {
		if p[0] < 5 || p[1] > 5 {
			t.Fatalf("point %v outside the box", p)
		}
	}
	if clipRing(sq, [4]float64{20, 20, 30, 30}) != nil {
		t.Fatal("a ring outside the box survived")
	}
	if Frame([4]float64{0, 0, 1, 1}) != [4]float64{-4, -4, 5, 5} || Frame([4]float64{0, 0, 100, 10})[0] != -20 {
		t.Fatal("frame padding")
	}
}
