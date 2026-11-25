package rules

import "testing"

// TestBareRoles checks that the laws, proof, and commit roles start in safe mode, and that the others do not.
func TestBareRoles(t *testing.T) {
	t.Parallel()
	for _, role := range []string{"laws", "proof", "commit"} {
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
