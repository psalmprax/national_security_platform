package identity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBuiltInSchemes(t *testing.T) {
	t.Setenv("NSP_ID_CHECK", "")
	t.Setenv("NSP_ID_PATTERN", "")
	cases := []struct {
		country, in, want string
		ok                bool
	}{
		{"NG", "123 4567 8901", "12345678901", true},
		{"NG", "1234567890", "", false},
		{"GH", "gha 123456789 1", "GHA-123456789-1", true},
		{"GH", "GHA-12345678-1", "GHA-12345678-1", true},
		{"GH", "123456789", "", false},
		{"KE", "12345678", "12345678", true},
		{"KE", "1234567890", "", false},
		{"UG", "cm12345678abcd", "CM12345678ABCD", true},
		{"UG", "CX12345678ABCD", "", false},
		{"TZ", "19900101-12345-00001-23", "19900101123450000123", true},
		{"RW", "1 1990 8 0012345 0 12", "1199080012345012", true},
		// South Africa: a valid date and Luhn check digit.
		{"ZA", "8001015009087", "8001015009087", true},
		{"ZA", "8001015009088", "", false},
		{"ZA", "8013015009087", "", false},
		// India: Verhoeff check digit; never starts with 0 or 1.
		{"IN", "2345 6789 0124", "234567890124", true},
		{"IN", "2345 6789 0123", "", false},
		{"IN", "1234 5678 9012", "", false},
		{"PK", "3520212345671", "35202-1234567-1", true},
		{"BR", "529.982.247-25", "52998224725", true},
		{"BR", "529.982.247-26", "", false},
		{"BR", "111.111.111-11", "", false},
		{"EG", "29001011234567", "29001011234567", true},
		{"EG", "29013011234567", "", false},
		{"ID", "3174 0145 0390 0001", "3174014503900001", true}, // a woman: day 05 written 45
		{"ID", "3174019903900001", "", false},
	}
	for _, c := range cases {
		s := For(c.country)
		if s == nil {
			t.Fatalf("%s: no scheme", c.country)
		}
		got, err := s.Validate(c.in)
		if c.ok && (err != nil || got != c.want) {
			t.Errorf("%s %q: got %q, %v; want %q", c.country, c.in, got, err, c.want)
		}
		if !c.ok && err == nil {
			t.Errorf("%s %q: accepted as %q", c.country, c.in, got)
		}
	}
}

func TestCountriesWithoutASchemeAndOverrides(t *testing.T) {
	t.Setenv("NSP_ID_PATTERN", "")
	if For("FR") != nil {
		t.Fatal("France has no built-in scheme")
	}
	t.Setenv("NSP_ID_CHECK", "off")
	if For("NG") != nil {
		t.Fatal("NSP_ID_CHECK=off should turn the check off")
	}
	t.Setenv("NSP_ID_CHECK", "")
	t.Setenv("NSP_ID_PATTERN", `^\d{10}$`)
	t.Setenv("NSP_ID_CHARS", "digits")
	t.Setenv("NSP_ID_CHECKSUM", "luhn")
	t.Setenv("NSP_ID_CODE", "NNI")
	s := For("CI")
	if s == nil || s.Code != "NNI" || !s.Numeric {
		t.Fatalf("custom scheme not built: %+v", s)
	}
	if _, err := s.Validate("79927398713"); err == nil {
		t.Fatal("11 digits accepted for a 10-digit pattern")
	}
	if _, err := s.Validate("7992739871"); err == nil {
		t.Fatal("bad Luhn digit accepted")
	}
	if _, err := s.Validate("7992739875"); err != nil {
		t.Fatalf("valid custom number refused: %v", err)
	}
}

func TestEveryBuiltInSchemeHasItsDetails(t *testing.T) {
	for _, c := range Countries() {
		s := For(c)
		if s.Code == "" || s.Label == "" || s.Authority == "" || s.Example == "" || s.MaxLength == 0 {
			t.Errorf("%s: incomplete scheme %+v", c, s)
		}
	}
}

func TestVerifiers(t *testing.T) {
	s := For("GH")
	t.Setenv("NSP_ID_VERIFY_URL", "")
	t.Setenv("ENV", "production")
	if _, err := VerifierFromEnv(s); err != ErrNoVerifier {
		t.Fatal("production must not fall back to the simulator")
	}
	t.Setenv("ENV", "development")
	v, err := VerifierFromEnv(s)
	if err != nil || !strings.Contains(v.Name(), "simulator") {
		t.Fatalf("development should use the simulator: %v", err)
	}
	if r, _ := v.Verify(context.Background(), Request{IDNumber: "GHA-123456789-1"}); !r.Matched {
		t.Fatal("simulator should match")
	}
	if r, _ := v.Verify(context.Background(), Request{IDNumber: "GHA-123456789-0"}); r.Matched {
		t.Fatal("simulator should not find numbers ending in 0")
	}

	var seen Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer s3cret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		json.NewDecoder(r.Body).Decode(&seen)
		json.NewEncoder(w).Encode(Result{Matched: seen.FullName == "Ama Mensah", Reference: "NIA-42"})
	}))
	defer srv.Close()
	t.Setenv("ENV", "production")
	t.Setenv("NSP_ID_VERIFY_URL", srv.URL)
	t.Setenv("NSP_ID_VERIFY_TOKEN", "s3cret")
	v, err = VerifierFromEnv(s)
	if err != nil || v.Name() != s.Authority {
		t.Fatalf("service verifier: %v %v", v, err)
	}
	r, err := v.Verify(context.Background(), Request{Country: "GH", Scheme: s.Code, IDNumber: "GHA-123456789-1", FullName: "Ama Mensah"})
	if err != nil || !r.Matched || r.Reference != "NIA-42" || seen.IDNumber != "GHA-123456789-1" {
		t.Fatalf("got %+v %v (sent %+v)", r, err, seen)
	}
	t.Setenv("NSP_ID_VERIFY_TOKEN", "wrong")
	v, _ = VerifierFromEnv(s)
	if _, err := v.Verify(context.Background(), Request{IDNumber: "GHA-123456789-1"}); err == nil {
		t.Fatal("a refused request must be an error, never a match")
	}
}

func TestCheckDigitAlgorithms(t *testing.T) {
	// Published worked examples: Verhoeff 236 → 3, Luhn 7992739871 → 3.
	if !verhoeff("2363") || verhoeff("2364") {
		t.Fatal("Verhoeff")
	}
	if !luhn("79927398713") || luhn("79927398710") {
		t.Fatal("Luhn")
	}
}
