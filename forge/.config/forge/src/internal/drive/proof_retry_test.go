package drive

import (
	"testing"

	"forge/internal/rules"
)

// TestAProofTakesTheRetryRowFromItsSecondTry checks the row of the models file of a proof node: its first try takes
// the row of the proof role, and its second try takes the row proof-retry. Both read the prompt of the proof role.
func TestAProofTakesTheRetryRowFromItsSecondTry(t *testing.T) {
	e := newEnv(t, "auto")
	proofToRunning(t, e)
	if s := e.lastStart("proof-draft-keeps-row"); s.Role != "proof" || s.ModelRole != "" {
		t.Fatalf("the first try has the role %q and the model row %q, want proof and no other row", s.Role, s.ModelRole)
	}
	e.writeProof("draft-keeps-row", unverifiedResult)
	e.tick()
	if s := e.lastStart("proof-draft-keeps-row"); s.Role != "proof" || s.ModelRole != rules.ProofRetryRole {
		t.Fatalf("the second try has the role %q and the model row %q, want proof and proof-retry", s.Role, s.ModelRole)
	}
}
