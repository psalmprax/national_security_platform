package inbox

import (
	"strings"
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

func TestMessagesInEnglishAndFrench(t *testing.T) {
	id := uuid.MustParse("6f982850-1111-2222-3333-444455556666")
	d := Draft{Kind: KindAssignment, TitleKey: "assignment.title", BodyKey: "assignment.body",
		BodyArgs: []any{ref(id), ref(id), "GUNFIRE"}, BodyExtra: "assignment.eta", ExtraArgs: []any{12}}
	if m := d.render("en"); m.Title != "New assignment" || m.Body != "Mission 6f982850 to incident 6f982850 (GUNFIRE). Estimated 12 min." {
		t.Fatalf("en = %+v", m)
	}
	if m := d.render("fr-FR"); m.Title != "Nouvelle mission" || m.Body != "Mission 6f982850 vers l'incident 6f982850 (GUNFIRE). Arrivée estimée dans 12 min." {
		t.Fatalf("fr = %+v", m)
	}
	if m := d.render("ha"); m.Title != "New assignment" {
		t.Fatalf("a language without a catalogue falls back to English: %+v", m)
	}
	// Every key exists in every language, with the same placeholders.
	for lang, texts := range catalog {
		for key, en := range catalog["en"] {
			tr, ok := texts[key]
			if !ok {
				t.Errorf("%s lacks %s", lang, key)
				continue
			}
			if strings.Count(tr, "%") != strings.Count(en, "%") {
				t.Errorf("%s %s has different placeholders: %q vs %q", lang, key, tr, en)
			}
		}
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
