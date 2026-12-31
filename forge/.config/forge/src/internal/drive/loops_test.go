package drive

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"forge/internal/coord"
	"forge/internal/rules"
	"forge/internal/store"
)

// setLoops writes the loops file of the forge home of the env.
func (e *env) setLoops(text string) {
	e.t.Helper()
	writeTo(e.t, filepath.Join(e.d.Home, "loops.json"), text)
}

// TestProofTimeLimitComesFromTheLoopsFile checks that a proof is cut after the minutes of the loops file, and that
// the summary names that number.
func TestProofTimeLimitComesFromTheLoopsFile(t *testing.T) {
	e := newEnv(t, "auto")
	e.setLoops(`{"proof":{"timeLimitMinutes":3}}`)
	startProofNow(t, e)
	e.clock = e.clock.Add(3 * time.Minute)
	e.tick()

	p := e.node("proof-draft-keeps-row")
	if p.Status != store.NodeDone || !p.Gap {
		t.Fatalf("proof status = %s, gap = %v, want done and a gap at 3 minutes", p.Status, p.Gap)
	}
	if p.Summary != "proof gap: time limit, no result after 3 minutes" {
		t.Fatalf("proof summary = %q", p.Summary)
	}
}

// TestUnverifiedLimitComesFromTheLoopsFile checks that with a limit of 1 the first UNVERIFIED result makes the law
// a proof gap, with no second try.
func TestUnverifiedLimitComesFromTheLoopsFile(t *testing.T) {
	e := newEnv(t, "auto")
	e.setLoops(`{"proof":{"unverifiedTries":1}}`)
	proofToRunning(t, e)
	e.writeProof("draft-keeps-row", unverifiedResult)
	e.tick()

	p := e.node("proof-draft-keeps-row")
	if p.Status != store.NodeDone || !p.Gap {
		t.Fatalf("proof status = %s, gap = %v, want done and a gap after one unverified result", p.Status, p.Gap)
	}
}

// TestFactRoundLimitComesFromTheLoopsFile checks that with a limit of 1 the first explore task is the last fact
// round, and that MORE: facts is a failed try that adds no fact node.
func TestFactRoundLimitComesFromTheLoopsFile(t *testing.T) {
	e := newEnv(t, "auto")
	e.setLoops(`{"explore":{"factRounds":1}}`)
	e.toExploreWith(questionsTwoFacts)
	e.factDone(1, 1)
	e.factDone(1, 2)
	e.tick()
	if !strings.Contains(e.lastStart("explore").Task, "This is the last fact round. Write the spec now.") {
		t.Fatalf("the explore task of fact round 1 lacks the last-round text:\n%s", e.lastStart("explore").Task)
	}
	writeTo(t, e.run.QuestionsPath(2), "Q3 [fact]: which test covers the row?\n")
	e.out("explore", "SUMMARY: more facts needed\nMORE: facts\nSTATUS: done\n")
	e.tick()
	for _, n := range e.latest().Nodes {
		if strings.HasPrefix(n.ID, "fact-r2-") {
			t.Fatalf("node %s was added, want no fact round 2 with a limit of 1", n.ID)
		}
	}
	found := false
	for _, l := range e.logLines("failed") {
		if strings.Contains(l.Text, "MORE: facts is not accepted in fact round 1") {
			found = true
		}
	}
	if !found {
		t.Fatal("the log has no failed line for MORE: facts in fact round 1")
	}
}

// TestAThirdFactRoundRunsWhenTheLoopsFileAllowsIt checks that with a limit of 3 the explore task of fact round 2
// is not the last one, and that MORE: facts there adds the fact node of fact round 3.
func TestAThirdFactRoundRunsWhenTheLoopsFileAllowsIt(t *testing.T) {
	e := newEnv(t, "auto")
	e.setLoops(`{"explore":{"factRounds":3}}`)
	e.toExploreWith(questionsTwoFacts)
	e.factDone(1, 1)
	e.factDone(1, 2)
	e.tick()
	writeTo(t, e.run.QuestionsPath(2), "Q3 [fact]: which test covers the row?\n")
	e.out("explore", "MORE: facts\nSTATUS: done\n")
	e.tick()
	e.factDone(2, 3)
	e.tick()
	if strings.Contains(e.lastStart("explore").Task, "This is the last fact round.") {
		t.Fatalf("the explore task of fact round 2 says it is the last one, with a limit of 3:\n%s", e.lastStart("explore").Task)
	}
	writeTo(t, e.run.QuestionsPath(3), "Q4 [fact]: which caller reads the row?\n")
	e.out("explore", "MORE: facts\nSTATUS: done\n")
	e.tick()
	if got := e.node("fact-r3-q4").Status; got != store.NodeRunning {
		t.Fatalf("fact-r3-q4 status = %s, want running", got)
	}
}

// TestSendBackLimitComesFromTheLoopsFile checks that with a limit of 1 the coordinator is asked one time, and that
// the next stop of the same cause stops the round with the limit text.
func TestSendBackLimitComesFromTheLoopsFile(t *testing.T) {
	e := newEnv(t, "auto")
	e.setLoops(`{"coordinator":{"sendBacks":1}}`)
	e.mismatchToSecond()
	e.co.stops = []coord.StopDecision{{Kind: "retry", Hint: "hint one"}}
	e.tick()
	e.out("review", "SKILLS: technical, code-review\n## Risks\n- none\nVERDICT: pass\nCOMPARE: mismatch\n## Mismatch\nstill different\nSTATUS: done\n")
	e.tick()
	r := e.latest()
	if r.Status != store.RoundStopped || !strings.Contains(r.StopReason, "the coordinator already sent it back 1 time") {
		t.Fatalf("round = %s %q, want stopped with the limit text", r.Status, r.StopReason)
	}
	if got := len(e.co.stopInputs); got != 1 {
		t.Fatalf("coordinator was asked %d times, want 1: the second stop must not ask", got)
	}
}

// TestALoopsFileWithAFaultKeepsTheLastGoodLimits checks the limits that a running driver uses: the defaults with
// no file, the file when it is good, and the last good read when the file gets a fault.
func TestALoopsFileWithAFaultKeepsTheLastGoodLimits(t *testing.T) {
	e := newEnv(t, "auto")
	if got := e.d.loops(); got != rules.DefaultLoops() {
		t.Fatalf("limits with no file = %+v, want the defaults", got)
	}
	e.setLoops(`{"proof":{"timeLimitMinutes":3}}`)
	if got := e.d.loops().Proof.TimeLimitMinutes; got != 3 {
		t.Fatalf("time limit = %d, want 3 from the file", got)
	}
	e.setLoops(`{`)
	if got := e.d.loops().Proof.TimeLimitMinutes; got != 3 {
		t.Fatalf("time limit = %d after a fault in the file, want 3: the last good read", got)
	}
}

// TestLoopRefusesALoopsFileWithAFault checks that the driver does not start on a loops file with a fault: Loop
// returns the fault, and no round is opened.
func TestLoopRefusesALoopsFileWithAFault(t *testing.T) {
	e := newEnv(t, "auto")
	e.setLoops(`{"parallel":0}`)
	err := Loop(e.run, e.d)
	if err == nil || !strings.Contains(err.Error(), "parallel is 0") {
		t.Fatalf("Loop error = %v, want the fault of the loops file", err)
	}
	if _, ok, _ := store.LatestRound(e.run); ok {
		t.Fatal("the driver opened a round with a loops file that has a fault")
	}
}

// TestTheMismatchLimitComesFromTheLoopsFile checks review.proveReturns: with a limit of 2, the second mismatch of
// the review in a round runs the model and the laws again, and the coordinator is not asked about a stop.
func TestTheMismatchLimitComesFromTheLoopsFile(t *testing.T) {
	e := newEnv(t, "auto")
	e.setLoops(`{"review":{"proveReturns":2}}`)
	e.mismatchToSecond()
	e.tick()

	r := e.latest()
	if r.Status != store.RoundRunning || r.MismatchReturns() != 2 {
		t.Fatalf("round = %s %q, mismatch returns = %d, want running with 2 returns", r.Status, r.StopReason, r.MismatchReturns())
	}
	if last := e.ag.starts[len(e.ag.starts)-1]; last.Node != "model" {
		t.Fatalf("last start = %s, want the model node after the second mismatch", last.Node)
	}
	if len(e.co.stopInputs) != 0 {
		t.Fatalf("the coordinator was asked about a stop %d times, and the limit allows a second return", len(e.co.stopInputs))
	}
}
