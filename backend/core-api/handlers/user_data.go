package handlers

import (
	"encoding/json"
	"net/http"

	"national_security_platform/backend/core-api/internal/db"
	"national_security_platform/backend/core-api/internal/middleware"
	"national_security_platform/backend/core-api/internal/models"
	"national_security_platform/backend/core-api/internal/security"

	"github.com/google/uuid"
)

// ExportUserData handles NDPR data portability requests
func (h *Handler) ExportUserData(w http.ResponseWriter, r *http.Request) {
	// The subject is always the signed-in caller. (This used to come from a
	// client-supplied X-User-ID header, which let any user export or delete
	// any other user's account.)
	userID, ok := sessionUserID(r)
	if !ok {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	// 1. Get User Profile
	user, err := db.GetUserByID(r.Context(), userID)
	if err != nil {
		http.Error(w, "User not found", http.StatusNotFound)
		return
	}

	// 2. Get User Alerts. These are the caller's own reports, so they get the
	// text back in plain form whatever its classification.
	alerts, err := db.GetUserAlerts(r.Context(), userID)
	if err != nil {
		alerts = []models.Alert{} // Fallback to empty
	}
	for i := range alerts {
		if alerts[i].ContentText != nil {
			if plain, err := security.Decrypt(*alerts[i].ContentText); err == nil {
				alerts[i].ContentText = &plain
			}
		}
	}

	// 3. Compile Data Package
	dataPackage := struct {
		Profile *models.User   `json:"profile"`
		Alerts  []models.Alert `json:"alerts"`
		Notice  string         `json:"compliance_notice"`
	}{
		Profile: user,
		Alerts:  alerts,
		Notice:  "This data is exported in accordance with NDPR Right to Data Portability.",
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", "attachment; filename=user_data_export.json")
	json.NewEncoder(w).Encode(dataPackage)
}

// DeleteUserAccount handles NDPR "Right to be Forgotten" requests
func (h *Handler) DeleteUserAccount(w http.ResponseWriter, r *http.Request) {
	// The subject is always the signed-in caller. (This used to come from a
	// client-supplied X-User-ID header, which let any user export or delete
	// any other user's account.)
	userID, ok := sessionUserID(r)
	if !ok {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	if err := db.DeleteUserData(r.Context(), userID); err != nil {
		h.logger.Printf("Failed to delete user data: %v", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	// Ends the session everywhere, including the app's broker connection.
	middleware.InvalidateSession(userID.String())

	w.WriteHeader(http.StatusNoContent)
}

// sessionUserID returns the authenticated caller's ID, as set by AuthMiddleware.
func sessionUserID(r *http.Request) (uuid.UUID, bool) {
	s, _ := r.Context().Value(middleware.UserIDKey).(string)
	id, err := uuid.Parse(s)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, false
	}
	return id, true
}
