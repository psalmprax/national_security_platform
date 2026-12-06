package service

import "testing"

func TestLocationSource(t *testing.T) {
	cases := []struct {
		src      string
		lat, lon float64
		want     string
	}{
		{"", 5.6, -0.19, "GPS"},
		{"GPS", 0.0, 36.8, "GPS"}, // on the equator (Kenya) is a real place
		{"LAST_KNOWN", 5.6, -0.19, "LAST_KNOWN"},
		{"UNKNOWN", 9.08, 7.49, "UNKNOWN"},
		{"made-up", 5.6, -0.19, "GPS"},
		{"GPS", 95, 0, "UNKNOWN"},
		{"GPS", 0, 200, "UNKNOWN"},
	}
	for _, c := range cases {
		if got := LocationSource(c.src, c.lat, c.lon); got != c.want {
			t.Errorf("LocationSource(%q, %v, %v) = %s, want %s", c.src, c.lat, c.lon, got, c.want)
		}
	}
}
