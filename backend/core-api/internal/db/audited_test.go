package db

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// fakeTx records what an audited transaction does. Methods the code under
// test does not use are left to the embedded (nil) interface.
type fakeTx struct {
	pgx.Tx
	execs      []string
	failAudit  bool
	committed  bool
	rolledBack bool
}

func (t *fakeTx) Exec(_ context.Context, sql string, _ ...any) (pgconn.CommandTag, error) {
	t.execs = append(t.execs, sql)
	if t.failAudit && strings.Contains(sql, "audit_logs") {
		return pgconn.CommandTag{}, errors.New("audit table unavailable")
	}
	return pgconn.NewCommandTag("INSERT 0 1"), nil
}
func (t *fakeTx) Commit(context.Context) error { t.committed = true; return nil }
func (t *fakeTx) Rollback(context.Context) error {
	if !t.committed {
		t.rolledBack = true
	}
	return nil
}

func withFakeTx(t *testing.T, tx *fakeTx) {
	t.Helper()
	prev := beginTx
	beginTx = func(context.Context) (pgx.Tx, error) { return tx, nil }
	t.Cleanup(func() { beginTx = prev })
}

var rec = AuditRecord{ActorID: uuid.New(), EntityID: uuid.New(), Action: "UPDATE_CLEARANCE",
	Changes: map[string]string{"from": "RESTRICTED", "to": "SECRET"}, Classification: "RESTRICTED"}

func TestAuditedCommitsChangeAndRecordTogether(t *testing.T) {
	tx := &fakeTx{}
	withFakeTx(t, tx)
	err := Audited(context.Background(), rec, func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), "UPDATE users SET clearance_level = $1")
		return err
	})
	if err != nil || !tx.committed {
		t.Fatalf("err=%v committed=%v", err, tx.committed)
	}
	if len(tx.execs) != 2 || !strings.Contains(tx.execs[0], "UPDATE users") || !strings.Contains(tx.execs[1], "audit_logs") {
		t.Fatalf("expected change then audit insert, got %q", tx.execs)
	}
}

func TestAuditedRollsBackWhenTheAuditWriteFails(t *testing.T) {
	tx := &fakeTx{failAudit: true}
	withFakeTx(t, tx)
	err := Audited(context.Background(), rec, func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), "UPDATE users SET clearance_level = $1")
		return err
	})
	if err == nil || tx.committed || !tx.rolledBack {
		t.Fatalf("a change without its audit record must not commit: err=%v committed=%v rolledBack=%v", err, tx.committed, tx.rolledBack)
	}
}

func TestAuditedWritesNoRecordWhenTheChangeFails(t *testing.T) {
	tx := &fakeTx{}
	withFakeTx(t, tx)
	err := Audited(context.Background(), rec, func(pgx.Tx) error { return ErrConflict })
	if !errors.Is(err, ErrConflict) || tx.committed || len(tx.execs) != 0 {
		t.Fatalf("err=%v committed=%v execs=%q", err, tx.committed, tx.execs)
	}
}
