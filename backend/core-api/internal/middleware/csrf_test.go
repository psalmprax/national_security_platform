package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCSRFAppliesToCookieSessionsOnly(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	h := CSRFMiddleware(ok)
	do := func(setup func(r *http.Request)) int {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/alerts", nil)
		setup(r)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	// The mobile app: session in the Authorization header, no cookies.
	if code := do(func(r *http.Request) { r.Header.Set("Authorization", "Bearer token") }); code != http.StatusNoContent {
		t.Fatalf("bearer request: %d", code)
	}
	// A browser posting with only its session cookie (what a forged
	// cross-site request looks like) is refused.
	if code := do(func(r *http.Request) { r.AddCookie(&http.Cookie{Name: "auth_token", Value: "x"}) }); code != http.StatusForbidden {
		t.Fatalf("cookie request without CSRF token: %d", code)
	}
	// The dashboard sends the double-submit token.
	if code := do(func(r *http.Request) {
		r.AddCookie(&http.Cookie{Name: "auth_token", Value: "x"})
		r.AddCookie(&http.Cookie{Name: "csrf_token", Value: "abc"})
		r.Header.Set("X-CSRF-Token", "abc")
	}); code != http.StatusNoContent {
		t.Fatalf("cookie request with CSRF token: %d", code)
	}
	// "Bearer" must be the scheme, not just somewhere in the header.
	if code := do(func(r *http.Request) { r.Header.Set("Authorization", "Basic Bearer x") }); code != http.StatusForbidden {
		t.Fatalf("non-bearer authorization: %d", code)
	}
}
