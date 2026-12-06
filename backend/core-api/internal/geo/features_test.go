package geo

import (
	"encoding/json"
	"strings"
	"testing"
)

const sample = `{"type":"FeatureCollection","features":[
 {"type":"Feature","properties":{"shapeName":"Greater Accra","shapeISO":"GH-AA","shapeID":"G1"},
  "geometry":{"type":"Polygon","coordinates":[[[-0.5,5.5],[0.5,5.5],[0.5,6.1],[-0.5,6.1],[-0.5,5.5]]]}},
 {"type":"Feature","properties":{"ADM1_EN":"Volta","ADM1_PCODE":"GH13"},
  "geometry":{"type":"MultiPolygon","coordinates":[[[[0,6],[1,6],[1,8],[0,8],[0,6]]]]}},
 {"type":"Feature","properties":{"name":"A point"},"geometry":{"type":"Point","coordinates":[0,0]}},
 {"type":"Feature","properties":{"NAME_1":"Ashanti","GID_1":"GHA.2_1"},"geometry":null}
]}`

func TestParseFeaturesReadsTheCommonSources(t *testing.T) {
	fs, err := ParseFeatures([]byte(sample), 1, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(fs) != 2 {
		t.Fatalf("got %d features, want the 2 areas (points and empty geometries skipped)", len(fs))
	}
	if fs[0].Name != "Greater Accra" || fs[0].Code != "GH-AA" || fs[1].Name != "Volta" || fs[1].Code != "GH13" {
		t.Fatalf("got %+v", fs)
	}
	if _, err := ParseFeatures([]byte(`{"type":"FeatureCollection","features":[{"properties":{"x":1},"geometry":{"type":"Polygon","coordinates":[]}}]}`), 1, "", ""); err == nil {
		t.Fatal("accepted areas without names")
	}
	if _, err := ParseFeatures([]byte(sample), 1, "shapeID", ""); err == nil {
		t.Fatal("an explicit name field missing from a feature was not reported")
	}
	one := `{"type":"FeatureCollection","features":[{"properties":{"REGION":"Oti","shapeName":"x"},"geometry":{"type":"Polygon","coordinates":[]}}]}`
	if fs, err := ParseFeatures([]byte(one), 1, "REGION", ""); err != nil || fs[0].Name != "Oti" {
		t.Fatalf("explicit field ignored: %+v %v", fs, err)
	}
	if _, err := ParseFeatures([]byte(`{"type":"Feature"}`), 1, "", ""); err == nil {
		t.Fatal("accepted a single Feature")
	}
}

func TestCodesAreCountryPrefixedAndUnique(t *testing.T) {
	got := codesFor("GH", 1, []Feature{{Code: "GH-AA"}, {Code: "13"}, {Code: ""}, {Code: "GH-AA"}})
	want := []string{"GH-AA", "GH-13", "GH-A1-0003", "GH-A1-0004"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("codes %v, want %v", got, want)
	}
}

func TestBoundsHandleTheAntimeridian(t *testing.T) {
	b, err := BoundsOf(json.RawMessage(`{"type":"Polygon","coordinates":[[[2.7,4.3],[14.6,4.3],[14.6,13.9],[2.7,4.3]]]}`))
	if err != nil || b != [4]float64{2.7, 4.3, 14.6, 13.9} {
		t.Fatalf("bounds %v %v", b, err)
	}
	// Fiji: islands either side of 180°.
	b, _ = BoundsOf(json.RawMessage(`{"type":"MultiPolygon","coordinates":[[[[177,-18],[179.9,-18],[179.9,-16],[177,-18]]],[[[-180,-17],[-179.8,-17],[-179.8,-16.5],[-180,-17]]]]}`))
	if b[0] != 177 || b[2] < 180 || b[2]-b[0] > 4 {
		t.Fatalf("Fiji bounds %v", b)
	}
	b, err = BoundsOf(json.RawMessage(`{"type":"GeometryCollection","geometries":[{"type":"Polygon","coordinates":[[[1,1],[2,1],[2,2],[1,1]]]},{"type":"LineString","coordinates":[[0,0],[9,9]]}]}`))
	if err != nil || b != [4]float64{1, 1, 2, 2} {
		t.Fatalf("collection bounds %v %v", b, err)
	}
	if _, err := BoundsOf(json.RawMessage(`{"type":"Point","coordinates":[0,0]}`)); err == nil {
		t.Fatal("accepted a point")
	}
}

func TestDescribeUsesTheImportedOutlineWhenThereIsOne(t *testing.T) {
	t.Setenv("NSP_TENANT", "gh")
	t.Setenv("NSP_DEFAULT_LANGUAGE", "")
	t.Setenv("NSP_MAP_STYLE_URL", "https://tiles.example.gov.gh/style.json")
	gh, _ := Lookup("GH")
	d := Describe(gh, nil, "", AreaSummary{}, nil)
	if d.Country.Name != "Ghana" || d.Map.Bounds != gh.Bounds || d.Labels.Level1 != "Region" || d.Language != "en" || d.Tenant != "gh" {
		t.Fatalf("built-in: %+v", d)
	}
	if d.Timezone != "Africa/Accra" || d.CallingCode != 233 {
		t.Fatalf("time zone %q, calling code %d", d.Timezone, d.CallingCode)
	}
	t.Setenv("NSP_TIMEZONE", "UTC")
	if d := Describe(gh, nil, "", AreaSummary{}, nil); d.Timezone != "UTC" {
		t.Fatalf("NSP_TIMEZONE ignored: %q", d.Timezone)
	}
	if d.Map.StyleURL == "" || d.Areas.Sources == nil || !strings.Contains(d.OutlineSource, "Natural Earth") {
		t.Fatalf("built-in details: %+v", d)
	}
	own := json.RawMessage(`{"type":"Polygon","coordinates":[[[-3.3,4.7],[1.2,4.7],[1.2,11.2],[-3.3,11.2],[-3.3,4.7]]]}`)
	d = Describe(gh, own, "Ghana Statistical Service", AreaSummary{Level1: 16, Sources: []string{"geoboundaries"}}, NewLocator(gh, own).Neighbours())
	if len(d.Neighbours) == 0 || d.Map.Worldview != "" || d.Neighbours[0].Outline == nil {
		t.Fatalf("neighbours %d, worldview %q", len(d.Neighbours), d.Map.Worldview)
	}
	if string(d.Outline) != string(own) || d.OutlineSource != "Ghana Statistical Service" || d.Map.Bounds != [4]float64{-3.3, 4.7, 1.2, 11.2} || d.Areas.Level1 != 16 {
		t.Fatalf("imported: %+v", d)
	}
}

func TestMergePolygons(t *testing.T) {
	got, err := MergePolygons([]Feature{
		{Geometry: json.RawMessage(`{"type":"Polygon","coordinates":[[[0,0],[1,0],[1,1],[0,0]]]}`)},
		{Geometry: json.RawMessage(`{"type":"MultiPolygon","coordinates":[[[[2,0],[3,0],[3,1],[2,0]]],[[[4,0],[5,0],[5,1],[4,0]]]]}`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	var g struct {
		Type        string          `json:"type"`
		Coordinates [][][][]float64 `json:"coordinates"`
	}
	if err := json.Unmarshal(got, &g); err != nil || g.Type != "MultiPolygon" || len(g.Coordinates) != 3 {
		t.Fatalf("merged %s (%v)", got, err)
	}
	if b, _ := BoundsOf(got); b != [4]float64{0, 0, 5, 1} {
		t.Fatalf("bounds %v", b)
	}
	if _, err := MergePolygons([]Feature{{Geometry: json.RawMessage(`{"type":"Point","coordinates":[0,0]}`)}}); err == nil {
		t.Fatal("merged a point")
	}
}

func TestWorldview(t *testing.T) {
	t.Setenv("NSP_MAP_WORLDVIEW", "")
	for code, want := range map[string]string{"IN": "IN", "cn": "CN", "GH": "", "NG": ""} {
		if got := Worldview(code); got != want {
			t.Errorf("Worldview(%s) = %q, want %q", code, got, want)
		}
	}
	t.Setenv("NSP_MAP_WORLDVIEW", "jp")
	if Worldview("GH") != "JP" {
		t.Fatal("NSP_MAP_WORLDVIEW ignored")
	}
}
