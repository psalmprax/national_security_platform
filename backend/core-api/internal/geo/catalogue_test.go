package geo

import (
	"encoding/json"
	"testing"
)

func TestEveryCountryHasAUsableMapView(t *testing.T) {
	all := Countries()
	if len(all) < 230 {
		t.Fatalf("only %d countries in the catalogue", len(all))
	}
	for _, c := range all {
		w, s, e, n := c.Bounds[0], c.Bounds[1], c.Bounds[2], c.Bounds[3]
		if !(w < e && s < n && e-w <= 360 && n-s < 90 && s >= -90 && n <= 90) {
			t.Errorf("%s %s: bad bounds %v", c.ISO2, c.Name, c.Bounds)
		}
		lon, lat := c.Center[0], c.Center[1]
		if lon < w-1 || lon > e+1 || lat < s-1 || lat > n+1 {
			t.Errorf("%s %s: centre %v outside its bounds %v", c.ISO2, c.Name, c.Center, c.Bounds)
		}
		full, _ := Lookup(c.ISO2)
		var outline struct {
			Type        string          `json:"type"`
			Coordinates [][][][]float64 `json:"coordinates"`
		}
		if err := json.Unmarshal(full.Outline, &outline); err != nil || outline.Type != "MultiPolygon" || len(outline.Coordinates) == 0 {
			t.Errorf("%s: outline unusable: %v", c.ISO2, err)
		}
	}
}

func TestLookupByEitherCode(t *testing.T) {
	for code, want := range map[string]string{"NG": "Nigeria", "nga": "Nigeria", "GH": "Ghana", "GHA": "Ghana", "KE": "Kenya", "BR": "Brazil", "FR": "France"} {
		c, ok := Lookup(code)
		if !ok || c.Name != want {
			t.Errorf("Lookup(%q) = %v %v, want %s", code, c, ok, want)
		}
	}
	if _, ok := Lookup("XX"); ok {
		t.Fatal("found a country for XX")
	}
	// France's view is the mainland, not French Guiana or Réunion.
	fr, _ := Lookup("FR")
	if fr.Bounds[0] < -6 || fr.Bounds[2] > 10 {
		t.Fatalf("France bounds %v include overseas territories", fr.Bounds)
	}
}

func TestDeploymentCountryAndLabels(t *testing.T) {
	t.Setenv("NSP_COUNTRY", "")
	t.Setenv("NSP_TENANT", "gh")
	c, err := DeploymentCountry()
	if err != nil || c.ISO2 != "GH" {
		t.Fatalf("tenant gh: %v %v", c, err)
	}
	t.Setenv("NSP_COUNTRY", "KEN")
	if c, _ := DeploymentCountry(); c.ISO2 != "KE" {
		t.Fatalf("NSP_COUNTRY=KEN gave %s", c.ISO2)
	}
	t.Setenv("NSP_COUNTRY", "Narnia")
	if _, err := DeploymentCountry(); err == nil {
		t.Fatal("accepted an unknown NSP_COUNTRY")
	}
	t.Setenv("NSP_COUNTRY", "")
	t.Setenv("NSP_TENANT", "acme-ngo")
	if c, _ := DeploymentCountry(); c.ISO2 != "NG" {
		t.Fatalf("default = %s", c.ISO2)
	}

	if l := AdminLabels("NG"); l.Level2 != "LGA" || l.Level1Plural != "States" {
		t.Fatalf("NG labels %+v", l)
	}
	if l := AdminLabels("BJ"); l.Level1 != "Region" || l.Level2 != "District" {
		t.Fatalf("default labels %+v", l)
	}
	t.Setenv("NSP_ADMIN1_LABEL", "Department")
	t.Setenv("NSP_ADMIN2_LABEL", "Commune")
	if l := AdminLabels("BJ"); l.Level1 != "Department" || l.Level1Plural != "Departments" || l.Level2 != "Commune" {
		t.Fatalf("overridden labels %+v", l)
	}
}
