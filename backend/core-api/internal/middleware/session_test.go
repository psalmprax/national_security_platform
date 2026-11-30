package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"national_security_platform/backend/core-api/internal/security"

	"github.com/google/uuid"
)

func withLookup(t *testing.T, fn func(ctx context.Context, id string) (SessionState, error)) {
	t.Helper()
	prev := SessionLookup
	SessionLookup = fn
	t.Cleanup(func() {
		SessionLookup = prev
		sessions.Range(func(k, _ any) bool { sessions.Delete(k); return true })
	})
}

func call(t *testing.T, token string) (int, string, string) {
	t.Helper()
	var role, clearance string
	h := AuthMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		role, _ = r.Context().Value(UserRoleKey).(string)
		clearance, _ = r.Context().Value(UserClearanceKey).(string)
	}))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code, role, clearance
}

func TestAuthUsesCurrentAccessNotTokenClaims(t *testing.T) {
	id := uuid.New()
	token, err := security.GenerateToken(id, "SECURITY_OFFICER", "TOP_SECRET")
	if err != nil {
		t.Fatal(err)
	}
	withLookup(t, func(ctx context.Context, uid string) (SessionState, error) {
		return SessionState{Role: "CYBER_ANALYST", Clearance: "RESTRICTED", Status: "ACTIVE"}, nil
	})
	code, role, clearance := call(t, token)
	if code != http.StatusOK || role != "CYBER_ANALYST" || clearance != "RESTRICTED" {
		t.Fatalf("got %d %s %s; a demotion must apply before the token expires", code, role, clearance)
	}
}

func TestAuthRejectsInactiveOrDeletedAccounts(t *testing.T) {
	id := uuid.New()
	token, _ := security.GenerateToken(id, "TACTICAL_COMMAND", "SECRET")

	withLookup(t, func(ctx context.Context, uid string) (SessionState, error) {
		return SessionState{Role: "TACTICAL_COMMAND", Clearance: "SECRET", Status: "SUSPENDED"}, nil
	})
	if code, _, _ := call(t, token); code != http.StatusUnauthorized {
		t.Fatalf("suspended account got %d", code)
	}

	withLookup(t, func(ctx context.Context, uid string) (SessionState, error) {
		return SessionState{}, ErrUnknownUser
	})
	if code, _, _ := call(t, token); code != http.StatusUnauthorized {
		t.Fatalf("deleted account got %d", code)
	}
}

func TestAuthFailsClosedWithoutStateButKeepsLastKnown(t *testing.T) {
	id := uuid.New()
	token, _ := security.GenerateToken(id, "SECURITY_OFFICER", "TOP_SECRET")
	down := errors.New("db down")

	withLookup(t, func(ctx context.Context, uid string) (SessionState, error) { return SessionState{}, down })
	if code, _, _ := call(t, token); code != http.StatusServiceUnavailable {
		t.Fatalf("with no known state the token's claims must not be trusted; got %d", code)
	}

	// Known state, then the database fails: the last known (not the token's) applies.
	sessions.Store(id.String(), cachedSession{state: SessionState{Role: "CYBER_ANALYST", Clearance: "RESTRICTED", Status: "ACTIVE"}})
	code, role, clearance := call(t, token)
	if code != http.StatusOK || role != "CYBER_ANALYST" || clearance != "RESTRICTED" {
		t.Fatalf("got %d %s %s", code, role, clearance)
	}
}
