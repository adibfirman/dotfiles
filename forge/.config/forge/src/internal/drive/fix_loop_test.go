package drive

import (
	"path/filepath"
	"strings"
	"testing"

	"forge/internal/coord"
	"forge/internal/store"
)

// reviewFix is a review output with the verdict fix and one must fix. The run in these tests has no law.
func reviewFix(must string) string {
	return "SKILLS: technical, code-review\n## Risks\n- none\nVERDICT: fix\nCOMPARE: match\n## Must fix\n- " + must + "\nSTATUS: done\n"
}

// fixDone writes the output of a fix node. Its file changes are whatever the test wrote before this call.
func (e *env) fixDone() {
	e.t.Helper()
	e.out("fix-review", "## Changes\n- x.txt: changed the row\n## Notes\n- none\nSUMMARY: fixed\nSTATUS: done\n")
}

// reviewCount returns how many times the review node started.
func (e *env) reviewCount() int {
	n := 0
	for _, s := range e.ag.nodesStarted() {
		if s == "review" {
			n++
		}
	}
	return n
}

// toFixLoopFirstFix runs round 1 to the first review fix, and the fix node that starts from it.
func (e *env) toFixLoopFirstFix(must string) {
	e.config("true")
	e.toReview()
	e.out("review", reviewFix(must))
	e.tick()
	if len(e.co.stopInputs) != 0 {
		e.t.Fatal("the coordinator was asked at the first review fix, but the first fix needs no call")
	}
	if last := e.ag.starts[len(e.ag.starts)-1]; last.Node != "fix-review" {
		e.t.Fatalf("after the first review fix, the last start = %s, want fix-review", last.Node)
	}
}

// TestFixLoopNoChangeAsksCoordinatorOnce checks that a review fix that changed nothing asks the coordinator once, at
// once, with no second review; and that a retry runs the fix node with the hint, then the tests and the review.
func TestFixLoopNoChangeAsksCoordinatorOnce(t *testing.T) {
	e := newEnv(t, "auto")
	e.toFixLoopFirstFix("x.txt:1: change it")
	e.co.stops = []coord.StopDecision{{Kind: "retry", Reason: "the fix misread the must fix", Hint: "change the row in x.txt"}}
	e.fixDone()
	e.tick()
	if len(e.co.stopInputs) != 1 {
		t.Fatalf("coordinator asked %d times, want once", len(e.co.stopInputs))
	}
	if about := e.co.stopInputs[0].About; !strings.Contains(about, "(a) the fix node fix-review changed nothing") || !strings.Contains(about, "x.txt:1: change it") {
		t.Fatalf("coordinator reason = %q, want the cause (a) and the must fix", about)
	}
	if e.reviewCount() != 1 {
		t.Fatalf("review starts = %d, want 1: no review runs on the same code", e.reviewCount())
	}
	if fix := e.ag.starts[len(e.ag.starts)-1]; fix.Node != "fix-review" || !strings.Contains(fix.Task, "change the row in x.txt") {
		t.Fatalf("last start = %s, want the fix node with the hint:\n%s", fix.Node, fix.Task)
	}
	if e.latest().Status != store.RoundRunning {
		t.Fatalf("round = %s, want running after a retry", e.latest().Status)
	}
	writeTo(e.t, filepath.Join(e.run.Worktree, "x.txt"), "row fixed\n")
	e.fixDone()
	e.tick()
	if e.reviewCount() != 2 {
		t.Fatalf("review starts = %d, want 2 after the retried fix changed a file", e.reviewCount())
	}
}

// TestFixLoopStopEndsRound checks that a coordinator stop after a review fix that changed nothing ends the round with
// the loop reason and the coordinator reason.
func TestFixLoopStopEndsRound(t *testing.T) {
	e := newEnv(t, "auto")
	e.toFixLoopFirstFix("x.txt:1: change it")
	e.co.stops = []coord.StopDecision{{Kind: "stop", Reason: "needs a decision of the user"}}
	e.fixDone()
	e.tick()
	r := e.latest()
	if r.Status != store.RoundStopped {
		t.Fatalf("round = %s, want stopped", r.Status)
	}
	if !strings.HasPrefix(r.StopReason, fixLoopReason) || !strings.HasSuffix(r.StopReason, "needs a decision of the user") {
		t.Fatalf("stop reason = %q", r.StopReason)
	}
	fixStarts := 0
	for _, s := range e.ag.nodesStarted() {
		if s == "fix-review" {
			fixStarts++
		}
	}
	if fixStarts != 1 {
		t.Fatalf("fix-review starts = %d, want 1: a stop starts no fix", fixStarts)
	}
}

// TestFixLoopResumeRunsReviewWithoutAsking checks that a resume after the loop stop runs the review again, and that
// the review with the same fix asks no coordinator at once.
func TestFixLoopResumeRunsReviewWithoutAsking(t *testing.T) {
	e := newEnv(t, "auto")
	e.toFixLoopFirstFix("x.txt:1: change it")
	e.co.stops = []coord.StopDecision{{Kind: "stop", Reason: "needs a decision of the user"}}
	e.fixDone()
	e.tick()
	run, err := store.LoadRun(e.run.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := Resume(run); err != nil {
		t.Fatalf("resume: %v", err)
	}
	e.tick()
	if last := e.ag.starts[len(e.ag.starts)-1]; last.Node != "review" {
		t.Fatalf("after resume, the last start = %s, want review", last.Node)
	}
	e.out("review", reviewFix("x.txt:1: change it"))
	e.tick()
	if len(e.co.stopInputs) != 1 {
		t.Fatalf("coordinator asked %d times, want 1: the resume asks no one at once", len(e.co.stopInputs))
	}
	if last := e.ag.starts[len(e.ag.starts)-1]; last.Node != "fix-review" {
		t.Fatalf("after the resumed review, the last start = %s, want fix-review", last.Node)
	}
}

// TestFixLoopChangedFileNewMustFixDoesNotAsk checks that a fix that changed a file, followed by a new must fix,
// goes on with no coordinator call.
func TestFixLoopChangedFileNewMustFixDoesNotAsk(t *testing.T) {
	e := newEnv(t, "auto")
	e.toFixLoopFirstFix("x.txt:1: change it")
	writeTo(t, filepath.Join(e.run.Worktree, "x.txt"), "row two\n")
	e.fixDone()
	e.tick()
	e.out("review", reviewFix("y.txt:2: add the name"))
	e.tick()
	if len(e.co.stopInputs) != 0 {
		t.Fatalf("coordinator asked %d times, want none", len(e.co.stopInputs))
	}
	if last := e.ag.starts[len(e.ag.starts)-1]; last.Node != "fix-review" {
		t.Fatalf("last start = %s, want fix-review", last.Node)
	}
}

// TestFixLoopChangedFileSameMustFixAsks checks that a fix that changed a file, followed by the same must fix,
// asks the coordinator for the cause (b).
func TestFixLoopChangedFileSameMustFixAsks(t *testing.T) {
	e := newEnv(t, "auto")
	e.toFixLoopFirstFix("x.txt:1: change it")
	writeTo(t, filepath.Join(e.run.Worktree, "x.txt"), "row two\n")
	e.fixDone()
	e.tick()
	e.out("review", reviewFix("X.txt:1:  Change it"))
	e.tick()
	if len(e.co.stopInputs) != 1 {
		t.Fatalf("coordinator asked %d times, want 1", len(e.co.stopInputs))
	}
	if about := e.co.stopInputs[0].About; !strings.Contains(about, "(b) a must fix came back from the review before") {
		t.Fatalf("coordinator reason = %q, want the cause (b)", about)
	}
	if r := e.latest(); r.Status != store.RoundStopped || !strings.HasPrefix(r.StopReason, fixLoopReason) {
		t.Fatalf("round = %s %q, want stopped with the loop reason", r.Status, r.StopReason)
	}
}

// TestMustFixKeyIgnoresCaseAndSpaces checks the key of a must fix: the place, then the first 8 words.
func TestMustFixKeyIgnoresCaseAndSpaces(t *testing.T) {
	if mustFixKey("x.txt:1: Change   IT now") != mustFixKey("X.txt:1: change it now") {
		t.Fatal("the same must fix in another case or spacing has another key")
	}
	if mustFixKey("x.txt:1: change it now") == mustFixKey("x.txt:2: change it now") {
		t.Fatal("must fixes at other lines have the same key")
	}
	if mustFixKey("a:1: w1 w2 w3 w4 w5 w6 w7 w8 extra") != mustFixKey("a:1: w1 w2 w3 w4 w5 w6 w7 w8 other") {
		t.Fatal("words after the 8th count in the key")
	}
}

// TestMustFixItemsStopsAtLabelLines checks that a SUMMARY or STATUS line after the must fix does not join its item,
// and that a continuation line does join it.
func TestMustFixItemsStopsAtLabelLines(t *testing.T) {
	got := mustFixItems("- x.txt:1: change it\n  as the spec says\nSTATUS: done\n")
	if len(got) != 1 || got[0] != "x.txt:1: change it as the spec says" {
		t.Fatalf("items = %q, want one item without the STATUS line", got)
	}
}

// TestKeptByDecisionPassesReview checks that a law kept by a decision that exists passes the review, and the round
// goes on to the commit.
func TestKeptByDecisionPassesReview(t *testing.T) {
	e := newEnv(t, "auto")
	e.toReviewWithLaw()
	e.out("review", reviewSkills+"VERDICT: pass\n## Laws in the code\n- draft-keeps-row: none, kept by D1\n## Comments\n- none\nSTATUS: done\n")
	e.tick()
	if got := e.node("review"); got.Status != store.NodeDone || got.LastError != "" {
		t.Fatalf("review = %s, last error %q, want done", got.Status, got.LastError)
	}
	r := e.latest()
	if r.Node("commit-app") == nil {
		t.Fatal("no commit node after a passing review")
	}
	if r.Status == store.RoundStopped {
		t.Fatal("the round stopped after a passing review")
	}
}

// TestKeptByUnknownDecisionFailsTry checks that a kept-by id that SPEC.md does not have fails the review try.
func TestKeptByUnknownDecisionFailsTry(t *testing.T) {
	e := newEnv(t, "auto")
	e.toReviewWithLaw()
	reviewFailsWith(t, e, reviewSkills+"VERDICT: pass\n## Laws in the code\n- draft-keeps-row: none, kept by D9\n## Comments\n- none\nSTATUS: done\n",
		"laws in the code: draft-keeps-row names D9, and SPEC.md has no such decision")
}

// TestReportKeptByLine checks the line of ## What the proofs cover for a law kept by a decision.
func TestReportKeptByLine(t *testing.T) {
	e := newEnv(t, "auto")
	e.writeLaws(secLawsText)
	writeTo(t, e.run.OutPath(1, "review"), "VERDICT: pass\nCOMPARE: match\n## Laws in the code\n- draft-keeps-row: none, kept by D7\n- other-law: none\n## Comments\n- none\n")
	out := buildReport(e.run, store.Round{N: 1})
	for _, want := range []string{
		"  - draft-keeps-row (SEC): kept by D7, not by code\n",
		"  - other-law: none\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("report lacks %q", want)
		}
	}
}

// TestFollowupStartsRoundOneWhenNoRound checks that a run with no round and a waiting follow-up opens round 1 for
// that follow-up at explore, and that the questions task has the follow-up and the request.
func TestFollowupStartsRoundOneWhenNoRound(t *testing.T) {
	t.Run("pending follow-up starts round 1", func(t *testing.T) {
		e := newEnv(t, "auto")
		e.config("true")
		if _, err := store.AppendFollowup(e.run, store.Followup{Text: "also do Y", Start: "prove"}); err != nil {
			t.Fatal(err)
		}
		e.tick()
		r := e.latest()
		if r.N != 1 || r.Start != store.StepExplore {
			t.Fatalf("round 1 = %+v, want explore", r)
		}
		if r.Followup == nil || r.Followup.Text != "also do Y" {
			t.Fatalf("round 1 follow-up = %+v, want the waiting follow-up", r.Followup)
		}
		if got := e.logLines("round"); len(got) != 1 || got[0].Text != "round 1 starts at explore: the run had no round, so the follow-up starts it" {
			t.Fatalf("round log = %+v", got)
		}
		e.tick()
		if len(e.ag.starts) == 0 {
			t.Fatal("the questions agent did not start")
		}
		q := e.ag.starts[len(e.ag.starts)-1]
		if q.Node != "questions" || !strings.Contains(q.Task, "also do Y") || !strings.Contains(q.Task, e.run.RequestPath()) {
			t.Fatalf("questions task lacks the follow-up or the request:\n%s", q.Task)
		}
	})
	t.Run("no follow-up starts round 1 from the request", func(t *testing.T) {
		e := newEnv(t, "auto")
		e.config("true")
		e.tick()
		r := e.latest()
		if r.N != 1 || r.Followup != nil {
			t.Fatalf("round 1 = %+v, want no follow-up", r)
		}
		if got := e.logLines("round"); len(got) != 1 || got[0].Text != "round 1 starts at explore: the request starts round 1" {
			t.Fatalf("round log = %+v", got)
		}
	})
}
