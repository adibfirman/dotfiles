package drive

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"forge/internal/bendx"
	"forge/internal/store"
)

const (
	pbtNode = "pbt-draft-keeps-row"
	pbtDone = "The inputs are lists of events.\nSUMMARY: the law is tested\nSTATUS: done\n"
)

// toPBT runs round 1 until the PBT node of draft-keeps-row runs. The law has no test yet.
func toPBT(t *testing.T, e *env) {
	t.Helper()
	e.noPBT = true
	toApprovalStop(t, e)
	if n := e.node(pbtNode); n.Status != store.NodeRunning {
		t.Fatalf("PBT node = %s, want running after the laws", n.Status)
	}
}

// pbtResult makes the PBT agent end, after it wrote a script. real is the result of the script on the model, and
// broken its result on each broken model.
func (e *env) pbtResult(real, broken bendx.PBTResult, out string) {
	e.t.Helper()
	writeTo(e.t, filepath.Join(e.run.LawDir("draft-keeps-row"), "pbt.mjs"), "the script\n")
	e.d.Bend.PBT = func(_, _, model string) (bendx.PBTResult, error) {
		if model == "" {
			return real, nil
		}
		return broken, nil
	}
	e.out(pbtNode, out)
	e.tick()
}

// passedPBT is a full run that passes.
func passedPBT() bendx.PBTResult {
	res, _ := strongPBT("", "", "")
	return res
}

// TestEachLawIsTestedBeforeTheApproval checks that a new law gets a PBT agent with the defs and the limits in its task,
// that the user is asked only after it, and that the proposal has the result.
func TestEachLawIsTestedBeforeTheApproval(t *testing.T) {
	e := newEnv(t, "auto")
	e.setLoops(`{"pbt":{"runs":15000,"minHits":70}}`)
	toPBT(t, e)
	if r := e.latest(); r.Status != store.RoundRunning || r.Node("proof-draft-keeps-row") != nil {
		t.Fatalf("round = %s %q, want no stop and no proof before the test", r.Status, r.StopReason)
	}
	start := e.lastStart(pbtNode)
	if start.Role != "pbt" {
		t.Fatalf("role = %q, want pbt", start.Role)
	}
	for _, want := range []string{"Defs that the program breaks to check your script: draft_keeps", "Inputs to try: 15000. Inputs that must reach the condition of the law: 70.", "/laws/draft-keeps-row/pbt.mjs"} {
		if !strings.Contains(start.Task, want) {
			t.Fatalf("the task lacks %q:\n%s", want, start.Task)
		}
	}
	e.pbtResult(passedPBT(), failedPBT("[5]"), pbtDone)
	r := e.latest()
	if !WaitsForApproval(r) || strings.Contains(r.StopReason, "weak") {
		t.Fatalf("round = %s %q, want the stop for the approval with no weak test", r.Status, r.StopReason)
	}
	if n := e.node(pbtNode); n.Status != store.NodeDone || n.Gap || n.Summary != "strong: 20000 inputs, 500 reach the condition of the law" {
		t.Fatalf("PBT node = %s, gap %t, %q", n.Status, n.Gap, n.Summary)
	}
	if proposal := readFile(t, ProposalPath(e.run)); !strings.Contains(proposal, "| 1 | draft-keeps-row |") {
		t.Fatalf("the proposal lacks the row of the strong test:\n%s", proposal)
	}
}

// TestTheLimitsOfATestComeFromTheLoopsFile checks that the driver judges a script by pbt.runs and pbt.minHits.
func TestTheLimitsOfATestComeFromTheLoopsFile(t *testing.T) {
	for limits, want := range map[string]string{
		`{"pbt":{"runs":20001}}`:  "tried 20000 inputs, and it needs 20001",
		`{"pbt":{"minHits":501}}`: "only 500 of 20000 inputs reach the condition",
	} {
		e := newEnv(t, "auto")
		e.setLoops(limits)
		toPBT(t, e)
		e.pbtResult(passedPBT(), failedPBT("[5]"), pbtDone)
		if n := e.node(pbtNode); n.Weak != 1 || !strings.Contains(n.LastError, want) {
			t.Errorf("%s: weak = %d, error = %q, want 1 weak test with %q", limits, n.Weak, n.LastError, want)
		}
	}
}

// TestAWeakTestIsRepairedTwiceAndThenTheUserDecides checks that a weak test goes back to its agent with the reason and
// no coordinator, that the round then stops with the mark, also for a law that the user approved before, and that the
// approval holds while nothing changes.
func TestAWeakTestIsRepairedTwiceAndThenTheUserDecides(t *testing.T) {
	e := newEnv(t, "auto")
	toPBT(t, e)
	e.approveLaws("draft-keeps-row")
	for try := 1; try <= 2; try++ {
		e.pbtResult(passedPBT(), passedPBT(), pbtDone)
		if n := e.node(pbtNode); n.Status != store.NodeRunning || n.Weak != try {
			t.Fatalf("after weak test %d: node = %s, weak = %d, want a repair", try, n.Status, n.Weak)
		}
		if task := e.lastStart(pbtNode).Task; !strings.Contains(task, "the test is weak: the script also passes on all") {
			t.Fatalf("the repair does not know the reason:\n%s", task)
		}
	}
	e.pbtResult(passedPBT(), passedPBT(), pbtDone)
	r := e.latest()
	if n := e.node(pbtNode); n.Status != store.NodeDone || !n.Gap || !WaitsForApproval(r) || !strings.Contains(r.StopReason, "0 of 1 laws are new or changed, and 1 laws have a weak random test") {
		t.Fatalf("node = %s, round = %s %q, want a stop for the weak test", n.Status, r.Status, r.StopReason)
	}
	if proposal := readFile(t, ProposalPath(e.run)); !strings.Contains(proposal, "### Weak tests that you accept with your approval: 1") || !strings.Contains(proposal, "- `draft-keeps-row` | the script also passes on all") {
		t.Fatalf("the proposal lacks the weak test:\n%s", proposal)
	}
	if len(e.co.inputs) != 0 {
		t.Fatalf("the coordinator was asked for a weak test: %+v", e.co.inputs)
	}
	if _, err := Approve(e.run); err != nil {
		t.Fatal(err)
	}
	e.tick()
	if e.node("proof-draft-keeps-row").Status != store.NodeRunning {
		t.Fatalf("no proof runs after the approval of a weak test")
	}
	// The laws run again and change nothing: the user is not asked again, and no agent runs.
	starts := e.proofStarts(pbtNode)
	r = e.latest()
	if err := queuePBT(&e.run, e.d, &r); err != nil {
		t.Fatal(err)
	}
	if n := r.Node(pbtNode); n.Status != store.NodeDone || !n.Gap || e.proofStarts(pbtNode) != starts {
		t.Fatalf("PBT node = %s, want the accepted weak test to stay", n.Status)
	}
}

// TestACounterexampleOfATestNeedsBend checks that a failing input counts only when Bend confirms it, that the case is
// in the proposal, that the user cannot approve it, and that the note of the user runs the model and the laws again.
func TestACounterexampleOfATestNeedsBend(t *testing.T) {
	e := newEnv(t, "auto")
	toPBT(t, e)
	e.pbtResult(failedPBT("[5]"), failedPBT("[5]"), pbtDone)
	if n := e.node(pbtNode); n.Weak != 1 || !strings.Contains(n.LastError, "the script fails for [5], and cex/ does not confirm it") {
		t.Fatalf("weak = %d, error = %q, want a repair: nothing confirms the input", n.Weak, n.LastError)
	}
	writeTo(t, filepath.Join(e.run.LawDir("draft-keeps-row"), "cex", "PROOF.bend"), "the proof\n")
	e.pbtResult(failedPBT("[5]"), failedPBT("[5]"), "## Use case\nA draft with five rows.\n\n"+pbtDone)
	r := e.latest()
	if !WaitsForApproval(r) || !strings.Contains(r.StopReason, "1 laws are false for an input") || e.node(pbtNode).Status != store.NodeStopped {
		t.Fatalf("round = %s %q, node = %s, want a stop with the case", r.Status, r.StopReason, e.node(pbtNode).Status)
	}
	if proposal := readFile(t, ProposalPath(e.run)); !strings.Contains(proposal, "### Laws that are false for an input: 1") || !strings.Contains(proposal, "A draft with five rows.") {
		t.Fatalf("the proposal lacks the case:\n%s", proposal)
	}
	if _, err := Approve(e.run); err == nil || !strings.Contains(err.Error(), "false for an input: draft-keeps-row") {
		t.Fatalf("Approve = %v, want a refusal while the case is open", err)
	}
	// A plain resume runs the test again with no change of the law, and the case is open again.
	if err := Resume(e.run); err != nil {
		t.Fatal(err)
	}
	e.tick()
	if e.node(pbtNode).Status != store.NodeRunning || len(openFixes(e.node("laws"))) != 0 || e.proofStarts("laws") != 1 {
		t.Fatalf("PBT node = %s, open cases = %v, want only a new test after a plain resume", e.node(pbtNode).Status, e.node("laws").Fixes)
	}
	e.pbtResult(failedPBT("[5]"), failedPBT("[5]"), "## Use case\nA draft with five rows.\n\n"+pbtDone)
	if err := ResumeWithNote(e.run, "draft-keeps-row: change the law"); err != nil {
		t.Fatal(err)
	}
	e.tick()
	for _, node := range []string{"model", "laws"} {
		if node == "laws" {
			e.modelDone()
		}
		if task := e.lastStart(node).Task; !strings.Contains(task, "Result: counterexample\nUse case: A draft with five rows.") {
			t.Fatalf("the %s task lacks the case:\n%s", node, task)
		}
	}
	e.out("laws", "STATUS: done\n")
	e.tick()
	if n := e.node(pbtNode); n.Status != store.NodeRunning || n.Weak != 0 || len(openFixes(e.node("laws"))) != 0 {
		t.Fatalf("PBT node = %s with %d weak tests and open cases %v, want a new test and no open case", n.Status, n.Weak, e.node("laws").Fixes)
	}
}

// TestAProvedLawIsNotFalse checks that a script that fails on a law with a proof that holds is a wrong script, also
// when the agent gives a use case, and that its weak test does not stop the round.
func TestAProvedLawIsNotFalse(t *testing.T) {
	e := newEnv(t, "auto")
	e.setLoops(`{"pbt":{"repairs":1}}`)
	toPBT(t, e)
	e.approveLaws("draft-keeps-row")
	law := e.run.LawDir("draft-keeps-row")
	writeTo(t, filepath.Join(law, "PROOF.bend"), "the proof\n")
	writeTo(t, filepath.Join(law, "cex", "PROOF.bend"), "the proof\n")
	h, err := bendx.Hashes(e.run.LawsDir(), "draft-keeps-row")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SaveProved(e.run, map[string]store.Proved{"draft-keeps-row": {Model: h.Model, Laws: h.Laws, Proof: h.Proof, Round: 1}}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		e.pbtResult(failedPBT("[5]"), failedPBT("[5]"), "## Use case\nA draft with five rows.\n\n"+pbtDone)
	}
	n := e.node(pbtNode)
	if n.Status != store.NodeDone || !strings.Contains(n.Summary, "weak: the law has a proof that holds") {
		t.Fatalf("PBT node = %s %q, want a weak test: the law is proved", n.Status, n.Summary)
	}
	if r := e.latest(); r.Status != store.RoundRunning || r.Node("plan") == nil {
		t.Fatalf("round = %s %q, want the plan with no question", r.Status, r.StopReason)
	}
}

// TestAStrongTestRunsAgainWithNoAgent checks that a model change runs a strong script again in the program, and that an
// agent starts only when the script is not strong any more, or when the law changed.
func TestAStrongTestRunsAgainWithNoAgent(t *testing.T) {
	for name, tt := range map[string]struct {
		broken bendx.PBTResult
		law    string
		starts int
	}{
		"still strong":  {failedPBT("[5]"), "", 0},
		"weak now":      {passedPBT(), "", 1},
		"a changed law": {failedPBT("[5]"), "run:\n  M.draft_keeps\n  M.draft_keeps\n", 1},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, "auto")
			toApprovalStop(t, e)
			if err := ResumeWithNote(e.run, "change the model"); err != nil {
				t.Fatal(err)
			}
			e.d.Bend.PBT = func(_, _, model string) (bendx.PBTResult, error) {
				if model == "" {
					return passedPBT(), nil
				}
				return tt.broken, nil
			}
			e.tick()
			e.modelDoneWith(changedModel, changedModelMap)
			if tt.law != "" {
				writeTo(t, filepath.Join(e.run.LawDir("draft-keeps-row"), "LAWS.bend"), tt.law)
			}
			e.out("laws", "STATUS: done\n")
			e.tick()
			e.tick()
			if got := e.proofStarts(pbtNode); got != tt.starts {
				t.Fatalf("PBT agents = %d, want %d", got, tt.starts)
			}
			rec, err := currentPBT(e.run, "draft-keeps-row")
			if err != nil || (rec.Result == bendx.PBTStrong) != (tt.starts == 0) {
				t.Fatalf("record = %+v, %v", rec, err)
			}
			if got := WaitsForApproval(e.latest()); got != (tt.starts == 0) {
				t.Fatalf("waits for the approval = %t with %d agents", got, tt.starts)
			}
		})
	}
}

// TestAPBTAgentCannotChangeTheLaw checks that a try fails when the model or the law changed after the laws node.
func TestAPBTAgentCannotChangeTheLaw(t *testing.T) {
	e := newEnv(t, "auto")
	toPBT(t, e)
	writeTo(t, filepath.Join(e.run.LawDir("draft-keeps-row"), "LAWS.bend"), "an easier law\n")
	e.pbtResult(passedPBT(), failedPBT("[5]"), pbtDone)
	if len(e.co.inputs) != 1 || !strings.Contains(e.co.inputs[0].Error, "changed after the laws node: both are fixed") {
		t.Fatalf("coordinator inputs = %+v, want a failed try for the changed law", e.co.inputs)
	}
}

// TestAProofWaitsForTheRandomTests checks that a proof that waits from before does not start while a test is open.
func TestAProofWaitsForTheRandomTests(t *testing.T) {
	r := store.Round{Nodes: []store.Node{
		{ID: "laws", Kind: store.KindLaws, Status: store.NodeDone},
		{ID: "proof-a", Kind: store.KindProof, Status: store.NodeWaiting, Deps: []string{"laws"}},
		{ID: "pbt-a", Kind: store.KindPBT, Status: store.NodeRunning, Deps: []string{"laws"}},
	}}
	if id, ok := nextStartable(r, nil, 4); ok {
		t.Fatalf("%s starts while the test runs", id)
	}
	r.Nodes[2].Status = store.NodeDone
	if id, _ := nextStartable(r, nil, 4); id != "proof-a" {
		t.Fatalf("next = %q, want proof-a after the test", id)
	}
}

// TestARoundFromBeforeTheTestsGoesOn checks a round whose laws node ended before the PBT nodes existed: it gets no PBT
// node, and it goes from the approval to the proofs.
func TestARoundFromBeforeTheTestsGoesOn(t *testing.T) {
	e := newEnv(t, "auto")
	toApprovalStop(t, e)
	r := e.latest()
	var nodes []store.Node
	for _, n := range r.Nodes {
		if n.Kind != store.KindPBT {
			nodes = append(nodes, n)
		}
	}
	r.Nodes = nodes
	if err := store.SaveRound(e.run, r); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(pbtPath(e.run, "draft-keeps-row")); err != nil {
		t.Fatal(err)
	}
	if _, err := Approve(e.run); err != nil {
		t.Fatal(err)
	}
	e.tick()
	if r := e.latest(); r.Node(pbtNode) != nil || r.Node("proof-draft-keeps-row") == nil {
		t.Fatalf("nodes = %+v, want a proof and no PBT node", r.Nodes)
	}
}

// TestALawThatLeavesTheListNeedsNoTest checks that the open PBT node of a law that is now a test line is done.
func TestALawThatLeavesTheListNeedsNoTest(t *testing.T) {
	e := newEnv(t, "auto")
	toPBT(t, e)
	r := e.latest()
	r.Node(pbtNode).Status = store.NodeWaiting
	writeTo(t, filepath.Join(e.run.LawsDir(), "laws.md"), "## Laws\n\n## Tests\n- R1 | the row stays (view)\n- R2 | the name (view)\n")
	if err := queuePBT(&e.run, e.d, &r); err != nil {
		t.Fatal(err)
	}
	if n := r.Node(pbtNode); n.Status != store.NodeDone || !strings.Contains(n.Summary, "not in laws.md any more") {
		t.Fatalf("PBT node = %s %q, want done", n.Status, n.Summary)
	}
}
