package handlers

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestExportUserData_Unauthorized(t *testing.T) {
	h := &Handler{}
	req, _ := http.NewRequest("GET", "/api/v1/user/export", nil)
	rr := httptest.NewRecorder()

	h.ExportUserData(rr, req)

	assert.Equal(t, http.StatusUnauthorized, rr.Code)
}

func TestDeleteUserAccount_Unauthorized(t *testing.T) {
	h := &Handler{}
	req, _ := http.NewRequest("DELETE", "/api/v1/user/delete", nil)
	rr := httptest.NewRecorder()

	h.DeleteUserAccount(rr, req)

	assert.Equal(t, http.StatusUnauthorized, rr.Code)
}

func TestUserDataIgnoresSpoofedHeader(t *testing.T) {
	// A client-supplied X-User-ID must never select whose data is exported or
	// deleted; without a session the request is refused.
	h := &Handler{}
	for _, call := range []struct {
		method string
		fn     http.HandlerFunc
	}{{"GET", h.ExportUserData}, {"DELETE", h.DeleteUserAccount}} {
		req, _ := http.NewRequest(call.method, "/api/v1/user/x", nil)
		req.Header.Set("X-User-ID", "11111111-1111-1111-1111-111111111111")
		rr := httptest.NewRecorder()
		call.fn(rr, req)
		assert.Equal(t, http.StatusUnauthorized, rr.Code, call.method)
	}
}
