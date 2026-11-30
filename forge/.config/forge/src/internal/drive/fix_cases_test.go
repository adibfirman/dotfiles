package drive

import (
	"encoding/json"
	"strings"
	"testing"

	"forge/internal/store"
)

// twoLawsText has two laws, so two proofs run at the same time.
const twoLawsText = "## Laws\n- draft-keeps-row | Draft file keeps its row | R1\n- name-shown | The name is shown | R2\n\n## Tests\n- none\n"

// TestTwoCounterexamplesBeforeLawsKeepBothCases checks that a counterexample of each of two running proofs
// reaches the laws node, that the laws task names both use cases, and that the laws node counts one try.
func TestTwoCounterexamplesBeforeLawsKeepBothCases(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExplore()
	e.writeSpec(specText)
	e.out("explore", "STATUS: done\n")
	e.tick()
	e.writeLaws(twoLawsText, "draft-keeps-row", "name-shown")
	e.out("laws", "STATUS: done\n")
	e.tick()
	e.writeProof("draft-keeps-row", "VERDICT: COUNTEREXAMPLE\nMUTATION: n/a\n## Use case\nA draft with two rows.\nSTATUS: done\n")
	e.writeProof("name-shown", "VERDICT: COUNTEREXAMPLE\nMUTATION: n/a\n## Use case\nA name with no text.\nSTATUS: done\n")
	e.tick()
	e.modelDone()

	again := e.lastStart("laws")
	for _, want := range []string{"Law: draft-keeps-row", "Use case: A draft with two rows.", "Law: name-shown", "Use case: A name with no text."} {
		if !strings.Contains(again.Task, want) {
			t.Fatalf("laws task lacks %q:\n%s", want, again.Task)
		}
	}
	laws := e.node("laws")
	if laws.Tries != 1 {
		t.Fatalf("laws tries = %d, want 1 for one laws run that covers both cases", laws.Tries)
	}
	if got := strings.Join(laws.Fixes, ","); got != "draft-keeps-row,name-shown" {
		t.Fatalf("laws fixes = %q, want both cases in the order they came", got)
	}
	for _, l := range e.logLines("failed") {
		t.Fatalf("a counterexample is not a failed try, but the log has: %s", l.Text)
	}

	e.writeLaws(twoLawsText, "draft-keeps-row", "name-shown")
	e.out("laws", "STATUS: done\n")
	e.tick()
	if got := e.node("laws").Fixes; len(got) != 0 {
		t.Fatalf("laws fixes after the laws node is done = %v, want none", got)
	}
}

// TestOpenFixesReadsOldSingleLaw checks that a laws node written with the single Law field has one open fix case,
// and that a case is never listed twice.
func TestOpenFixesReadsOldSingleLaw(t *testing.T) {
	old := store.Node{ID: "laws", Law: "draft-keeps-row"}
	if got := openFixes(old); len(got) != 1 || got[0] != "draft-keeps-row" {
		t.Fatalf("openFixes(old node) = %v, want [draft-keeps-row]", got)
	}
	mixed := store.Node{ID: "laws", Law: "a", Fixes: []string{"b", "c"}}
	if got := openFixes(mixed); strings.Join(got, ",") != "a,b,c" {
		t.Fatalf("openFixes(mixed) = %v, want [a b c]", got)
	}
	dup := store.Node{ID: "laws", Law: "a", Fixes: []string{"a", "b"}}
	if got := openFixes(dup); strings.Join(got, ",") != "a,b" {
		t.Fatalf("openFixes(dup) = %v, want [a b]", got)
	}
	if got := addFixCase([]string{"a", "b"}, "b"); strings.Join(got, ",") != "a,b" {
		t.Fatalf("addFixCase repeats a slug: %v", got)
	}
}

// TestCounterexampleStopsRunningProofAndLawsStartsNow checks that a counterexample closes the other running proof,
// which waits with no failed try and no coordinator call, and that the model node starts in the same tick and the laws node follows it.
func TestCounterexampleStopsRunningProofAndLawsStartsNow(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExplore()
	e.writeSpec(specText)
	e.out("explore", "STATUS: done\n")
	e.tick()
	e.writeLaws(twoLawsText, "draft-keeps-row", "name-shown")
	e.out("laws", "STATUS: done\n")
	e.tick()
	if e.node("proof-draft-keeps-row").Status != store.NodeRunning || e.node("proof-name-shown").Status != store.NodeRunning {
		t.Fatalf("both proofs should run after the laws node is done")
	}
	e.writeProof("draft-keeps-row", "VERDICT: COUNTEREXAMPLE\nMUTATION: n/a\n## Use case\nA draft with two rows.\nSTATUS: done\n")
	e.tick()

	other := e.node("proof-name-shown")
	if other.Status != store.NodeWaiting {
		t.Fatalf("the running proof has status %s, want waiting", other.Status)
	}
	if other.Tries != 0 {
		t.Fatalf("the stopped proof has %d tries, want 0: a laws change is not a failed try", other.Tries)
	}
	if !contains(e.ag.closed, "proof-name-shown") {
		t.Fatalf("the running proof was not closed: %v", e.ag.closed)
	}
	if e.node("model").Status != store.NodeRunning {
		t.Fatalf("model status = %s, want running in the same tick", e.node("model").Status)
	}
	e.modelDone()
	if e.node("laws").Status != store.NodeRunning {
		t.Fatalf("laws status = %s, want running after the model node", e.node("laws").Status)
	}
	if len(e.co.inputs) != 0 || len(e.co.stopInputs) != 0 {
		t.Fatalf("the coordinator was asked, but a laws change is no failure")
	}
	for _, l := range e.logLines("failed") {
		t.Fatalf("the log has a failed line: %s", l.Text)
	}
	stops := 0
	for _, l := range e.logLines("notice") {
		if l.Node == "proof-name-shown" && strings.HasSuffix(l.Text, "stops: the laws change") {
			stops++
		}
	}
	if stops != 1 {
		t.Fatalf("stop notices for the proof = %d, want 1", stops)
	}
}

// TestOldRoundJSONLawsNodeHasOneFixCase checks that a laws node written before Fixes existed still loads, and that
// its single law field counts as one open fix case.
func TestOldRoundJSONLawsNodeHasOneFixCase(t *testing.T) {
	const old = `{"id":"laws","step":"PROVE","kind":"laws","title":"Laws","law":"draft-keeps-row","status":"waiting","tries":4}`
	var n store.Node
	if err := json.Unmarshal([]byte(old), &n); err != nil {
		t.Fatal(err)
	}
	if got := openFixes(n); len(got) != 1 || got[0] != "draft-keeps-row" {
		t.Fatalf("old laws node has fix cases %v, want [draft-keeps-row]", got)
	}
}
