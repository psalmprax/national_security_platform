package service

import "testing"

func TestClassifyAlert(t *testing.T) {
	cases := []struct{ priority, typ, want string }{
		{"CRITICAL", "BANDITRY", "SECRET"},
		{"URGENT", "FIRE", "CONFIDENTIAL"},
		{"ROUTINE", "FLOOD", "UNCLASSIFIED"},
		{"ROUTINE", "KIDNAPPING", "SECRET"}, // victim location, whatever the priority
		{"URGENT", "DURESS", "SECRET"},
		{"", "", "UNCLASSIFIED"},
	}
	for _, c := range cases {
		if got := ClassifyAlert(c.priority, c.typ); got != c.want {
			t.Errorf("ClassifyAlert(%q, %q) = %s, want %s", c.priority, c.typ, got, c.want)
		}
	}
}

func TestClassificationIgnoresSpelling(t *testing.T) {
	for _, typ := range []string{"duress", " Duress ", "kidnapping", "sos"} {
		if got := ClassifyAlert("routine", typ); got != "SECRET" {
			t.Errorf("ClassifyAlert(routine, %q) = %s, want SECRET", typ, got)
		}
	}
	if got := ClassifyAlert("critical", "fire"); got != "SECRET" {
		t.Errorf("lower-case CRITICAL priority = %s", got)
	}
	if got := NormalizeAlertType("armed-robbery "); got != "ARMED_ROBBERY" {
		t.Errorf("NormalizeAlertType = %q", got)
	}
	if got := NormalizeAlertType("Armed  Robbery"); got != "ARMED_ROBBERY" {
		t.Errorf("NormalizeAlertType = %q", got)
	}
}
