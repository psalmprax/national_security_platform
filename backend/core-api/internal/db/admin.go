package db

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ErrNotPending is returned when an access request has already been decided.
var ErrNotPending = errors.New("request is not pending")

// ApproveUser activates a pending account with the given role and clearance.
// The agency membership the applicant declared is stored inactive at request
// time; approval is what confirms it, in the same transaction.
func ApproveUser(ctx context.Context, userID uuid.UUID, role, clearance string, reviewer uuid.UUID, note string) error {
	tx, err := Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `
		UPDATE users
		SET status = 'ACTIVE', role = $2, clearance_level = $3,
		    reviewed_by = $4, reviewed_at = now(), review_note = NULLIF($5, ''), updated_at = now()
		WHERE id = $1 AND status = 'PENDING'`, userID, role, clearance, reviewer, note)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotPending
	}
	if _, err := tx.Exec(ctx, `UPDATE agency_personnel SET is_active = true, updated_at = now() WHERE user_id = $1`, userID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// RejectUser declines a pending access request.
func RejectUser(ctx context.Context, userID uuid.UUID, reviewer uuid.UUID, note string) error {
	tag, err := Pool.Exec(ctx, `
		UPDATE users
		SET status = 'REJECTED', reviewed_by = $2, reviewed_at = now(), review_note = NULLIF($3, ''), updated_at = now()
		WHERE id = $1 AND status = 'PENDING'`, userID, reviewer, note)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotPending
	}
	// Drop the unconfirmed agency membership declared with the request.
	_, err = Pool.Exec(ctx, `DELETE FROM agency_personnel WHERE user_id = $1 AND is_active = false`, userID)
	return err
}

// SetUserRole changes an account's role from `from` to `to`, only if it is
// still `from`. Running sessions pick it up within the session cache TTL.
func SetUserRole(ctx context.Context, userID uuid.UUID, from, to string) error {
	tag, err := Pool.Exec(ctx, `UPDATE users SET role = $2, updated_at = now() WHERE id = $1 AND role = $3`, userID, to, from)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrConflict
	}
	return nil
}

// GetAlertClassification returns an alert's current classification level.
func GetAlertClassification(ctx context.Context, alertID uuid.UUID) (string, error) {
	var level *string
	err := Pool.QueryRow(ctx, `SELECT classification_level FROM alerts WHERE id = $1`, alertID).Scan(&level)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	if level == nil {
		return "UNCLASSIFIED", nil
	}
	return *level, nil
}

// GetSessionState returns a user's current role, clearance and status, which
// the auth middleware applies on every request instead of the token's claims.
func GetSessionState(ctx context.Context, userID uuid.UUID) (role, clearance, status string, err error) {
	err = Pool.QueryRow(ctx, `SELECT role, clearance_level, status FROM users WHERE id = $1`, userID).Scan(&role, &clearance, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", "", ErrNotFound
	}
	return role, clearance, status, err
}
