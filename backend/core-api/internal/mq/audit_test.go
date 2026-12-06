package mq

import (
	"errors"
	"fmt"
	"testing"
)

func TestAuditMessagesAreOnlyAcknowledgedOnceStored(t *testing.T) {
	if got := auditDisposition(nil); got != "ack" {
		t.Errorf("stored entry: %s", got)
	}
	if got := auditDisposition(errors.New("connection refused")); got != "retry" {
		t.Errorf("database failure must be retried, not acknowledged: %s", got)
	}
	if got := auditDisposition(fmt.Errorf("bad json: %w", ErrDiscardAudit)); got != "term" {
		t.Errorf("malformed entry: %s", got)
	}
}

func TestSensorDisposition(t *testing.T) {
	if got := sensorDisposition(nil); got != "ack" {
		t.Fatalf("nil → %s", got)
	}
	if got := sensorDisposition(fmt.Errorf("bad signature: %w", ErrDiscard)); got != "term" {
		t.Fatalf("discard → %s", got)
	}
	if got := sensorDisposition(errors.New("database unavailable")); got != "retry" {
		t.Fatalf("transient → %s", got)
	}
}
