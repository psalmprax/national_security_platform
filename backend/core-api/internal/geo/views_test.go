package geo

import "testing"

func TestBorderViews(t *testing.T) {
	t.Setenv("NSP_BORDER_VIEW", "")
	for code, want := range map[string]string{"IN": "IN", "CN": "CN", "PK": "PK", "MA": "MA", "GH": "", "NG": "", "KE": ""} {
		if got := BorderView(code); got != want {
			t.Errorf("BorderView(%s) = %q, want %q", code, got, want)
		}
	}
	t.Setenv("NSP_BORDER_VIEW", "default")
	if BorderView("IN") != "" {
		t.Fatal("NSP_BORDER_VIEW=default ignored")
	}
	t.Setenv("NSP_BORDER_VIEW", "usa")
	if BorderView("IN") != "US" {
		t.Fatal("NSP_BORDER_VIEW=usa not read as the US view")
	}
}

func TestDisputedPlacesFollowTheDeploymentsView(t *testing.T) {
	in, _ := Lookup("IN")
	cn, _ := Lookup("CN")
	gilgit := [2]float64{74.31, 35.92}   // administered by Pakistan, claimed by India
	itanagar := [2]float64{93.61, 27.08} // administered by India, claimed by China

	// De facto (Natural Earth's default): Gilgit is Pakistan's.
	if iso, _, out := NewLocator(InView(in, ""), nil).Outside(gilgit[0], gilgit[1]); !out || iso != "PK" {
		t.Fatalf("default view: Gilgit placed in %q (%v)", iso, out)
	}
	// India's view: Gilgit is India's own.
	if _, _, out := NewLocator(InView(in, "IN"), nil).Outside(gilgit[0], gilgit[1]); out {
		t.Fatal("India's view: Gilgit placed outside India")
	}
	// India's view, Itanagar is India's; China's view, it is China's.
	if _, _, out := NewLocator(InView(in, "IN"), nil).Outside(itanagar[0], itanagar[1]); out {
		t.Fatal("India's view: Itanagar placed outside India")
	}
	if _, _, out := NewLocator(InView(cn, "CN"), nil).Outside(itanagar[0], itanagar[1]); out {
		t.Fatal("China's view: Itanagar placed outside China")
	}

	t.Setenv("NSP_BORDER_VIEW", "")
	t.Setenv("NSP_COUNTRY", "IN")
	c, err := DeploymentCountry()
	if err != nil || c.View != "IN" {
		t.Fatalf("India's deployment view %q (%v)", c.View, err)
	}
	d := Describe(c, nil, "", AreaSummary{}, nil)
	if d.Map.BorderView != "IN" || d.OutlineSource != ViewsSource() || d.Map.Worldview != "IN" {
		t.Fatalf("description: view %q, source %q, worldview %q", d.Map.BorderView, d.OutlineSource, d.Map.Worldview)
	}
	if InView(nil, "IN") != nil || InView(in, "") != in {
		t.Fatal("InView passthrough")
	}
}
