package middleware

import (
	"context"
	"net/http"
)

type fastLaneKey struct{}

// FastLane marks requests that must not wait behind routine traffic (an
// SOS), so what they need on the way in — the session check — uses the
// database connections kept for them (db.Fast) too.
func FastLane(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/api/v1/sos" {
			r = r.WithContext(context.WithValue(r.Context(), fastLaneKey{}, true))
		}
		next.ServeHTTP(w, r)
	})
}

// IsFastLane reports whether the request was marked by FastLane.
func IsFastLane(ctx context.Context) bool {
	v, _ := ctx.Value(fastLaneKey{}).(bool)
	return v
}
