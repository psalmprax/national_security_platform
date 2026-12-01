package geo

import "testing"

func TestCountryRulesForPrivacyIdentityAndRulers(t *testing.T) {
	t.Setenv("NSP_PRIVACY_LAW", "")
	t.Setenv("NSP_PRIVACY_AUTHORITY", "")
	t.Setenv("NSP_PRIVACY_CONTACT", "")
	t.Setenv("NSP_ID_CHECK", "")
	t.Setenv("NSP_ID_PATTERN", "")
	t.Setenv("NSP_TRADITIONAL_RULERS", "")

	if p := PrivacyFor("NG"); p.Law != "Nigeria Data Protection Act 2023" || p.Authority == "" {
		t.Fatalf("Nigeria privacy %+v", p)
	}
	if p := PrivacyFor("GH"); p.Law != "" {
		t.Fatalf("Ghana got a law nobody configured: %+v", p)
	}
	t.Setenv("NSP_PRIVACY_LAW", "Data Protection Act, 2012 (Act 843)")
	t.Setenv("NSP_PRIVACY_CONTACT", "+233 30 000 0000")
	if p := PrivacyFor("GH"); p.Law == "" || p.Contact == "" {
		t.Fatalf("configured privacy ignored: %+v", p)
	}

	if id := IdentityFor("NG"); id == nil || id.Code != "NIN" || id.Length != 11 {
		t.Fatalf("Nigeria identity %+v", id)
	}
	if id := IdentityFor("GH"); id == nil || id.Code != "Ghana Card PIN" || id.Numeric || id.Length != 0 {
		t.Fatalf("Ghana identity %+v", id)
	}
	if IdentityFor("FR") != nil {
		t.Fatal("France offered an ID check nobody configured")
	}
	t.Setenv("NSP_ID_CHECK", "off")
	if IdentityFor("NG") != nil {
		t.Fatal("NSP_ID_CHECK=off ignored")
	}

	if !TraditionalRulers("NG") || TraditionalRulers("KE") {
		t.Fatal("traditional-ruler defaults")
	}
	t.Setenv("NSP_TRADITIONAL_RULERS", "on")
	if !TraditionalRulers("GH") {
		t.Fatal("NSP_TRADITIONAL_RULERS=on ignored")
	}
	t.Setenv("NSP_TRADITIONAL_RULERS", "off")
	if TraditionalRulers("NG") {
		t.Fatal("NSP_TRADITIONAL_RULERS=off ignored")
	}
}
