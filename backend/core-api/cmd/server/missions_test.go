package main

import "testing"

func TestValidMissionTransition(t *testing.T) {
	cases := []struct {
		from, to string
		manager  bool
		ok       bool
	}{
		{"ASSIGNED", "EN_ROUTE", false, true},
		{"EN_ROUTE", "ON_SITE", false, true},
		{"ON_SITE", "COMPLETED", false, true},
		{"ON_SITE", "EN_ROUTE", false, false}, // agency officers only move forward
		{"ASSIGNED", "ABORTED", false, false}, // only command aborts
		{"ASSIGNED", "ABORTED", true, true},
		{"ON_SITE", "EN_ROUTE", true, true}, // command can correct
		{"COMPLETED", "ON_SITE", true, false},
		{"ASSIGNED", "ASSIGNED", true, false},
		{"ASSIGNED", "TELEPORTED", true, false},
	}
	for _, c := range cases {
		err := validMissionTransition(c.from, c.to, c.manager)
		if (err == nil) != c.ok {
			t.Errorf("%s→%s manager=%v: err=%v, want ok=%v", c.from, c.to, c.manager, err, c.ok)
		}
	}
}
