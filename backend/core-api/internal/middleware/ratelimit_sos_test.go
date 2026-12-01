package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAnSOSIsNeverRateLimited(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	h := NewRateLimiter(1, 1).Handler(ok)
	send := func(method, path string) int {
		r := httptest.NewRequest(method, path, nil)
		r.RemoteAddr = "10.0.0.7:5555"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	send(http.MethodGet, "/api/v1/alerts")
	if send(http.MethodGet, "/api/v1/alerts") != http.StatusTooManyRequests {
		t.Fatal("the limiter is not limiting")
	}
	for i := 0; i < 5; i++ {
		if code := send(http.MethodPost, "/api/v1/sos"); code != http.StatusOK {
			t.Fatalf("SOS %d refused with %d", i, code)
		}
	}
}
