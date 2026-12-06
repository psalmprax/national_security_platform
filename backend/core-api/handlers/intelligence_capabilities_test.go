package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"national_security_platform/backend/core-api/internal/middleware"
)

func TestIntelligenceClearanceRankFailsClosed(t *testing.T) {
	cases := []struct {
		name string
		value any
		want int
		ok bool
	}{
		{name: "top secret", value: "TOP_SECRET", want: 5, ok: true},
		{name: "secret normalized", value: "secret", want: 4, ok: true},
		{name: "unclassified", value: "UNCLASSIFIED", want: 1, ok: true},
		{name: "unknown", value: "SPECIAL_ACCESS", ok: false},
		{name: "empty", value: "", ok: false},
		{name: "missing", ok: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/api/v1/intelligence/capabilities", nil)
			if tc.value != nil {
				r = r.WithContext(context.WithValue(r.Context(), middleware.UserClearanceKey, tc.value))
			}
			got, ok := intelligenceClearanceRank(r)
			if ok != tc.ok || got != tc.want {
				t.Fatalf("intelligenceClearanceRank() = (%d, %t), want (%d, %t)", got, ok, tc.want, tc.ok)
			}
		})
	}
}
