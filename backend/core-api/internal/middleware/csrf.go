package middleware

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"os"
	"strings"
	"time"
)

// CSRFMiddleware implements a simple double-submit cookie pattern
func CSRFMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 1. Skip check for safe methods
		if r.Method == "GET" || r.Method == "HEAD" || r.Method == "OPTIONS" || r.Method == "TRACE" {
			// Ensure a CSRF token exists for the next request
			if _, err := r.Cookie(csrfCookieName(r)); err != nil {
				setCSRFCookie(w, r)
			}
			next.ServeHTTP(w, r)
			return
		}

		// 2. Skip check only for explicit machine-authenticated endpoints.
		path := r.URL.Path
		// SMS and USSD gateways and partner deployments prove who they are
		// with a token or a signature, never a browser cookie.
		if strings.HasPrefix(path, "/api/v1/inbound/") || path == "/api/v1/exchange/incidents" || path == "/api/v1/exchange/acks" {
			next.ServeHTTP(w, r)
			return
		}
		if path == "/api/v1/tips/submit" ||
			path == "/api/v1/events/stream" ||
			path == "/api/v1/logs" ||
			path == "/api/v1/logs/batch" {
			next.ServeHTTP(w, r)
			return
		}

		// 2b. Requests that carry their session in an Authorization header
		// (the mobile app, devices, scripts) cannot be forged by another site:
		// a browser only attaches cookies on its own, never this header. The
		// double-submit check is for cookie sessions (the dashboard).
		if strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			next.ServeHTTP(w, r)
			return
		}

		// Browser requests are identified by standard Fetch Metadata or origin
		// headers. A native client without cookies/browser metadata can still
		// call pre-authentication endpoints such as login; authenticated browser
		// sessions always carry the CSRF cookie and must prove possession.
		csrfName := csrfCookieName(r)
		_, authCookieErr := r.Cookie("auth_token")
		_, csrfCookieErr := r.Cookie(csrfName)
		hasAuthCookie := authCookieErr == nil
		hasCSRFCookie := csrfCookieErr == nil
		browserRequest := r.Header.Get("Origin") != "" ||
			r.Header.Get("Referer") != "" ||
			r.Header.Get("Sec-Fetch-Site") != "" ||
			r.Header.Get("Authorization") != "" ||
			hasAuthCookie || hasCSRFCookie
		if !browserRequest {
			next.ServeHTTP(w, r)
			return
		}

		// 3. Extract tokens
		cookie, err := r.Cookie(csrfName)
		if err != nil {
			http.Error(w, "CSRF token missing in cookie", http.StatusForbidden)
			return
		}

		header := r.Header.Get("X-CSRF-Token")
		if header == "" {
			http.Error(w, "CSRF token missing in header", http.StatusForbidden)
			return
		}

		// 3. Compare tokens
		if cookie.Value != header {
			http.Error(w, "CSRF token mismatch", http.StatusForbidden)
			return
		}

		next.ServeHTTP(w, r)
	})
}

// RefreshCSRFCookie rotates the readable double-submit token on authentication
// transitions. Over HTTPS it uses the __Host- prefix, which forbids Domain
// scoping and requires Secure + Path=/, protecting against sibling-subdomain
// cookie injection. Local HTTP development retains the legacy cookie name.
func RefreshCSRFCookie(w http.ResponseWriter, r *http.Request) {
	setCSRFCookie(w, r)
}

func csrfCookieName(r *http.Request) string {
	if SecureRequest(r) {
		return "__Host-csrf_token"
	}
	return "csrf_token"
}

func setCSRFCookie(w http.ResponseWriter, r *http.Request) {
	secure := SecureRequest(r)
	name := csrfCookieName(r)
	token := generateRandomToken(32)
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    token,
		Path:     "/",
		HttpOnly: false, // Must be readable by frontend JS
		Secure:   secure,
		SameSite: http.SameSiteStrictMode,
	})
	if secure {
		// Expire the former unprefixed cookie so it cannot shadow the host-only
		// token in older browsers or survive a deployment upgrade.
		http.SetCookie(w, &http.Cookie{
			Name: "csrf_token", Value: "", Path: "/", MaxAge: -1,
			Expires: time.Unix(0, 0), Secure: true, SameSite: http.SameSiteStrictMode,
		})
	}
}

func generateRandomToken(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return ""
	}
	return hex.EncodeToString(b)
}

// SecureRequest reports whether cookies should be marked Secure: the
// request came over HTTPS (directly or through a proxy that says so), or
// NSP_SECURE_COOKIES=true. Plain HTTP stays possible for local development.
func SecureRequest(r *http.Request) bool {
	if r == nil {
		return false
	}
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		return true
	}
	return strings.EqualFold(os.Getenv("NSP_SECURE_COOKIES"), "true")
}
