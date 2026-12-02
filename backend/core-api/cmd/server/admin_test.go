package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"national_security_platform/backend/core-api/internal/middleware"
)

func asRole(role string) *http.Request {
	r := httptest.NewRequest(http.MethodPut, "/", nil)
	return r.WithContext(context.WithValue(r.Context(), middleware.UserRoleKey, role))
}

func TestOwnRoleCannotBeEdited(t *testing.T) {
	if !isOwnRole(asRole("SECURITY_OFFICER"), "security_officer") {
		t.Error("case must not let a caller edit their own role")
	}
	if !isOwnRole(asRole("ACCESS_CLERK"), " ACCESS_CLERK ") {
		t.Error("whitespace must not let a caller edit their own role")
	}
	if isOwnRole(asRole("SECURITY_OFFICER"), "TACTICAL_COMMAND") {
		t.Error("other roles are editable")
	}
}

func TestOwnRoleEditIsRefusedBeforeAnyLookup(t *testing.T) {
	// saveRole must refuse before touching the database (none in this test).
	req := asRole("ACCESS_CLERK")
	rec := httptest.NewRecorder()
	req.Body = io.NopCloser(strings.NewReader(`{"description":"x","permissions":["view.access","roles.manage","alerts.read"]}`))
	saveRole(rec, req, "ACCESS_CLERK", false)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("editing own role returned %d", rec.Code)
	}
}
