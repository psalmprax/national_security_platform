package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"national_security_platform/backend/core-api/internal/db"
	"national_security_platform/backend/core-api/internal/middleware"
	"national_security_platform/backend/core-api/internal/models"
	"national_security_platform/backend/core-api/internal/rbac"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var clearanceLevels = []string{"UNCLASSIFIED", "RESTRICTED", "CONFIDENTIAL", "SECRET", "TOP_SECRET"}

func normLevel(s string) string {
	return strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(s), " ", "_"))
}

func validLevel(s string) bool {
	for _, l := range clearanceLevels {
		if l == s {
			return true
		}
	}
	return false
}

func callerRole(r *http.Request) string {
	s, _ := r.Context().Value(middleware.UserRoleKey).(string)
	return s
}

func callerClearance(r *http.Request) string {
	s, _ := r.Context().Value(middleware.UserClearanceKey).(string)
	return s
}

// canAssignRole enforces rbac.Grantable: administrative permissions in the
// role must already be held by the caller; only ADMIN can grant ADMIN.
func canAssignRole(r *http.Request, role string) error {
	actor := callerRole(r)
	if actor == rbac.AdminRole {
		return nil
	}
	if role == rbac.AdminRole {
		return errors.New("only an administrator can grant the ADMIN role")
	}
	if !rbac.Grantable(rbac.PermissionsOf(r.Context(), role), rbac.PermissionSet(r.Context(), actor)) {
		return rbac.ErrPrivilegeEscalation
	}
	return nil
}

// canManageUser stops officers from changing the access of anyone whose
// current role or clearance exceeds their own (no demoting a superior).
func canManageUser(r *http.Request, user *models.User) error {
	if err := canAssignRole(r, strings.ToUpper(user.Role)); err != nil {
		return errors.New("this user holds administrative permissions you do not; ask someone with broader access")
	}
	if db.Rank(normLevel(user.ClearanceLevel)) > db.Rank(callerClearance(r)) {
		return errors.New("this user's clearance is above your own")
	}
	return nil
}

func canGrantClearance(r *http.Request, level string) error {
	if db.Rank(level) > db.Rank(callerClearance(r)) {
		return errors.New("you cannot grant a clearance above your own")
	}
	return nil
}

// handleMe returns the signed-in user and the permissions their session holds.
func handleMe(w http.ResponseWriter, r *http.Request) {
	user, err := db.GetUserByID(r.Context(), callerID(r))
	if err != nil {
		respondJSON(w, http.StatusNotFound, Response{Success: false, Message: "User not found"})
		return
	}
	user.PasswordHash = nil
	role := callerRole(r)
	respondJSON(w, http.StatusOK, meResponse{User: user, SessionRole: role, Permissions: rbac.PermissionsOf(r.Context(), role)})
}

// meResponse is the user record plus the permissions of the session's role.
// The role in the session token is what the API enforces, so it is reported
// separately in case an administrator has changed the stored role since sign-in.
type meResponse struct {
	*models.User
	SessionRole string   `json:"session_role"`
	Permissions []string `json:"permissions"`
}

// ---------------- users ----------------

func targetUserID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "Invalid user ID"})
		return uuid.Nil, false
	}
	if id == callerID(r) {
		respondJSON(w, http.StatusForbidden, Response{Success: false, Message: "You cannot change your own access"})
		return uuid.Nil, false
	}
	return id, true
}

func handleUpdateUserClearance(w http.ResponseWriter, r *http.Request) {
	id, ok := targetUserID(w, r)
	if !ok {
		return
	}
	var req struct {
		Level string `json:"level"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "Invalid request"})
		return
	}
	level := normLevel(req.Level)
	if !validLevel(level) {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "Unknown clearance level"})
		return
	}
	if err := canGrantClearance(r, level); err != nil {
		respondJSON(w, http.StatusForbidden, Response{Success: false, Message: err.Error()})
		return
	}
	user, err := db.GetUserByID(r.Context(), id)
	if err != nil {
		respondJSON(w, http.StatusNotFound, Response{Success: false, Message: "User not found"})
		return
	}
	if err := canManageUser(r, user); err != nil {
		respondJSON(w, http.StatusForbidden, Response{Success: false, Message: err.Error()})
		return
	}
	rec := db.AuditRecord{ActorID: callerID(r), EntityID: id, Action: "UPDATE_CLEARANCE",
		Changes: map[string]string{"from": user.ClearanceLevel, "to": level}, Classification: "RESTRICTED"}
	if err := db.Audited(r.Context(), rec, func(tx pgx.Tx) error {
		return db.UpdateUserClearance(r.Context(), tx, id, user.ClearanceLevel, level)
	}); err != nil {
		if errors.Is(err, db.ErrConflict) {
			respondJSON(w, http.StatusConflict, Response{Success: false, Message: "This user's clearance changed meanwhile; reload and try again"})
			return
		}
		respondJSON(w, http.StatusInternalServerError, Response{Success: false, Message: "Failed to update clearance"})
		return
	}
	middleware.InvalidateSession(id.String())
	respondJSON(w, http.StatusOK, Response{Success: true, Message: "Clearance updated; applies within 30 seconds"})
}

func handleChangeUserRole(w http.ResponseWriter, r *http.Request) {
	id, ok := targetUserID(w, r)
	if !ok {
		return
	}
	var req struct {
		Role string `json:"role"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "Invalid request"})
		return
	}
	role := strings.ToUpper(strings.TrimSpace(req.Role))
	if !rbac.RoleExists(r.Context(), role) {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "Unknown role"})
		return
	}
	if err := canAssignRole(r, role); err != nil {
		respondJSON(w, http.StatusForbidden, Response{Success: false, Message: err.Error()})
		return
	}
	user, err := db.GetUserByID(r.Context(), id)
	if err != nil {
		respondJSON(w, http.StatusNotFound, Response{Success: false, Message: "User not found"})
		return
	}
	if err := canManageUser(r, user); err != nil {
		respondJSON(w, http.StatusForbidden, Response{Success: false, Message: err.Error()})
		return
	}
	rec := db.AuditRecord{ActorID: callerID(r), EntityID: id, Action: "CHANGE_ROLE",
		Changes: map[string]string{"from": user.Role, "to": role}, Classification: "RESTRICTED"}
	if err := db.Audited(r.Context(), rec, func(tx pgx.Tx) error {
		return db.SetUserRole(r.Context(), tx, id, user.Role, role)
	}); err != nil {
		if errors.Is(err, db.ErrConflict) {
			respondJSON(w, http.StatusConflict, Response{Success: false, Message: "This user's role changed meanwhile; reload and try again"})
			return
		}
		respondJSON(w, http.StatusInternalServerError, Response{Success: false, Message: "Failed to change role"})
		return
	}
	middleware.InvalidateSession(id.String())
	respondJSON(w, http.StatusOK, Response{Success: true, Message: "Role changed; applies within 30 seconds"})
}

func handleApproveUser(w http.ResponseWriter, r *http.Request) {
	id, ok := targetUserID(w, r)
	if !ok {
		return
	}
	var req struct {
		Role      string `json:"role"`
		Clearance string `json:"clearance_level"`
		Note      string `json:"note"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "Invalid request"})
		return
	}
	role := strings.ToUpper(strings.TrimSpace(req.Role))
	level := normLevel(req.Clearance)
	if !rbac.RoleExists(r.Context(), role) {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "Unknown role"})
		return
	}
	if !validLevel(level) {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "Unknown clearance level"})
		return
	}
	if err := canAssignRole(r, role); err != nil {
		respondJSON(w, http.StatusForbidden, Response{Success: false, Message: err.Error()})
		return
	}
	if err := canGrantClearance(r, level); err != nil {
		respondJSON(w, http.StatusForbidden, Response{Success: false, Message: err.Error()})
		return
	}
	user, err := db.GetUserByID(r.Context(), id)
	if err != nil {
		respondJSON(w, http.StatusNotFound, Response{Success: false, Message: "User not found"})
		return
	}
	rec := db.AuditRecord{ActorID: callerID(r), EntityID: id, Action: "APPROVE_ACCESS",
		Changes:        map[string]string{"requested_role": user.Role, "role": role, "clearance": level, "note": req.Note},
		Classification: "RESTRICTED"}
	if err := db.Audited(r.Context(), rec, func(tx pgx.Tx) error {
		return db.ApproveUser(r.Context(), tx, id, role, level, callerID(r), req.Note)
	}); err != nil {
		if errors.Is(err, db.ErrNotPending) {
			respondJSON(w, http.StatusConflict, Response{Success: false, Message: "This request has already been decided"})
			return
		}
		respondJSON(w, http.StatusInternalServerError, Response{Success: false, Message: "Failed to approve request"})
		return
	}
	middleware.InvalidateSession(id.String())
	respondJSON(w, http.StatusOK, Response{Success: true, Message: "Access approved"})
}

func handleRejectUser(w http.ResponseWriter, r *http.Request) {
	id, ok := targetUserID(w, r)
	if !ok {
		return
	}
	var req struct {
		Note string `json:"note"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	rec := db.AuditRecord{ActorID: callerID(r), EntityID: id, Action: "REJECT_ACCESS",
		Changes: map[string]string{"note": req.Note}, Classification: "RESTRICTED"}
	if err := db.Audited(r.Context(), rec, func(tx pgx.Tx) error {
		return db.RejectUser(r.Context(), tx, id, callerID(r), req.Note)
	}); err != nil {
		if errors.Is(err, db.ErrNotPending) {
			respondJSON(w, http.StatusConflict, Response{Success: false, Message: "This request has already been decided"})
			return
		}
		respondJSON(w, http.StatusInternalServerError, Response{Success: false, Message: "Failed to reject request"})
		return
	}
	middleware.InvalidateSession(id.String())
	respondJSON(w, http.StatusOK, Response{Success: true, Message: "Request rejected"})
}

func handleUpdateAlertClassification(w http.ResponseWriter, r *http.Request) {
	alertID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "Invalid alert ID"})
		return
	}
	var req struct {
		Level string `json:"level"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "Invalid request"})
		return
	}
	level := normLevel(req.Level)
	if !validLevel(level) {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "Unknown classification level"})
		return
	}
	if err := canGrantClearance(r, level); err != nil {
		respondJSON(w, http.StatusForbidden, Response{Success: false, Message: "You cannot classify above your own clearance"})
		return
	}
	from, err := db.GetAlertClassification(r.Context(), alertID)
	if errors.Is(err, db.ErrNotFound) {
		respondJSON(w, http.StatusNotFound, Response{Success: false, Message: "Alert not found"})
		return
	}
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, Response{Success: false, Message: "Failed to load alert"})
		return
	}
	if !db.Cleared(callerClearance(r), from) {
		respondJSON(w, http.StatusForbidden, Response{Success: false, Message: "This alert is above your clearance"})
		return
	}
	rec := db.AuditRecord{ActorID: callerID(r), EntityID: alertID, Action: "CLASSIFY_ALERT",
		Changes: map[string]string{"from": from, "to": level}, Classification: level}
	if err := db.Audited(r.Context(), rec, func(tx pgx.Tx) error {
		return db.UpdateAlertClassification(r.Context(), tx, alertID, from, level)
	}); err != nil {
		if errors.Is(err, db.ErrConflict) {
			respondJSON(w, http.StatusConflict, Response{Success: false, Message: "This alert was reclassified meanwhile; reload and try again"})
			return
		}
		respondJSON(w, http.StatusInternalServerError, Response{Success: false, Message: "Failed to update classification"})
		return
	}
	respondJSON(w, http.StatusOK, Response{Success: true, Message: "Alert classification updated"})
}

// ---------------- roles ----------------

func handleListRoles(w http.ResponseWriter, r *http.Request) {
	roles, err := rbac.ListRoles(r.Context(), db.Pool)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, Response{Success: false, Message: "Failed to load roles"})
		return
	}
	if roles == nil {
		roles = []rbac.Role{}
	}
	respondJSON(w, http.StatusOK, roles)
}

func handleListPermissions(w http.ResponseWriter, r *http.Request) {
	respondJSON(w, http.StatusOK, rbac.Catalogue)
}

type roleRequest struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Permissions []string `json:"permissions"`
}

// errOwnRole: editing the role you hold would let you widen your own access.
var errOwnRole = errors.New("you cannot change or delete the role you hold yourself")

// isOwnRole reports whether a non-ADMIN caller is targeting their own role.
// (ADMIN is immutable and refused separately.)
func isOwnRole(r *http.Request, name string) bool {
	return strings.EqualFold(strings.TrimSpace(name), strings.TrimSpace(callerRole(r)))
}

func roleError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errOwnRole):
		respondJSON(w, http.StatusForbidden, Response{Success: false, Message: err.Error()})
	case errors.Is(err, rbac.ErrInvalidName), errors.Is(err, rbac.ErrUnknownPerm):
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: err.Error()})
	case errors.Is(err, rbac.ErrExists), errors.Is(err, rbac.ErrInUse):
		respondJSON(w, http.StatusConflict, Response{Success: false, Message: err.Error()})
	case errors.Is(err, rbac.ErrNotFound):
		respondJSON(w, http.StatusNotFound, Response{Success: false, Message: err.Error()})
	case errors.Is(err, rbac.ErrImmutable), errors.Is(err, rbac.ErrSystemRole), errors.Is(err, rbac.ErrPrivilegeEscalation):
		respondJSON(w, http.StatusForbidden, Response{Success: false, Message: err.Error()})
	default:
		respondJSON(w, http.StatusInternalServerError, Response{Success: false, Message: "Failed to save role"})
	}
}

func saveRole(w http.ResponseWriter, r *http.Request, name string, create bool) {
	var req roleRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "Invalid request"})
		return
	}
	if create {
		name = strings.ToUpper(strings.TrimSpace(req.Name))
	}
	perms, err := rbac.ValidatePermissions(req.Permissions)
	if err != nil {
		roleError(w, err)
		return
	}
	if callerRole(r) != rbac.AdminRole && !rbac.Grantable(perms, rbac.PermissionSet(r.Context(), callerRole(r))) {
		roleError(w, rbac.ErrPrivilegeEscalation)
		return
	}
	before := rbac.PermissionsOf(r.Context(), name)
	if !create && isOwnRole(r, name) {
		roleError(w, errOwnRole)
		return
	}
	if !create {
		if err := canAssignRole(r, name); err != nil {
			roleError(w, rbac.ErrPrivilegeEscalation)
			return
		}
	}
	actor := callerID(r).String()
	action := "UPDATE_ROLE"
	if create {
		action = "CREATE_ROLE"
	}
	rec := db.AuditRecord{ActorID: callerID(r), EntityID: uuid.Nil, Action: action,
		Changes: map[string]interface{}{"role": name, "before": before, "after": perms}, Classification: "RESTRICTED"}
	if err := rbac.SaveRole(r.Context(), db.Pool, name, strings.TrimSpace(req.Description), perms, create, &actor, db.AuditInTx(rec)); err != nil {
		roleError(w, err)
		return
	}
	status := http.StatusOK
	if create {
		status = http.StatusCreated
	}
	respondJSON(w, status, Response{Success: true, Message: "Role saved; changes apply within 30 seconds"})
}

func handleCreateRole(w http.ResponseWriter, r *http.Request) { saveRole(w, r, "", true) }

func handleUpdateRole(w http.ResponseWriter, r *http.Request) {
	saveRole(w, r, strings.ToUpper(chi.URLParam(r, "name")), false)
}

func handleDeleteRole(w http.ResponseWriter, r *http.Request) {
	name := strings.ToUpper(chi.URLParam(r, "name"))
	if isOwnRole(r, name) {
		roleError(w, errOwnRole)
		return
	}
	if err := canAssignRole(r, name); err != nil {
		roleError(w, rbac.ErrPrivilegeEscalation)
		return
	}
	rec := db.AuditRecord{ActorID: callerID(r), EntityID: uuid.Nil, Action: "DELETE_ROLE",
		Changes: map[string]string{"role": name}, Classification: "RESTRICTED"}
	if err := rbac.DeleteRole(r.Context(), db.Pool, name, db.AuditInTx(rec)); err != nil {
		roleError(w, err)
		return
	}
	respondJSON(w, http.StatusOK, Response{Success: true, Message: "Role deleted"})
}
