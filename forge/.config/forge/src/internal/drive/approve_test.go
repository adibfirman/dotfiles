package drive

import (
	"path/filepath"
	"strings"
	"testing"

	"forge/internal/store"
)

// toApprovalStop runs round 1 to the stop for the approval of one law. The law has no approval yet.
func toApprovalStop(t *testing.T, e *env) {
	t.Helper()
	e.noApprove = true
	e.toExplore()
	e.writeSpec(specText)
	e.out("explore", "STATUS: done\n")
	e.tick()
	e.writeLaws(oneLawText, "draft-keeps-row")
	e.out("laws", "STATUS: done\n")
	e.tick()
}

// TestLawsNodeStopsTheRoundForTheApproval checks that a new law stops the round after the laws node, that the
// program writes the proposal with the note and the path of LAWS.bend (without inline Bend code), and that no proof starts.
func TestLawsNodeStopsTheRoundForTheApproval(t *testing.T) {
	e := newEnv(t, "auto")
	toApprovalStop(t, e)
	r := e.latest()
	if !WaitsForApproval(r) || !strings.Contains(r.StopReason, "1 of 1 laws are new or changed") {
		t.Fatalf("round = %s %q, want a stop for the approval of 1 law", r.Status, r.StopReason)
	}
	if r.Node("proof-draft-keeps-row") != nil {
		t.Fatalf("a proof node exists before the approval")
	}
	proposal := readFile(t, ProposalPath(e.run))
	for _, want := range []string{"# Proposed laws: 1 of 1 wait for your approval", "Draft file keeps its row", "- State: new", "- Intent: the draft file keeps its row.", "- File: `laws/draft-keeps-row/LAWS.bend`"} {
		if !strings.Contains(proposal, want) {
			t.Fatalf("the proposal lacks %q:\n%s", want, proposal)
		}
	}
	if strings.Contains(proposal, "M.draft_keeps") || strings.Contains(proposal, "```") {
		t.Fatalf("the proposal must not embed Bend code:\n%s", proposal)
	}
}

// TestApproveStoresTheHashesAndTheProofsStart checks that an approval stores the hashes of the law, that the next
// tick starts the proof, and that a second approval of a running round fails.
func TestApproveStoresTheHashesAndTheProofsStart(t *testing.T) {
	e := newEnv(t, "auto")
	toApprovalStop(t, e)
	n, err := Approve(e.run)
	if err != nil || n != 1 {
		t.Fatalf("Approve = %d, %v, want 1 law", n, err)
	}
	approved, err := store.LoadApproved(e.run)
	if err != nil || approved["draft-keeps-row"].Laws == "" || approved["draft-keeps-row"].Model == "" {
		t.Fatalf("approved.json = %+v, %v, want the hashes of the law", approved, err)
	}
	e.tick()
	if e.node("proof-draft-keeps-row").Status != store.NodeRunning {
		t.Fatalf("proof status = %s, want running after the approval", e.node("proof-draft-keeps-row").Status)
	}
	if e.latest().ApprovalDue {
		t.Fatalf("the round still has an approval due after the approval")
	}
	if _, err := Approve(e.run); err == nil {
		t.Fatalf("a second approval of a running round must fail")
	}
}

// TestPlainResumeAtTheApprovalStopsAgain checks that a resume with no approval and no note starts no agent and puts no node back in the queue, and
// that the round stops for the approval again.
func TestPlainResumeAtTheApprovalStopsAgain(t *testing.T) {
	e := newEnv(t, "auto")
	toApprovalStop(t, e)
	starts := len(e.ag.starts)
	if err := Resume(e.run); err != nil {
		t.Fatal(err)
	}
	e.tick()
	if r := e.latest(); !WaitsForApproval(r) {
		t.Fatalf("round = %s %q, want a stop for the approval again", r.Status, r.StopReason)
	}
	if len(e.ag.starts) != starts {
		t.Fatalf("a resume with no approval started %d agents, want none", len(e.ag.starts)-starts)
	}
	for _, n := range e.latest().Nodes {
		if n.Status != store.NodeDone {
			t.Fatalf("node %s is %s after a resume with no approval, want every node done: nothing runs again", n.ID, n.Status)
		}
	}
}

// TestResumeWithNoteRunsTheModelAndTheLawsWithTheNote checks that a note of the user runs the model node and the
// laws node again with the note in both tasks, and that the changed law is proposed again.
func TestResumeWithNoteRunsTheModelAndTheLawsWithTheNote(t *testing.T) {
	e := newEnv(t, "auto")
	toApprovalStop(t, e)
	if err := ResumeWithNote(e.run, "make the law cover an empty draft"); err != nil {
		t.Fatal(err)
	}
	e.tick()
	if e.node("model").Status != store.NodeRunning || e.node("laws").Status != store.NodeWaiting {
		t.Fatalf("model = %s, laws = %s, want the model running and the laws waiting", e.node("model").Status, e.node("laws").Status)
	}
	if task := e.lastStart("model").Task; !strings.Contains(task, "## Note from the user\nmake the law cover an empty draft\n") {
		t.Fatalf("the model task lacks the note:\n%s", task)
	}
	e.modelDone()
	if task := e.lastStart("laws").Task; !strings.Contains(task, "## Note from the user\nmake the law cover an empty draft\n") {
		t.Fatalf("the laws task lacks the note:\n%s", task)
	}
	writeTo(t, filepath.Join(e.run.LawDir("draft-keeps-row"), "LAWS.bend"), "run:\n  M.draft_keeps\n  M.draft_keeps\n")
	e.strongTest("draft-keeps-row")
	e.out("laws", "STATUS: done\n")
	e.tick()
	if r := e.latest(); !WaitsForApproval(r) {
		t.Fatalf("round = %s %q, want a stop for the approval of the changed law", r.Status, r.StopReason)
	}
}

// TestApprovedLawsDoNotStopAgainAndAChangedLawDoes checks that a new laws run with the same law file does not stop
// the round, and that a changed law file stops it with the state "changed".
func TestApprovedLawsDoNotStopAgainAndAChangedLawDoes(t *testing.T) {
	e := newEnv(t, "auto")
	toApprovalStop(t, e)
	if _, err := Approve(e.run); err != nil {
		t.Fatal(err)
	}
	e.tick()
	e.writeProof("draft-keeps-row", "VERDICT: COUNTEREXAMPLE\nMUTATION: n/a\n## Use case\nA draft with two rows.\nSTATUS: done\n")
	e.tick()
	// The round stops for the proof case. The note of the user runs the model node and the laws node again.
	if err := ResumeWithNote(e.run, "keep the law as it is"); err != nil {
		t.Fatal(err)
	}
	e.tick()
	e.modelDone()
	e.out("laws", "STATUS: done\n")
	e.tick()
	if r := e.latest(); r.Status != store.RoundRunning {
		t.Fatalf("round = %s %q, want running: the law did not change", r.Status, r.StopReason)
	}
	e.writeProof("draft-keeps-row", "VERDICT: COUNTEREXAMPLE\nMUTATION: n/a\n## Use case\nA draft with three rows.\nSTATUS: done\n")
	e.tick()
	if err := ResumeWithNote(e.run, "change the law"); err != nil {
		t.Fatal(err)
	}
	e.tick()
	e.modelDone()
	writeTo(t, filepath.Join(e.run.LawDir("draft-keeps-row"), "LAWS.bend"), "run:\n  M.draft_keeps\n  M.draft_keeps\n")
	e.strongTest("draft-keeps-row")
	e.out("laws", "STATUS: done\n")
	e.tick()
	if r := e.latest(); !WaitsForApproval(r) {
		t.Fatalf("round = %s %q, want a stop for the approval of the changed law", r.Status, r.StopReason)
	}
	if proposal := readFile(t, ProposalPath(e.run)); !strings.Contains(proposal, "- State: changed since your last approval") {
		t.Fatalf("the proposal does not say that the law changed:\n%s", proposal)
	}
}

// TestALawNeedsANoteForTheUser checks that the laws check refuses a law whose NOTE.md has no Why line, or whose Defs
// line gives the program nothing to break, and accepts the law with a full note.
func TestALawNeedsANoteForTheUser(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExplore()
	e.writeLaws(oneLawText, "draft-keeps-row")
	note := filepath.Join(e.run.LawDir("draft-keeps-row"), "NOTE.md")
	writeTo(t, note, "Intent: the draft file keeps its row.\n")
	if problem := checkLawsNow(e); !strings.Contains(problem, "laws/draft-keeps-row/NOTE.md has no Why line") {
		t.Fatalf("problem = %q, want the missing Why line", problem)
	}
	full := "Intent: the draft file keeps its row.\nWhy: a lost row loses the work of the user.\nDefs: "
	writeTo(t, note, full+"draft_keeps, gone\n")
	if problem := checkLawsNow(e); !strings.Contains(problem, "a def that is not in MODEL.bend: gone") {
		t.Fatalf("problem = %q, want the def that the model does not have", problem)
	}
	e.setModel(testModel + "\ndef row_of(s: Draft) -> Nat:\n  row(s)\n")
	writeTo(t, note, full+"row_of\n")
	if problem := checkLawsNow(e); !strings.Contains(problem, "a Defs line with no def that decides something") {
		t.Fatalf("problem = %q, want the def with nothing to break", problem)
	}
	writeTo(t, note, full+"draft_keeps\n")
	if problem := checkLawsNow(e); problem != "" {
		t.Fatalf("problem = %q, want none with a full note", problem)
	}
}

// TestARoundFromBeforeTheApprovalDoesNotStop checks that a round whose laws node ended before the approval existed
// goes on to the proofs with no stop.
func TestARoundFromBeforeTheApprovalDoesNotStop(t *testing.T) {
	e := newEnv(t, "auto")
	toApprovalStop(t, e)
	r := e.latest()
	r.Status = store.RoundRunning
	r.StopReason = ""
	r.ApprovalDue = false
	if err := store.SaveRound(e.run, r); err != nil {
		t.Fatal(err)
	}
	e.tick()
	if got := e.latest(); got.Status != store.RoundRunning || got.Node("proof-draft-keeps-row") == nil {
		t.Fatalf("round = %s %q, want running with a proof node", got.Status, got.StopReason)
	}
}

// TestANoteIsGoneWhenTheLawsNeedNoNewApproval checks that a note of the user does not stay in the round after the
// laws ran with it and no law changed. A later run of the model node or the laws node must not show an old note.
func TestANoteIsGoneWhenTheLawsNeedNoNewApproval(t *testing.T) {
	e := newEnv(t, "auto")
	toApprovalStop(t, e)
	if _, err := Approve(e.run); err != nil {
		t.Fatal(err)
	}
	e.tick()
	if err := Stop(e.run, e.d, "the user stopped the round"); err != nil {
		t.Fatal(err)
	}
	if err := ResumeWithNote(e.run, "check the laws again, and keep them when they are right"); err != nil {
		t.Fatal(err)
	}
	e.tick()
	e.modelDone()
	if task := e.lastStart("laws").Task; !strings.Contains(task, "## Note from the user\ncheck the laws again") {
		t.Fatalf("the laws task lacks the note:\n%s", task)
	}
	e.out("laws", "STATUS: done\n")
	e.tick()
	r := e.latest()
	if r.Status != store.RoundRunning {
		t.Fatalf("round = %s %q, want running: no law changed", r.Status, r.StopReason)
	}
	if r.Note != "" {
		t.Fatalf("the round still has the note %q after the laws needed no new approval", r.Note)
	}
}

// TestModelOnlyChangeUsesModelChangedSection checks that changing only MODEL.bend without editing LAWS.bend
// still waits for approval, and lists the law under the compact model-changed section rather than as a changed law file.
func TestModelOnlyChangeUsesModelChangedSection(t *testing.T) {
	e := newEnv(t, "auto")
	toApprovalStop(t, e)
	if _, err := Approve(e.run); err != nil {
		t.Fatal(err)
	}
	e.tick()
	if err := Stop(e.run, e.d, "the user stopped the round"); err != nil {
		t.Fatal(err)
	}
	if err := ResumeWithNote(e.run, "update the model only"); err != nil {
		t.Fatal(err)
	}
	e.tick()
	e.modelDoneWith("# updated model\n"+testModel, testModelMap)
	e.strongTest("draft-keeps-row")
	e.out("laws", "STATUS: done\n")
	e.tick()
	if r := e.latest(); !WaitsForApproval(r) {
		t.Fatalf("round = %s %q, want a stop for the approval after MODEL.bend changed", r.Status, r.StopReason)
	}
	proposal := readFile(t, ProposalPath(e.run))
	for _, want := range []string{
		"# Proposed laws: 1 of 1 wait for your approval",
		"## Laws whose file did not change (model changed): 1",
		"- `draft-keeps-row` (STATE, R1) — Draft file keeps its row",
	} {
		if !strings.Contains(proposal, want) {
			t.Fatalf("the proposal lacks %q:\n%s", want, proposal)
		}
	}
	if strings.Contains(proposal, "- State: changed since your last approval") {
		t.Fatalf("a model-only change must not render as a changed law file:\n%s", proposal)
	}
}
