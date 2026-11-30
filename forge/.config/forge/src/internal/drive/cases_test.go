package drive

import (
	"strings"
	"testing"

	"forge/internal/judge"
	"forge/internal/store"
	"forge/internal/tasks"
)

// counterexampleTwoRows is the result of a proof that found a counterexample for draft-keeps-row.
const counterexampleTwoRows = "VERDICT: COUNTEREXAMPLE\nMUTATION: n/a\n## Use case\nA draft with two rows.\nSTATUS: done\n"

// toProofCase runs round 1 to the stop for one proof case: the proof of draft-keeps-row found a counterexample.
func (e *env) toProofCase() {
	e.t.Helper()
	e.toExplore()
	e.writeSpec(specText)
	e.out("explore", "STATUS: done\n")
	e.tick()
	e.writeLaws(oneLawText, "draft-keeps-row")
	e.out("laws", "STATUS: done\n")
	e.tick()
	e.writeProof("draft-keeps-row", counterexampleTwoRows)
	e.tick()
}

// TestACounterexampleStopsTheRoundWithTheCase checks that a counterexample stops its proof node and the round, that
// no agent runs to fix the law, that the coordinator is not asked, and that laws/cases.md shows the case to the user.
func TestACounterexampleStopsTheRoundWithTheCase(t *testing.T) {
	e := newEnv(t, "auto")
	e.toProofCase()
	r := e.latest()
	if !WaitsForProofCases(r) || !strings.Contains(r.StopReason, "Open cases: 1") {
		t.Fatalf("round = %s %q, want a stop for 1 proof case", r.Status, r.StopReason)
	}
	if got := e.node("proof-draft-keeps-row").Status; got != store.NodeStopped {
		t.Fatalf("proof status = %s, want stopped: the case waits for the user", got)
	}
	if got := strings.Join(e.node("laws").Fixes, ","); got != "draft-keeps-row" {
		t.Fatalf("laws fixes = %q, want the open case draft-keeps-row", got)
	}
	if m, l := e.proofStarts("model"), e.proofStarts("laws"); m != 1 || l != 1 {
		t.Fatalf("model starts = %d, laws starts = %d, want 1 and 1: no agent fixes a law by itself", m, l)
	}
	if r.Node("plan") != nil {
		t.Fatalf("a plan node exists while a proof case is open")
	}
	if n := len(e.co.inputs) + len(e.co.stopInputs); n != 0 {
		t.Fatalf("the coordinator was asked %d times, want none: the user chooses the fix", n)
	}
	for _, l := range e.logLines("failed") {
		t.Fatalf("a counterexample is not a failed try, but the log has: %s", l.Text)
	}
	cases := readFile(t, CasesPath(e.run))
	for _, want := range []string{"# Proof cases that need your choice: 1", "## 1. Draft file keeps its row", "- Slug: `draft-keeps-row`", "- Result: counterexample.", "A draft with two rows.", "- Make the law a test line"} {
		if !strings.Contains(cases, want) {
			t.Fatalf("laws/cases.md lacks %q:\n%s", want, cases)
		}
	}
}

// TestAPlainResumeAtAProofCaseRunsOnlyTheProofAgain checks that a resume with no note starts the stopped proof again,
// starts no model node and no laws node, and leaves no open case. A proof that then passes lets the round go on.
func TestAPlainResumeAtAProofCaseRunsOnlyTheProofAgain(t *testing.T) {
	e := newEnv(t, "auto")
	e.toProofCase()
	if err := Resume(e.run); err != nil {
		t.Fatal(err)
	}
	e.tick()
	if got := e.node("proof-draft-keeps-row").Status; got != store.NodeRunning {
		t.Fatalf("proof status = %s, want running after a plain resume", got)
	}
	if p, m, l := e.proofStarts("proof-draft-keeps-row"), e.proofStarts("model"), e.proofStarts("laws"); p != 2 || m != 1 || l != 1 {
		t.Fatalf("proof starts = %d, model starts = %d, laws starts = %d, want 2, 1 and 1", p, m, l)
	}
	if got := e.node("laws").Fixes; len(got) != 0 {
		t.Fatalf("laws fixes = %v, want none: a proof that runs again has no open case", got)
	}
	e.writeProof("draft-keeps-row", "VERDICT: PASS\nMUTATION: caught\nSTATUS: done\n")
	e.tick()
	r := e.latest()
	if r.Status != store.RoundRunning || r.Node("plan") == nil {
		t.Fatalf("round = %s %q, want running with a plan node: the proof passed", r.Status, r.StopReason)
	}
}

// TestALawMadeATestLineNeedsNoProof checks that a law which the laws run after a note made a test line gets no new
// proof run: its proof node is done with a note, and the plan follows.
func TestALawMadeATestLineNeedsNoProof(t *testing.T) {
	e := newEnv(t, "auto")
	e.toProofCase()
	if err := ResumeWithNote(e.run, "draft-keeps-row: make the law a test line"); err != nil {
		t.Fatal(err)
	}
	e.tick()
	e.modelDone()
	// The laws agent makes the law a test line, as the note says.
	e.writeLaws(noLawsText)
	e.out("laws", "STATUS: done\n")
	e.tick()
	proof := e.node("proof-draft-keeps-row")
	if proof.Status != store.NodeDone || !strings.Contains(proof.Summary, "needs no proof") {
		t.Fatalf("proof = %s %q, want done with the note that the law needs no proof", proof.Status, proof.Summary)
	}
	if got := e.proofStarts("proof-draft-keeps-row"); got != 1 {
		t.Fatalf("proof starts = %d, want 1: a law that left laws.md gets no agent", got)
	}
	r := e.latest()
	if r.Status != store.RoundRunning || r.Node("plan") == nil {
		t.Fatalf("round = %s %q, want running with a plan node", r.Status, r.StopReason)
	}
}

// TestALawOfAProofCaseCannotLeaveWithNoTestLine checks that the laws run after a note cannot drop the law of a case
// when its rule gets no test line.
func TestALawOfAProofCaseCannotLeaveWithNoTestLine(t *testing.T) {
	e := newEnv(t, "auto")
	e.toProofCase()
	if err := ResumeWithNote(e.run, "draft-keeps-row: make the law a test line"); err != nil {
		t.Fatal(err)
	}
	e.writeLaws("## Laws\n\n## Tests\n- R2 | the name shows\n")
	if problem := checkLawsNow(e); !strings.Contains(problem, "law draft-keeps-row was deleted") {
		t.Fatalf("problem = %q, want the deleted law: the run after a note must keep the rule of the law", problem)
	}
}

// TestCasesTextSaysWhyAnUntestableLawIsACase checks the text of an untestable case in laws/cases.md.
func TestCasesTextSaysWhyAnUntestableLawIsACase(t *testing.T) {
	laws := []judge.Law{{Slug: "one-window", Title: "One window"}}
	text := casesText([]tasks.LawFix{{Slug: "one-window", Kind: "untestable", UseCase: "No wrong model breaks the law."}}, laws)
	for _, want := range []string{"## 1. One window", "- Result: untestable. The proof passes, but no wrong model makes it fail", "No wrong model breaks the law."} {
		if !strings.Contains(text, want) {
			t.Fatalf("the cases text lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "- Result: counterexample") {
		t.Fatalf("an untestable case is shown as a counterexample:\n%s", text)
	}
}
