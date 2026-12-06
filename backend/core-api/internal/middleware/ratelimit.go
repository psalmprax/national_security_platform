package middleware

import (
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"national_security_platform/backend/core-api/internal/security"

	"golang.org/x/time/rate"
)

// Limit is a request rate and the burst allowed above it.
type Limit struct {
	Rate  rate.Limit
	Burst int
}

// RateLimiter gives each signed-in user their own allowance, and each
// address its own for requests without a session. Many people share one
// address (an agency office, a campus, a mobile carrier's NAT), so counting
// signed-in users by address would throttle a whole office's dashboards
// together. Sign-in requests are counted by address, more strictly, to slow
// password guessing.
type RateLimiter struct {
	mu        sync.Mutex
	buckets   map[string]*bucket
	lastSweep time.Time

	User, Anon, Auth Limit
	now              func() time.Time
}

type bucket struct {
	lim  *rate.Limiter
	seen time.Time
}

// NewRateLimiter applies one limit to every class of request.
func NewRateLimiter(r rate.Limit, b int) *RateLimiter {
	l := Limit{r, b}
	return &RateLimiter{buckets: map[string]*bucket{}, User: l, Anon: l, Auth: l, now: time.Now}
}

// RateLimiterFromEnv reads NSP_RATE_USER (default 20/60: 20 requests a
// second, bursts of 60), NSP_RATE_ANON (10/30) and NSP_RATE_AUTH (5/10).
func RateLimiterFromEnv() *RateLimiter {
	rl := NewRateLimiter(0, 0)
	rl.User = ParseLimit(os.Getenv("NSP_RATE_USER"), Limit{20, 60})
	rl.Anon = ParseLimit(os.Getenv("NSP_RATE_ANON"), Limit{10, 30})
	rl.Auth = ParseLimit(os.Getenv("NSP_RATE_AUTH"), Limit{5, 10})
	return rl
}

// ParseLimit reads "rate/burst" (for example "20/60"), or returns def.
func ParseLimit(v string, def Limit) Limit {
	parts := strings.SplitN(strings.TrimSpace(v), "/", 2)
	if len(parts) != 2 {
		return def
	}
	r, err1 := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
	b, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err1 != nil || err2 != nil || r <= 0 || b <= 0 {
		return def
	}
	return Limit{rate.Limit(r), b}
}

// unlimited paths are never turned away here: an SOS, and SMS and USSD
// gateways, which carry many people's reports from one address and limit
// each sender's number themselves (internal/inbound). Partner deployments
// send a few messages a second at most and stay within the limit.
func unlimited(r *http.Request) bool {
	p := r.URL.Path
	if r.Method == http.MethodPost && p == "/api/v1/sos" {
		return true
	}
	return strings.HasPrefix(p, "/api/v1/inbound/")
}

// key decides whose allowance a request uses.
func (rl *RateLimiter) key(r *http.Request) (string, Limit) {
	if strings.HasPrefix(r.URL.Path, "/api/v1/auth/") {
		return "auth:" + ClientIP(r), rl.Auth
	}
	if uid := sessionUser(r); uid != "" {
		return "user:" + uid, rl.User
	}
	return "ip:" + ClientIP(r), rl.Anon
}

// sessionUser is the user a request's token names, if the token is valid.
func sessionUser(r *http.Request) string {
	tok := ""
	if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
		tok = strings.TrimPrefix(h, "Bearer ")
	} else if c, err := r.Cookie("auth_token"); err == nil {
		tok = c.Value
	}
	if tok == "" {
		return ""
	}
	claims, err := security.VerifyToken(tok)
	if err != nil || claims.UserID == "" {
		return ""
	}
	return claims.UserID
}

// Allow reports whether a request under key may go ahead.
func (rl *RateLimiter) Allow(key string, l Limit) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	now := rl.now()
	if now.Sub(rl.lastSweep) > time.Minute {
		for k, b := range rl.buckets {
			if now.Sub(b.seen) > 5*time.Minute {
				delete(rl.buckets, k)
			}
		}
		rl.lastSweep = now
	}
	b, ok := rl.buckets[key]
	if !ok {
		b = &bucket{lim: rate.NewLimiter(l.Rate, l.Burst)}
		rl.buckets[key] = b
	}
	b.seen = now
	return b.lim.AllowN(now, 1)
}

// Size is the number of allowances being tracked.
func (rl *RateLimiter) Size() int {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	return len(rl.buckets)
}

// Handler returns the middleware handler.
func (rl *RateLimiter) Handler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if unlimited(r) {
			next.ServeHTTP(w, r)
			return
		}
		key, l := rl.key(r)
		if !rl.Allow(key, l) {
			w.Header().Set("Retry-After", "1")
			http.Error(w, "Limit exceeded", http.StatusTooManyRequests)
			return
		}
		next.ServeHTTP(w, r)
	})
}
