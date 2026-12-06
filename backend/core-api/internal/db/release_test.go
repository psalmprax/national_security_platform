package db

import (
	"testing"

	"national_security_platform/backend/core-api/internal/models"
	"national_security_platform/backend/core-api/internal/security"

	"github.com/google/uuid"
)

func TestCleared(t *testing.T) {
	if !Cleared("SECRET", "CONFIDENTIAL") || !Cleared("top secret", "TOP_SECRET") {
		t.Error("higher or equal clearance should be cleared")
	}
	if Cleared("RESTRICTED", "SECRET") {
		t.Error("lower clearance cleared")
	}
	if !Cleared("", "") || Cleared("", "RESTRICTED") {
		t.Error("unknown levels should rank lowest")
	}
}

func TestReleaseAlertDecryptsForClearedViewers(t *testing.T) {
	cipher, err := security.Encrypt("Gunmen seen near the market")
	if err != nil {
		t.Fatal(err)
	}
	reporter := uuid.New()

	a := models.Alert{UserID: reporter, ContentText: &cipher, ClassificationLevel: "CONFIDENTIAL"}
	ReleaseAlert(&a, "SECRET")
	if a.ContentText == nil || *a.ContentText != "Gunmen seen near the market" || a.UserID != reporter {
		t.Fatalf("cleared viewer got %v / %v", a.ContentText, a.UserID)
	}

	media := "evidence/abc.jpg"
	b := models.Alert{UserID: reporter, ContentText: &cipher, ClassificationLevel: "SECRET",
		ContentMediaURL: &media, RiskKeywords: []string{"PERSON:Musa Bello", "WEAPON:AK-47"}}
	ReleaseAlert(&b, "RESTRICTED")
	if *b.ContentText != RedactedText || b.UserID != uuid.Nil || b.ContentMediaURL != nil || b.RiskKeywords != nil {
		t.Fatalf("uncleared viewer got %v / %v / %v / %v", *b.ContentText, b.UserID, b.ContentMediaURL, b.RiskKeywords)
	}

	// An alert with no text still withholds the reporter below clearance (SOS).
	c := models.Alert{UserID: reporter, ClassificationLevel: "SECRET"}
	ReleaseAlert(&c, "CONFIDENTIAL")
	if c.UserID != uuid.Nil {
		t.Fatal("reporter of an empty-text alert was released to an uncleared viewer")
	}
}

func TestReleaseContentKeepsLegacyPlaintext(t *testing.T) {
	plain := "stored before encryption"
	got, redacted := ReleaseContent(&plain, "UNCLASSIFIED", "UNCLASSIFIED")
	if redacted || *got != plain {
		t.Errorf("got %q redacted=%v", *got, redacted)
	}
	if got, _ := ReleaseContent(nil, "SECRET", "TOP_SECRET"); got != nil {
		t.Error("nil content should stay nil")
	}
}

func TestEstimateETAMinutes(t *testing.T) {
	cases := []struct {
		m    float64
		typ  string
		want int
	}{
		{10_000, "PATROL_UNIT", 21}, // 13.5 km by road at 40 km/h
		{10_000, "BOAT", 33},        // 25 km/h
		{90_000, "HELICOPTER", 30},  // direct at 180 km/h
		{10, "PATROL_UNIT", 1},      // never below a minute
	}
	for _, c := range cases {
		if got := EstimateETAMinutes(c.m, c.typ); got != c.want {
			t.Errorf("EstimateETAMinutes(%v, %s) = %d, want %d", c.m, c.typ, got, c.want)
		}
	}
}
