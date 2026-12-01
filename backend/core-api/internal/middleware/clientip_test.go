package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"national_security_platform/backend/core-api/internal/security"

	"github.com/google/uuid"
)

func req(peer string, xff ...string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/api/v1/alerts", nil)
	r.RemoteAddr = peer
	for _, h := range xff {
		r.Header.Add("X-Forwarded-For", h)
	}
	return r
}

func TestForwardedAddressesCountOnlyFromTrustedProxies(t *testing.T) {
	trusted := ParseTrustedProxies("10.0.0.0/8")
	cases := []struct {
		name string
		r    *http.Request
		want string
	}{
		{"direct client ignores its own header", req("203.0.113.9:4000", "1.2.3.4"), "203.0.113.9"},
		{"through the gateway", req("10.0.0.5:4000", "198.51.100.7"), "198.51.100.7"},
		{"spoofed entry left of the real one", req("10.0.0.5:4000", "1.2.3.4, 198.51.100.7"), "198.51.100.7"},
		{"two trusted hops", req("10.0.0.5:4000", "198.51.100.7, 10.1.2.3"), "198.51.100.7"},
		{"header split over two lines", req("10.0.0.5:4000", "1.2.3.4", "198.51.100.7"), "198.51.100.7"},
		{"garbage stops the walk", req("10.0.0.5:4000", "198.51.100.7, nonsense"), "10.0.0.5"},
		{"proxy without a header", req("10.0.0.5:4000"), "10.0.0.5"},
	}
	for _, c := range cases {
		if got := ResolveClientIP(c.r, trusted); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
	r := req("10.0.0.5:4000")
	r.Header.Set("X-Real-IP", "198.51.100.8")
	if got := ResolveClientIP(r, trusted); got != "198.51.100.8" {
		t.Errorf("X-Real-IP from a proxy: got %s", got)
	}
	r = req("203.0.113.9:4000")
	r.Header.Set("X-Real-IP", "198.51.100.8")
	if got := ResolveClientIP(r, trusted); got != "203.0.113.9" {
		t.Errorf("X-Real-IP from a client: got %s", got)
	}
}

func TestTrustedProxySettings(t *testing.T) {
	if n := len(ParseTrustedProxies("")); n != 2 {
		t.Fatalf("default should be loopback only, got %d ranges", n)
	}
	if n := len(ParseTrustedProxies("none")); n != 0 {
		t.Fatalf("none trusts nobody, got %d", n)
	}
	if n := len(ParseTrustedProxies("private, 203.0.113.1, bad")); n != 5 {
		t.Fatalf("private plus one address: got %d ranges", n)
	}
}

func TestSignedInUsersBehindOneAddressHaveTheirOwnAllowance(t *testing.T) {
	t.Setenv("JWT_SECRET", "ci_test_secret")
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	rl := NewRateLimiter(0, 0)
	rl.User = Limit{1, 2}
	rl.Anon = Limit{1, 2}
	rl.Auth = Limit{1, 1}
	h := rl.Handler(ok)

	office := "198.51.100.20:1000"
	send := func(path, token string) int {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.RemoteAddr = office
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	tokens := make([]string, 5)
	for i := range tokens {
		tok, err := security.GenerateToken(uuid.New(), "ANALYST", "SECRET")
		if err != nil {
			t.Fatal(err)
		}
		tokens[i] = tok
	}
	// Five colleagues each use their full allowance from the same address.
	for _, tok := range tokens {
		for i := 0; i < 2; i++ {
			if code := send("/api/v1/alerts", tok); code != http.StatusOK {
				t.Fatalf("a colleague was throttled by the others: %d", code)
			}
		}
	}
	// Each one's own allowance still applies.
	if send("/api/v1/alerts", tokens[0]) != http.StatusTooManyRequests {
		t.Fatal("a user's own limit is not applied")
	}
	// Without a session the address's allowance applies.
	send("/api/v1/deployment", "")
	send("/api/v1/deployment", "")
	if send("/api/v1/deployment", "") != http.StatusTooManyRequests {
		t.Fatal("anonymous requests are not limited by address")
	}
	// A forged token counts as no session.
	if send("/api/v1/alerts", "forged.token.value") != http.StatusTooManyRequests {
		t.Fatal("an invalid token got its own allowance")
	}
	// Sign-in is limited by address even with a token.
	send("/api/v1/auth/login", tokens[1])
	if send("/api/v1/auth/login", tokens[2]) != http.StatusTooManyRequests {
		t.Fatal("sign-in is not limited by address")
	}
}

func TestIdleAllowancesAreForgotten(t *testing.T) {
	rl := NewRateLimiter(1, 1)
	now := time.Unix(1_700_000_000, 0)
	rl.now = func() time.Time { return now }
	for i := 0; i < 100; i++ {
		rl.Allow("ip:"+uuid.NewString(), rl.Anon)
	}
	now = now.Add(10 * time.Minute)
	rl.Allow("ip:fresh", rl.Anon)
	if n := rl.Size(); n != 1 {
		t.Fatalf("idle allowances kept: %d", n)
	}
}

func TestLimitSetting(t *testing.T) {
	if l := ParseLimit("30/90", Limit{1, 1}); l.Rate != 30 || l.Burst != 90 {
		t.Fatalf("got %+v", l)
	}
	if l := ParseLimit("oops", Limit{1, 1}); l.Rate != 1 {
		t.Fatalf("bad value should keep the default, got %+v", l)
	}
}
