package drive

import (
	"encoding/json"
	"strings"
	"testing"

	"forge/internal/store"
)

// twoLawsText has two laws, so two proofs run at the same time.
const twoLawsText = "## Laws\n- draft-keeps-row | Draft file keeps its row | R1 | STATE\n- name-shown | The name is shown | R2 | SYNC\n\n## Tests\n- none\n"

// TestTwoCounterexamplesBeforeLawsKeepBothCases checks that a counterexample of each of two running proofs gives one
// stop with both cases, that the laws task after the note names both use cases, and that the laws node counts one try.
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
	if r := e.latest(); !WaitsForProofCases(r) || !strings.Contains(r.StopReason, "Open cases: 2") {
		t.Fatalf("round = %s %q, want one stop for 2 proof cases", r.Status, r.StopReason)
	}
	if err := ResumeWithNote(e.run, "change both laws"); err != nil {
		t.Fatal(err)
	}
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

// TestAProofCaseWaitsUntilTheOtherProofsEnd checks that a counterexample does not stop the other running proof and
// starts no model node and no laws node, and that the round stops only when no proof waits or runs any more.
func TestAProofCaseWaitsUntilTheOtherProofsEnd(t *testing.T) {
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

	if got := e.node("proof-draft-keeps-row").Status; got != store.NodeStopped {
		t.Fatalf("the proof with the case has status %s, want stopped", got)
	}
	if got := e.node("proof-name-shown").Status; got != store.NodeRunning {
		t.Fatalf("the other proof has status %s, want running: a case does not stop the other proofs", got)
	}
	if contains(e.ag.closed, "proof-name-shown") {
		t.Fatalf("the other proof was closed: %v", e.ag.closed)
	}
	if r := e.latest(); r.Status != store.RoundRunning {
		t.Fatalf("round = %s %q, want running while a proof still runs", r.Status, r.StopReason)
	}
	if m, l := e.proofStarts("model"), e.proofStarts("laws"); m != 1 || l != 1 {
		t.Fatalf("model starts = %d, laws starts = %d, want 1 and 1: no agent fixes a law by itself", m, l)
	}

	e.writeProof("name-shown", "VERDICT: PASS\nMUTATION: caught\nSTATUS: done\n")
	e.tick()
	r := e.latest()
	if !WaitsForProofCases(r) || !strings.Contains(r.StopReason, "Open cases: 1") {
		t.Fatalf("round = %s %q, want a stop for 1 proof case after the last proof ended", r.Status, r.StopReason)
	}
	if got := e.node("proof-name-shown").Status; got != store.NodeDone {
		t.Fatalf("the other proof has status %s, want done", got)
	}
	if r.Node("plan") != nil {
		t.Fatalf("a plan node exists while a proof case is open")
	}
	cases := readFile(t, CasesPath(e.run))
	if !strings.Contains(cases, "- Slug: `draft-keeps-row`") || strings.Contains(cases, "name-shown") {
		t.Fatalf("laws/cases.md must have the case of draft-keeps-row and not the proved law:\n%s", cases)
	}
	if len(e.co.inputs) != 0 || len(e.co.stopInputs) != 0 {
		t.Fatalf("the coordinator was asked, but a proof case is no failure")
	}
	for _, l := range e.logLines("failed") {
		t.Fatalf("the log has a failed line: %s", l.Text)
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
