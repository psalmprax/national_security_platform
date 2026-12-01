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
