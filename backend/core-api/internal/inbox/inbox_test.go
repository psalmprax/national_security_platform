package inbox

import (
	"testing"

	"github.com/google/uuid"
)

func TestDistressReportersAreNeverMessaged(t *testing.T) {
	for _, typ := range []string{"DURESS", "duress", "Kidnapping", "SOS", "panic"} {
		if !distress(typ) {
			t.Errorf("%s must count as distress", typ)
		}
	}
	for _, typ := range []string{"ROBBERY", "FIRE", "GUNFIRE", "FLOOD"} {
		if distress(typ) {
			t.Errorf("%s is not distress", typ)
		}
	}
}

func TestSubjectAndTopicMatch(t *testing.T) {
	id := uuid.MustParse("6f982850-1111-2222-3333-444455556666")
	if Subject("ng", id) != "nsp.v1.ng.users.6f982850-1111-2222-3333-444455556666.inbox" {
		t.Fatal(Subject("ng", id))
	}
	if Topic("ng", id) != "nsp/v1/ng/users/6f982850-1111-2222-3333-444455556666/inbox" {
		t.Fatal(Topic("ng", id))
	}
}

func TestWithoutDropsTheActorOnly(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	ids := []uuid.UUID{a, b, a}
	got := without(ids, a)
	if len(got) != 1 || got[0] != b || len(ids) != 3 {
		t.Fatalf("without = %v (input %v)", got, ids)
	}
}

func TestReporterIsToldAtTheRightSteps(t *testing.T) {
	for _, s := range []string{"ASSIGNED", "ON_SITE", "COMPLETED"} {
		if _, ok := reporterStatus[s]; !ok {
			t.Errorf("no reporter message for %s", s)
		}
	}
	// En route and aborted are operational detail; the reporter hears when help arrives.
	for _, s := range []string{"EN_ROUTE", "ABORTED"} {
		if _, ok := reporterStatus[s]; ok {
			t.Errorf("reporter should not be told %s", s)
		}
	}
}
