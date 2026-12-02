package db

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// DBTX is satisfied by both the connection pool and a transaction, so write
// helpers can run on their own or as part of an audited transaction.
type DBTX interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// AuditRecord is an audit-log entry written in the same transaction as the
// change it records.
type AuditRecord struct {
	ActorID        uuid.UUID
	EntityID       uuid.UUID
	Action         string
	Changes        any
	Classification string
}

// InsertAudit writes rec to audit_logs using q.
func InsertAudit(ctx context.Context, q DBTX, rec AuditRecord) error {
	var changes []byte
	if rec.Changes != nil {
		b, err := json.Marshal(rec.Changes)
		if err != nil {
			return fmt.Errorf("failed to marshal audit changes: %w", err)
		}
		changes = b
	}
	return insertAuditRaw(ctx, q, rec.EntityID, rec.Action, rec.ActorID, changes, rec.Classification)
}

func insertAuditRaw(ctx context.Context, q DBTX, entityID uuid.UUID, action string, actorID uuid.UUID, changes []byte, classification string) error {
	// A nil actor (an automatic action, such as a sensor opening an incident)
	// is stored as NULL: actor_id references users.
	var actor any = actorID
	if actorID == uuid.Nil {
		actor = nil
	}
	_, err := q.Exec(ctx, `
		INSERT INTO audit_logs (id, entity_id, action, actor_id, timestamp, changes, classification_level)
		VALUES ($1, $2, $3, $4, current_timestamp(), $5, $6)`,
		uuid.New(), entityID, action, actor, changes, classification)
	if err != nil {
		return fmt.Errorf("failed to create audit log: %w", err)
	}
	return nil
}

// beginTx starts a transaction on the pool (replaced in tests).
var beginTx = func(ctx context.Context) (pgx.Tx, error) { return Pool.Begin(ctx) }

// Audited runs change and records rec in one transaction. The change and its
// audit entry are committed together or not at all, so a security-relevant
// action can never take effect without a record of who did it.
func Audited(ctx context.Context, rec AuditRecord, change func(tx pgx.Tx) error) error {
	tx, err := beginTx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op after Commit
	if err := change(tx); err != nil {
		return err
	}
	if err := InsertAudit(ctx, tx, rec); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// AuditInTx returns a hook for packages that manage their own transaction
// (internal/rbac): it writes rec inside that transaction before commit.
func AuditInTx(rec AuditRecord) func(ctx context.Context, tx pgx.Tx) error {
	return func(ctx context.Context, tx pgx.Tx) error {
		return InsertAudit(ctx, tx, rec)
	}
}
