package rbac

import (
	"context"
	"testing"
)

func TestDefaultsOnlyGrantCataloguedPermissions(t *testing.T) {
	for role, d := range Defaults {
		if _, err := ValidatePermissions(d.Permissions); err != nil {
			t.Errorf("role %s: %v", role, err)
		}
		if !ValidName(role) {
			t.Errorf("built-in role name %q fails validation", role)
		}
	}
}

func TestValidName(t *testing.T) {
	for _, ok := range []string{"FIELD_MEDIC", "NSA2", "ABC"} {
		if !ValidName(ok) {
			t.Errorf("%q should be valid", ok)
		}
	}
	for _, bad := range []string{"", "ab", "lower_case", "1ROLE", "HAS SPACE", "X-Y"} {
		if ValidName(bad) {
			t.Errorf("%q should be invalid", bad)
		}
	}
}

func TestValidatePermissionsDedupesAndRejectsUnknown(t *testing.T) {
	got, err := ValidatePermissions([]string{"alerts.read", "view.tactical", "alerts.read"})
	if err != nil || len(got) != 2 || got[0] != "alerts.read" {
		t.Fatalf("got %v, %v", got, err)
	}
	if _, err := ValidatePermissions([]string{"alerts.delete_everything"}); err == nil {
		t.Fatal("unknown permission accepted")
	}
}

func TestSubsetPreventsEscalation(t *testing.T) {
	have := map[string]bool{"alerts.read": true, "users.manage": true}
	if !Subset([]string{"alerts.read"}, have) {
		t.Error("subset rejected")
	}
	if Subset([]string{"alerts.read", "roles.manage"}, have) {
		t.Error("superset accepted")
	}
}

func TestHasFallsBackToDefaultsWithoutDatabase(t *testing.T) {
	Init(nil)
	ctx := context.Background()
	if !Has(ctx, "TACTICAL_COMMAND", "missions.manage") {
		t.Error("tactical command should manage missions by default")
	}
	if Has(ctx, "CYBER_ANALYST", "alerts.classify") {
		t.Error("analysts must not classify alerts by default")
	}
	if Has(ctx, "AGENCY_OFFICER", "missions.read") || !Has(ctx, "AGENCY_OFFICER", "missions.agency") {
		t.Error("agency officers should only see their own agency's missions")
	}
	if Has(ctx, "TRADITIONAL_RULER", "alerts.read") {
		t.Error("reporters must not read the alert feed")
	}
	if !Has(ctx, AdminRole, "anything.at.all") {
		t.Error("ADMIN holds every permission")
	}
	if len(PermissionsOf(ctx, AdminRole)) != len(Catalogue) {
		t.Error("ADMIN should list the whole catalogue")
	}
}

func TestGrantableAllowsOperationalButNotAdministrative(t *testing.T) {
	officer := map[string]bool{}
	for _, p := range Defaults["SECURITY_OFFICER"].Permissions {
		officer[p] = true
	}
	// The access officer can staff operational roles they do not work in themselves.
	for _, role := range []string{"TACTICAL_COMMAND", "AGENCY_OFFICER", "CYBER_ANALYST", "STRATEGIC_PLANNER"} {
		if !Grantable(Defaults[role].Permissions, officer) {
			t.Errorf("security officer should be able to grant %s", role)
		}
	}
	// SYSTEM_ADMIN carries system.read, which the officer does not hold.
	if Grantable(Defaults["SYSTEM_ADMIN"].Permissions, officer) {
		t.Error("granting system.read without holding it must be refused")
	}
	if Grantable([]string{"view.tactical", "roles.manage"}, map[string]bool{"users.manage": true}) {
		t.Error("roles.manage must not be grantable by someone without it")
	}
	if !IsAdministrative("audit.read") || IsAdministrative("missions.manage") || IsAdministrative("nope") {
		t.Error("IsAdministrative misclassifies permissions")
	}
	// Every administrative permission in the catalogue is in the Administration group.
	for _, p := range Catalogue {
		if (p.Group == AdministrativeGroup) != IsAdministrative(p.Name) {
			t.Errorf("group mismatch for %s", p.Name)
		}
	}
}

func TestHasAnyWorkspaceFollowsGrantsNotRoleNames(t *testing.T) {
	ctx := context.Background()
	// Built-in reporting roles have no workspace (cache falls back to defaults without a DB).
	for _, role := range []string{"CITIZEN", "TRADITIONAL_RULER", "GOVT_OFFICIAL", "NO_SUCH_ROLE"} {
		if HasAnyWorkspace(ctx, role) {
			t.Errorf("%s should not open the dashboard", role)
		}
	}
	for _, role := range []string{"ADMIN", "TACTICAL_COMMAND", "AGENCY_OFFICER", "SECURITY_OFFICER"} {
		if !HasAnyWorkspace(ctx, role) {
			t.Errorf("%s should open the dashboard", role)
		}
	}
}
