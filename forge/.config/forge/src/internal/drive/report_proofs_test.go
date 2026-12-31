package drive

import (
	"strings"
	"testing"

	"forge/internal/store"
)

// TestAProofGapIsNotListedAsProved checks the ## Proofs section for a law that is a proof gap now, while proved.json
// still has the proof of an older version: the line names the gap, and it does not say that the law is proved.
func TestAProofGapIsNotListedAsProved(t *testing.T) {
	e := newEnv(t, "auto")
	proofToRunning(t, e)
	old := map[string]store.Proved{"draft-keeps-row": {Model: "old", Laws: "old", Proof: "old", Round: 1}}
	if err := store.SaveProved(e.run, old); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		e.writeProof("draft-keeps-row", unverifiedResult)
		e.tick()
	}

	report := buildReport(e.run, e.latest())
	want := "## Proofs\n- draft-keeps-row (Draft file keeps its row): proof gap (an older version was proved in round 1)\n"
	if !strings.Contains(report, want) {
		t.Fatalf("the report lacks %q:\n%s", want, report)
	}
}
