package drive

import (
	"strings"
	"testing"

	"forge/internal/coord"
	"forge/internal/store"
)

// oneCounterexample makes the proof of draft-keeps-row come back with a counterexample, then runs the laws
// node with the fix case, then starts the proof again.
func oneCounterexample(e *env) {
	e.writeProof("draft-keeps-row", "VERDICT: COUNTEREXAMPLE\nMUTATION: n/a\n## Use case\nA draft with two rows.\nSTATUS: done\n")
	e.tick()
	e.modelDone()
	e.out("laws", "STATUS: done\n")
	e.writeLaws(oneLawText, "draft-keeps-row")
	e.tick()
}

// TestThirdCounterexampleAsksCoordinatorRetrySendsHint checks that the third counterexample of one law asks the
// coordinator, and that a retry runs the laws node with the law as a fix case and the hint in its task.
func TestThirdCounterexampleAsksCoordinatorRetrySendsHint(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExplore()
	e.writeSpec(specText)
	e.out("explore", "STATUS: done\n")
	e.tick()
	e.writeLaws(oneLawText, "draft-keeps-row")
	e.out("laws", "STATUS: done\n")
	e.tick()
	oneCounterexample(e)
	oneCounterexample(e)
	if len(e.co.stopInputs) != 0 {
		t.Fatalf("the coordinator was asked after 2 counterexamples, want only from the 3rd")
	}

	e.co.stops = []coord.StopDecision{{Kind: "retry", Hint: "split the rule into two"}}
	e.writeProof("draft-keeps-row", "VERDICT: COUNTEREXAMPLE\nMUTATION: n/a\n## Use case\nA draft with two rows.\nSTATUS: done\n")
	e.tick()

	if len(e.co.stopInputs) != 1 {
		t.Fatalf("the coordinator was asked %d times, want 1", len(e.co.stopInputs))
	}
	if !strings.Contains(e.co.stopInputs[0].About, "law draft-keeps-row came back 3 times: 3 fixes did not hold") {
		t.Fatalf("the question does not name the law and the 3 fixes: %q", e.co.stopInputs[0].About)
	}
	e.modelDone()
	laws := e.node("laws")
	if laws.Hint != "split the rule into two" {
		t.Fatalf("laws hint = %q, want the coordinator hint", laws.Hint)
	}
	if !strings.Contains(e.lastStart("laws").Task, "split the rule into two") {
		t.Fatalf("the laws task lacks the hint")
	}
	if got := strings.Join(laws.Fixes, ","); got != "draft-keeps-row" {
		t.Fatalf("laws fixes = %q, want draft-keeps-row", got)
	}
	if e.latest().Status != store.RoundRunning {
		t.Fatalf("the round stopped, but the coordinator said retry")
	}
}

// TestThirdCounterexampleCoordinatorStopStopsRound checks that a stop answer of the coordinator stops the round
// with the program reason and the coordinator reason.
func TestThirdCounterexampleCoordinatorStopStopsRound(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExplore()
	e.writeSpec(specText)
	e.out("explore", "STATUS: done\n")
	e.tick()
	e.writeLaws(oneLawText, "draft-keeps-row")
	e.out("laws", "STATUS: done\n")
	e.tick()
	oneCounterexample(e)
	oneCounterexample(e)

	e.co.stops = []coord.StopDecision{{Kind: "stop", Reason: "the rule needs a decision"}}
	e.writeProof("draft-keeps-row", "VERDICT: COUNTEREXAMPLE\nMUTATION: n/a\n## Use case\nA draft with two rows.\nSTATUS: done\n")
	e.tick()

	r := e.latest()
	if r.Status != store.RoundStopped {
		t.Fatalf("round status = %s, want stopped", r.Status)
	}
	if !strings.Contains(r.StopReason, "law draft-keeps-row came back 3 times: 3 fixes did not hold") ||
		!strings.Contains(r.StopReason, "the rule needs a decision") {
		t.Fatalf("stop reason = %q", r.StopReason)
	}
}

// TestLawLimitStopThenResumeRunsLawsNode checks that a resume after the law limit stop runs the laws node with its
// open fix case, leaves the proof waiting, and asks the coordinator at no point of the resume.
func TestLawLimitStopThenResumeRunsLawsNode(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExplore()
	e.writeSpec(specText)
	e.out("explore", "STATUS: done\n")
	e.tick()
	e.writeLaws(oneLawText, "draft-keeps-row")
	e.out("laws", "STATUS: done\n")
	e.tick()
	oneCounterexample(e)
	oneCounterexample(e)

	e.co.stops = []coord.StopDecision{{Kind: "stop", Reason: "the rule needs a decision"}}
	e.writeProof("draft-keeps-row", "VERDICT: COUNTEREXAMPLE\nMUTATION: n/a\n## Use case\nA draft with two rows.\nSTATUS: done\n")
	e.tick()
	if e.latest().Status != store.RoundStopped {
		t.Fatalf("the round should stop at the law limit")
	}
	asked := len(e.co.stopInputs) + len(e.co.inputs)

	if err := Resume(e.run); err != nil {
		t.Fatalf("resume: %v", err)
	}
	if got := len(e.co.stopInputs) + len(e.co.inputs); got != asked {
		t.Fatalf("the coordinator was called at the resume")
	}
	e.tick()
	if got := len(e.co.stopInputs) + len(e.co.inputs); got != asked {
		t.Fatalf("the coordinator was called after the resume")
	}

	e.modelDone()
	laws := e.lastStart("laws")
	if !strings.Contains(laws.Task, "Law: draft-keeps-row") || !strings.Contains(laws.Task, "Use case: A draft with two rows.") {
		t.Fatalf("the resumed laws task lacks the fix case:\n%s", laws.Task)
	}
	if e.node("laws").Status != store.NodeRunning {
		t.Fatalf("laws status = %s, want running after the resume", e.node("laws").Status)
	}
	if e.node("proof-draft-keeps-row").Status != store.NodeWaiting {
		t.Fatalf("proof status = %s, want waiting for the laws node", e.node("proof-draft-keeps-row").Status)
	}
}
