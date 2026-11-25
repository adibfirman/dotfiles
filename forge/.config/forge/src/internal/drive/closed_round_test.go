package drive

import (
	"strings"
	"testing"

	"forge/internal/coord"
	"forge/internal/store"
)

// closedNote is the sentence that the questions and explore tasks of a round get after a closed round.
const closedNote = "Round 1 was stopped and is closed. Its uncommitted changes, if any, are still in the worktree: read the real state of the branches and the worktree first, and say in the spec what this round keeps and what it replaces."

// stopRoundOne runs round 1 to its explore node, where the coordinator stops the round.
func (e *env) stopRoundOne() {
	e.t.Helper()
	e.co.decisions = []coord.Decision{{Kind: "stop", Reason: "needs the user"}}
	e.toExplore()
	e.out("explore", "STATUS: failed: x\n")
	e.tick()
	if got := e.latest().Status; got != store.RoundStopped {
		e.t.Fatalf("round 1 status = %s, want stopped", got)
	}
}

// roundOne loads round 1 of the run from its file.
func (e *env) roundOne() store.Round {
	e.t.Helper()
	r, err := store.LoadRound(e.run, 1)
	if err != nil {
		e.t.Fatal(err)
	}
	return r
}

// TestStoppedRoundClosesForFollowup checks that a follow-up on a stopped round closes that round, and that
// the next round starts at explore, even when the follow-up names prove and the run could prove.
func TestStoppedRoundClosesForFollowup(t *testing.T) {
	e := newEnv(t, "auto")
	e.stopRoundOne()
	old := e.roundOne().StopReason
	e.writeSpec(specText)
	e.writeLaws(oneLawText)
	if _, err := store.AppendFollowup(e.run, store.Followup{Text: "also do Y", Start: "prove"}); err != nil {
		t.Fatal(err)
	}
	if res := e.tick(); !res.Changed || res.Finished {
		t.Fatalf("tick = %+v, want a change and no finish", res)
	}
	r1 := e.roundOne()
	if !r1.Closed || r1.Status != store.RoundStopped || r1.StopReason != "closed by a follow-up: "+old {
		t.Fatalf("round 1 closed = %v, status = %s, reason = %q; want closed, stopped, and the prefixed reason", r1.Closed, r1.Status, r1.StopReason)
	}
	r2 := e.latest()
	if r2.N != 2 || r2.Start != store.StepExplore || r2.Status != store.RoundRunning || r2.Followup == nil || r2.Followup.Text != "also do Y" {
		t.Fatalf("round 2 = %+v, want a running explore round with the follow-up", r2)
	}
	if r2.Node("questions") == nil {
		t.Fatal("round 2 has no questions node")
	}
	closedLines, err := store.ReadLog(e.run, 1)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, l := range closedLines {
		if l.Text == "round 1 is closed: a follow-up starts round 2" {
			found = true
		}
	}
	if !found {
		t.Fatalf("round 1 log has no closed line: %+v", closedLines)
	}
	if got := e.logLines("round"); len(got) != 1 || !strings.Contains(got[0].Text, "round 1 was stopped and is closed, so the round starts at explore") {
		t.Fatalf("round 2 log = %+v, want the closed reason", got)
	}
	if got := readFile(t, e.run.SpecPath()); !strings.Contains(got, "- 2026-11-23: also do Y") {
		t.Fatalf("SPEC.md has no note of the follow-up:\n%s", got)
	}
	e.tick()
	if task := e.lastStart("questions").Task; !strings.Contains(task, closedNote) {
		t.Fatalf("questions task of round 2 has no closed note:\n%s", task)
	}
}

// TestStoppedRoundWithNoFollowupWaits checks that a stopped round with no pending follow-up is not closed,
// and that the driver ends.
func TestStoppedRoundWithNoFollowupWaits(t *testing.T) {
	e := newEnv(t, "auto")
	e.stopRoundOne()
	if res := e.tick(); !res.Finished {
		t.Fatalf("a stopped round with no follow-up must finish the driver, got %+v", res)
	}
	r := e.roundOne()
	if r.Closed || r.N != 1 || r.Status != store.RoundStopped || strings.HasPrefix(r.StopReason, "closed by a follow-up") {
		t.Fatalf("round 1 = %+v, want the same stopped round", r)
	}
	if _, ok, _ := store.LatestRound(e.run); !ok || e.latest().N != 1 {
		t.Fatal("a round was opened with no follow-up")
	}
}

// TestClosedRoundClosesLiveTerminal checks that a node that still records a terminal gets it closed when its round closes.
func TestClosedRoundClosesLiveTerminal(t *testing.T) {
	e := newEnv(t, "auto")
	e.stopRoundOne()
	r := e.roundOne()
	r.Node("explore").Terminal = "t-live-1"
	if err := store.SaveRound(e.run, r); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AppendFollowup(e.run, store.Followup{Text: "also do Y", Start: "explore"}); err != nil {
		t.Fatal(err)
	}
	e.tick()
	closed := false
	for _, n := range e.ag.closed {
		if n == "explore" {
			closed = true
		}
	}
	if !closed {
		t.Fatalf("the live terminal of explore was not closed: closed = %v", e.ag.closed)
	}
	after := e.roundOne()
	if got := after.Node("explore").Terminal; got != "" {
		t.Fatalf("round 1 explore still records terminal %q", got)
	}
}

// TestClosedRoundCannotResume checks that Resume refuses a closed round, which can be seen in the short
// time between the close and the start of the next round.
func TestClosedRoundCannotResume(t *testing.T) {
	e := newEnv(t, "auto")
	e.stopRoundOne()
	r := e.roundOne()
	r.Closed = true
	r.StopReason = "closed by a follow-up: " + r.StopReason
	if err := store.SaveRound(e.run, r); err != nil {
		t.Fatal(err)
	}
	err := Resume(e.run)
	if err == nil || err.Error() != "a closed round cannot resume: send a follow-up" {
		t.Fatalf("Resume error = %v, want the closed-round refusal", err)
	}
	if got := e.roundOne().Status; got != store.RoundStopped {
		t.Fatalf("round 1 status after refused resume = %s, want stopped", got)
	}
}

// TestRoundFileWithoutClosedLoads checks that an old round.json with no closed field loads, is not closed,
// and that a stopped round without the field is written without it.
func TestRoundFileWithoutClosedLoads(t *testing.T) {
	e := newEnv(t, "auto")
	writeTo(t, e.run.RoundPath(1), `{"n":1,"start":"explore","step":"explore","status":"stopped","stopReason":"old reason","nodes":[]}`)
	r := e.roundOne()
	if r.Closed || r.StopReason != "old reason" {
		t.Fatalf("old round = %+v, want not closed with its old reason", r)
	}
	if res := e.tick(); !res.Finished {
		t.Fatalf("old stopped round must finish the driver, got %+v", res)
	}
	e2 := newEnv(t, "auto")
	e2.stopRoundOne()
	if got := readFile(t, e2.run.RoundPath(1)); strings.Contains(got, `"closed"`) {
		t.Fatalf("round file of a stopped round has a closed field:\n%s", got)
	}
}
