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

func TestCookiesAreSecureOverHTTPS(t *testing.T) {
	t.Setenv("NSP_SECURE_COOKIES", "")
	plain := httptest.NewRequest(http.MethodGet, "http://localhost/", nil)
	if SecureRequest(plain) {
		t.Fatal("plain HTTP marked secure")
	}
	proxied := httptest.NewRequest(http.MethodGet, "http://core-api/", nil)
	proxied.Header.Set("X-Forwarded-Proto", "https")
	if !SecureRequest(proxied) {
		t.Fatal("HTTPS behind a proxy not marked secure")
	}
	t.Setenv("NSP_SECURE_COOKIES", "true")
	if !SecureRequest(plain) {
		t.Fatal("NSP_SECURE_COOKIES ignored")
	}
}

func TestSecureCSRFCookieUsesHostPrefixAndRotates(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "https://nsp.example.test/", nil)
	first := httptest.NewRecorder()
	RefreshCSRFCookie(first, r)
	var firstToken string
	for _, cookie := range first.Result().Cookies() {
		if cookie.Name == "__Host-csrf_token" {
			firstToken = cookie.Value
			if !cookie.Secure || cookie.Path != "/" || cookie.Domain != "" || cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode {
				t.Fatalf("unsafe __Host- CSRF cookie attributes: %#v", cookie)
			}
		}
	}
	if firstToken == "" { t.Fatal("secure request did not receive __Host-csrf_token") }

	second := httptest.NewRecorder()
	RefreshCSRFCookie(second, r)
	var secondToken string
	for _, cookie := range second.Result().Cookies() {
		if cookie.Name == "__Host-csrf_token" { secondToken = cookie.Value }
	}
	if secondToken == "" || secondToken == firstToken { t.Fatal("CSRF token was not rotated") }
}

func TestAuthLogoutIsNotCSRFExempt(t *testing.T) {
	h := CSRFMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	request := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
	request.AddCookie(&http.Cookie{Name: "auth_token", Value: "session"})
	response := httptest.NewRecorder()
	h.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden { t.Fatalf("logout without CSRF proof returned %d, want 403", response.Code) }
}

func TestNonBrowserPreAuthRequestRemainsAvailable(t *testing.T) {
	h := CSRFMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	request := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
	response := httptest.NewRecorder()
	h.ServeHTTP(response, request)
	if response.Code != http.StatusNoContent { t.Fatalf("non-browser login returned %d, want 204", response.Code) }
}

func TestBrowserLoginRequiresCSRFProof(t *testing.T) {
	h := CSRFMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	request := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
	request.Header.Set("Origin", "https://dashboard.example.test")
	response := httptest.NewRecorder()
	h.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden { t.Fatalf("browser login without CSRF proof returned %d, want 403", response.Code) }
}

func TestSecureSafeRequestKeepsExistingHostPrefixedToken(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "https://nsp.example.test/", nil)
	r.AddCookie(&http.Cookie{Name: "__Host-csrf_token", Value: "existing"})
	h := CSRFMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusNoContent { t.Fatalf("GET returned %d", w.Code) }
	if cookies := w.Result().Cookies(); len(cookies) != 0 {
		t.Fatalf("safe request unexpectedly rotated an existing secure token: %#v", cookies)
	}
}

func TestSecureBrowserMutationRejectsLegacyUnprefixedToken(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "https://nsp.example.test/api/v1/auth/logout", nil)
	r.AddCookie(&http.Cookie{Name: "auth_token", Value: "session"})
	r.AddCookie(&http.Cookie{Name: "csrf_token", Value: "legacy"})
	r.Header.Set("Origin", "https://nsp.example.test")
	r.Header.Set("X-CSRF-Token", "legacy")
	h := CSRFMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden { t.Fatalf("legacy cookie accepted over HTTPS: got %d, want 403", w.Code) }
}
