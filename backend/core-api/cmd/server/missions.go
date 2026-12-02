package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"

	"national_security_platform/backend/core-api/internal/db"
	"national_security_platform/backend/core-api/internal/middleware"
	"national_security_platform/backend/core-api/internal/models"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var missionStep = map[string]int{"ASSIGNED": 0, "EN_ROUTE": 1, "ON_SITE": 2, "COMPLETED": 3}

// assetStatusFor is the asset state that follows a mission state.
var assetStatusFor = map[string]string{
	"EN_ROUTE":  "DISPATCHED",
	"ON_SITE":   "ENGAGED",
	"COMPLETED": "ACTIVE",
	"ABORTED":   "ACTIVE",
}

// validMissionTransition enforces the mission lifecycle. Commanders (managers)
// may move a live mission to any state, including ABORTED; agency officers may
// only advance their own missions forward through the steps.
func validMissionTransition(from, to string, manager bool) error {
	if _, ok := missionStep[to]; !ok && to != "ABORTED" {
		return fmt.Errorf("unknown status %q", to)
	}
	if from == "COMPLETED" || from == "ABORTED" {
		return errors.New("mission is already closed")
	}
	if from == to {
		return errors.New("mission is already in that state")
	}
	if manager {
		return nil
	}
	if to == "ABORTED" {
		return errors.New("only tactical command can abort a mission")
	}
	if missionStep[to] <= missionStep[from] {
		return errors.New("missions can only be moved forward")
	}
	return nil
}

func callerID(r *http.Request) uuid.UUID {
	s, _ := r.Context().Value(middleware.UserIDKey).(string)
	id, _ := uuid.Parse(s)
	return id
}

// callerAgency returns the agency the caller belongs to, if any.
func callerAgency(r *http.Request) (uuid.UUID, bool) {
	a, err := db.GetUserAgencyInfo(r.Context(), callerID(r))
	if err != nil || a == nil {
		return uuid.Nil, false
	}
	return a.ID, true
}

func handleCreateMission(w http.ResponseWriter, r *http.Request) {
	var req models.CreateMissionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "Invalid request"})
		return
	}
	alertID, errA := uuid.Parse(req.AlertID)
	assetID, errB := uuid.Parse(req.AssetID)
	if errA != nil || errB != nil {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "alert_id and asset_id must be valid IDs"})
		return
	}

	// ETA from the real asset-to-incident distance; nil when positions are unknown.
	var eta *int
	if meters, assetType, err := db.AssetRouteToAlert(r.Context(), assetID, alertID); err == nil {
		e := db.EstimateETAMinutes(meters, assetType)
		eta = &e
	} else if !errors.Is(err, db.ErrNotFound) {
		log.Printf("ETA estimate failed for asset %s: %v", assetID, err)
	}

	mission := &models.Mission{
		ID:           uuid.New(),
		AlertID:      alertID,
		AssetID:      assetID,
		CommanderID:  callerID(r),
		Status:       "ASSIGNED",
		Priority:     req.Priority,
		ETAMinutes:   eta,
		DispatchTime: time.Now(),
	}
	// Mission, asset status and audit entry commit together.
	rec := db.AuditRecord{ActorID: mission.CommanderID, EntityID: mission.ID, Action: "CREATE_MISSION",
		Changes:        map[string]interface{}{"alert_id": alertID, "asset_id": assetID, "priority": req.Priority, "eta_minutes": eta},
		Classification: "CONFIDENTIAL"}
	if err := db.Audited(r.Context(), rec, func(tx pgx.Tx) error {
		if err := db.CreateMission(r.Context(), tx, mission); err != nil {
			return err
		}
		return db.SetAssetStatus(r.Context(), tx, assetID, "DISPATCHED")
	}); err != nil {
		log.Printf("Failed to create mission: %v", err)
		respondJSON(w, http.StatusInternalServerError, Response{Success: false, Message: "Failed to create mission"})
		return
	}
	notify(func(ctx context.Context) { notifier.MissionCreated(ctx, mission.ID, mission.CommanderID) })
	respondJSON(w, http.StatusCreated, mission)
}

func handleGetActiveMissions(w http.ResponseWriter, r *http.Request) {
	var (
		missions []models.Mission
		err      error
	)
	if middleware.HasPermission(r.Context(), "missions.read") {
		missions, err = db.GetActiveMissions(r.Context())
	} else {
		agencyID, ok := callerAgency(r)
		if !ok {
			respondJSON(w, http.StatusForbidden, Response{Success: false, Message: "You are not assigned to an agency"})
			return
		}
		missions, err = db.GetActiveMissionsForAgency(r.Context(), agencyID)
	}
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, Response{Success: false, Message: "Failed to retrieve missions"})
		return
	}
	if missions == nil {
		missions = []models.Mission{}
	}
	respondJSON(w, http.StatusOK, missions)
}

func handleUpdateMissionStatus(w http.ResponseWriter, r *http.Request) {
	missionID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "Invalid mission ID"})
		return
	}
	var req struct {
		Status string `json:"status"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "Invalid request"})
		return
	}

	current, assetID, ownerAgency, err := db.MissionOwnership(r.Context(), missionID)
	if errors.Is(err, db.ErrNotFound) {
		respondJSON(w, http.StatusNotFound, Response{Success: false, Message: "Mission not found"})
		return
	}
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, Response{Success: false, Message: "Failed to load mission"})
		return
	}

	manager := middleware.HasPermission(r.Context(), "missions.manage")
	if !manager {
		agencyID, ok := callerAgency(r)
		if !ok || ownerAgency == nil || *ownerAgency != agencyID {
			respondJSON(w, http.StatusForbidden, Response{Success: false, Message: "This mission belongs to another agency"})
			return
		}
	}
	if err := validMissionTransition(current, req.Status, manager); err != nil {
		respondJSON(w, http.StatusConflict, Response{Success: false, Message: err.Error()})
		return
	}

	// Mission status, asset status and audit entry commit together.
	rec := db.AuditRecord{ActorID: callerID(r), EntityID: missionID, Action: "UPDATE_MISSION_STATUS",
		Changes: map[string]string{"from": current, "to": req.Status}, Classification: "CONFIDENTIAL"}
	if err := db.Audited(r.Context(), rec, func(tx pgx.Tx) error {
		if err := db.UpdateMissionStatus(r.Context(), tx, missionID, current, req.Status); err != nil {
			return err
		}
		if s, ok := assetStatusFor[req.Status]; ok {
			return db.SetAssetStatus(r.Context(), tx, assetID, s)
		}
		return nil
	}); err != nil {
		if errors.Is(err, db.ErrConflict) {
			respondJSON(w, http.StatusConflict, Response{Success: false, Message: "Someone else updated this mission meanwhile; reload and try again"})
			return
		}
		respondJSON(w, http.StatusInternalServerError, Response{Success: false, Message: "Failed to update mission"})
		return
	}
	actor, status := callerID(r), req.Status
	notify(func(ctx context.Context) { notifier.MissionStatus(ctx, missionID, actor, status) })
	respondJSON(w, http.StatusOK, Response{Success: true, Message: "Mission status updated"})
}
