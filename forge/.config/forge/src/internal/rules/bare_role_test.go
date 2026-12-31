package rules

import "testing"

// TestBareRoles checks that the laws, PBT, proof, and commit roles start in safe mode, and that the others do not.
func TestBareRoles(t *testing.T) {
	t.Parallel()
	for _, role := range []string{"laws", "pbt", "proof", "commit"} {
		if !BareRole(role) {
			t.Errorf("BareRole(%q) = false, want true", role)
		}
	}
	for _, role := range []string{"code", "fix", "review", "explore", "plan", "questions", "fact", "coordinator"} {
		if BareRole(role) {
			t.Errorf("BareRole(%q) = true, want false", role)
		}
	}
}

// TestModelRoleIsBare checks that the model role starts in safe mode, like the laws role, and that the plan role
// does not.
func TestModelRoleIsBare(t *testing.T) {
	if !BareRole("model") {
		t.Fatal("the model role is not a bare role")
	}
	if !BareRole("audit") {
		t.Fatal("the audit role is not a bare role")
	}
	if BareRole("plan") {
		t.Fatal("the plan role is a bare role")
	}
}
