package drive

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"forge/internal/bendx"
	"forge/internal/store"
)

// proofStarts counts the agent starts of one node in the run.
func (e *env) proofStarts(node string) int {
	n := 0
	for _, sp := range e.ag.starts {
		if sp.Node == node {
			n++
		}
	}
	return n
}

// proveThenCounterexample makes draft-keeps-row done and name-shown come back with a counterexample. The round stops
// for that case, and a note of the user continues it. The model node then runs again and the laws node waits for it,
// while name-shown is not done yet and no plan node exists.
func proveThenCounterexample(t *testing.T, e *env) {
	t.Helper()
	e.toExplore()
	e.writeSpec(specText)
	e.out("explore", "STATUS: done\n")
	e.tick()
	e.writeLaws(twoLawsText, "draft-keeps-row", "name-shown")
	e.out("laws", "STATUS: done\n")
	e.tick()
	e.writeProof("draft-keeps-row", "VERDICT: PASS\nMUTATION: caught\nSTATUS: done\n")
	e.writeProof("name-shown", "VERDICT: COUNTEREXAMPLE\nMUTATION: n/a\n## Use case\nA name with no text.\nSTATUS: done\n")
	e.tick()
	if e.node("proof-draft-keeps-row").Status != store.NodeDone {
		t.Fatalf("draft-keeps-row should be done before the laws run")
	}
	if err := ResumeWithNote(e.run, "name-shown: change the law"); err != nil {
		t.Fatal(err)
	}
	e.tick()
	if e.node("model").Status != store.NodeRunning || e.node("laws").Status != store.NodeWaiting {
		t.Fatalf("after the counterexample the model node should run and the laws node should wait, got model %s and laws %s", e.node("model").Status, e.node("laws").Status)
	}
}

// changedModel is the model of the tests with a first state. The def of draft_keeps stays the same. The new def is init,
// because the program takes any other def that no law uses out of the model.
const changedModel = testModel + "\ndef init() -> Nat:\n  0n\n"

// changedModelMap is the map of changedModel.
const changedModelMap = "## Defs\n- draft_keeps | model\n- init | model\n\n## States\n\n## Left out\n"

// TestModelChangeKeepsDoneProofWhenCheckPasses checks that a model change by the model node, with an unchanged law file keeps a
// done proof done when the program check passes. No agent runs for it, and the new hashes are stored.
func TestModelChangeKeepsDoneProofWhenCheckPasses(t *testing.T) {
	e := newEnv(t, "auto")
	proveThenCounterexample(t, e)
	e.modelDoneWith(changedModel, changedModelMap)
	// The changed model changes the hash of each law. The user approves the laws again, so the round goes on.
	e.approveLaws("draft-keeps-row", "name-shown")
	e.out("laws", "STATUS: done\n")
	e.tick()

	if got := e.proofStarts("proof-draft-keeps-row"); got != 1 {
		t.Fatalf("draft-keeps-row proof starts = %d, want 1: the program check passed, so no agent runs", got)
	}
	if e.node("proof-draft-keeps-row").Status != store.NodeDone {
		t.Fatalf("the proof node is %s, want done", e.node("proof-draft-keeps-row").Status)
	}
	h, err := bendx.Hashes(e.run.LawsDir(), "draft-keeps-row")
	if err != nil {
		t.Fatal(err)
	}
	proved, err := store.LoadProved(e.run)
	if err != nil || proved["draft-keeps-row"].Model != h.Model {
		t.Fatalf("proved.json does not have the new model hash: %+v, %v", proved, err)
	}
	found := false
	for _, l := range e.logLines("notice") {
		if l.Node == "proof-draft-keeps-row" && strings.HasSuffix(l.Text, ": the proof still holds with the new laws (checked by the program)") {
			found = true
		}
	}
	if !found {
		t.Fatalf("the notice that the proof still holds is missing")
	}
}

// TestModelChangeStartsAgentWhenCheckFails checks that a model change starts an agent when the program check fails.
// Here the mutant model is gone, so the check cannot pass.
func TestModelChangeStartsAgentWhenCheckFails(t *testing.T) {
	e := newEnv(t, "auto")
	proveThenCounterexample(t, e)
	e.modelDoneWith(changedModel, changedModelMap)
	// The changed model changes the hash of each law. The user approves the laws again, so the round goes on.
	e.approveLaws("draft-keeps-row", "name-shown")
	if err := os.Remove(filepath.Join(e.run.LawDir("draft-keeps-row"), "mutant", "MODEL.bend")); err != nil {
		t.Fatal(err)
	}
	e.out("laws", "STATUS: done\n")
	e.tick()

	if got := e.proofStarts("proof-draft-keeps-row"); got != 2 {
		t.Fatalf("draft-keeps-row proof starts = %d, want 2: the check failed, so an agent runs the proof again", got)
	}
}

// TestLawFileChangeStartsAgentEvenIfOldProofWouldPass checks that a changed law file always starts an agent,
// even when the old proof would pass the program check.
func TestLawFileChangeStartsAgentEvenIfOldProofWouldPass(t *testing.T) {
	e := newEnv(t, "auto")
	proveThenCounterexample(t, e)
	e.modelDone()
	writeTo(e.t, filepath.Join(e.run.LawDir("draft-keeps-row"), "LAWS.bend"), "run:\n  M.draft_keeps\n  M.draft_keeps\n")
	// The user approves the changed law, so the round goes on to its proof.
	e.approveLaws("draft-keeps-row", "name-shown")
	e.out("laws", "STATUS: done\n")
	e.tick()

	if got := e.proofStarts("proof-draft-keeps-row"); got != 2 {
		t.Fatalf("draft-keeps-row proof starts = %d, want 2: a changed law file always gets an agent", got)
	}
}
