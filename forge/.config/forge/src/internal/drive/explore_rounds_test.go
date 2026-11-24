package drive

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"forge/internal/store"
)

// TestMoreFactsSaveLostThenJudgedAgain checks a crash between the decision and the save. The round.json of the
// decision is lost, so the output is judged again after the restart. The fact round 2 node is added exactly one
// time, and explore runs again with the text of the last fact round.
func TestMoreFactsSaveLostThenJudgedAgain(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExploreWith(questionsTwoFacts)
	e.factDone(1, 1)
	e.factDone(1, 2)
	e.tick()
	writeTo(t, e.run.QuestionsPath(2), "Q3 [fact]: which test covers the row?\n")
	saved := readFile(t, e.run.RoundPath(1))
	e.out("explore", "SUMMARY: more facts needed\nMORE: facts\nSTATUS: done\n")
	e.tick()
	writeTo(t, e.run.RoundPath(1), saved)
	e.tick()
	count := 0
	for _, n := range e.latest().Nodes {
		if n.ID == "fact-r2-q3" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("fact-r2-q3 nodes = %d, want 1 after the judge ran again", count)
	}
	e.factDone(2, 3)
	e.tick()
	last := e.lastStart("explore")
	if !strings.Contains(last.Task, "This is the last fact round. Write the spec now.") {
		t.Fatalf("explore task lacks the last-round text:\n%s", last.Task)
	}
}

// TestMoreFactsCloseErrorDoesNotFailTry checks that a terminal that does not close is logged, and that the
// MORE: facts decision still adds the fact round 2 node and waits for it.
func TestMoreFactsCloseErrorDoesNotFailTry(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExploreWith(questionsTwoFacts)
	e.factDone(1, 1)
	e.factDone(1, 2)
	e.tick()
	writeTo(t, e.run.QuestionsPath(2), "Q3 [fact]: which test covers the row?\n")
	e.ag.closeErr = errors.New("terminal already gone")
	e.out("explore", "SUMMARY: more facts needed\nMORE: facts\nSTATUS: done\n")
	e.tick()
	if got := e.node("explore").LastError; got != "" {
		t.Fatalf("explore last error = %q, want none after a failed close", got)
	}
	if got := e.node("explore").Status; got != store.NodeWaiting {
		t.Fatalf("explore status = %s, want waiting for fact round 2", got)
	}
	if got := e.node("fact-r2-q3").Status; got != store.NodeRunning {
		t.Fatalf("fact-r2-q3 status = %s, want running", got)
	}
	logged := false
	for _, l := range e.logLines("notice") {
		if strings.Contains(l.Text, "the terminal did not close before fact round 2") {
			logged = true
		}
	}
	if !logged {
		t.Fatal("the failed close is not in the log")
	}
}

// TestMoreFactsRerunCarriesNoErrorOrHint checks that the run of explore after MORE: facts gets no earlier error,
// no hint, and no earlier tries, even when an earlier try of explore failed.
func TestMoreFactsRerunCarriesNoErrorOrHint(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExploreWith(questionsTwoFacts)
	e.factDone(1, 1)
	e.factDone(1, 2)
	e.tick()
	e.out("explore", "STATUS: done\n")
	e.tick()
	e.tick()
	if got := e.lastStart("explore").Task; !strings.Contains(got, "default hint") {
		t.Fatalf("the failed try did not give the retry hint, so the test checks nothing:\n%s", got)
	}
	writeTo(t, e.run.QuestionsPath(2), "Q3 [fact]: which test covers the row?\n")
	e.out("explore", "MORE: facts\nSTATUS: done\n")
	e.tick()
	if got := e.node("explore"); got.LastError != "" || got.Hint != "" {
		t.Fatalf("explore keeps error %q and hint %q after MORE: facts", got.LastError, got.Hint)
	}
	e.factDone(2, 3)
	e.tick()
	last := e.lastStart("explore").Task
	for _, bad := range []string{"## Earlier tries", "The last error", "default hint"} {
		if strings.Contains(last, bad) {
			t.Fatalf("the re-run of explore has %q:\n%s", bad, last)
		}
	}
}

// TestSetAsideRunsOncePerRound checks that a second start of the questions node in the same round moves nothing.
// The files that the round wrote after the first move stay in explore/.
func TestSetAsideRunsOncePerRound(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExploreWith(questionsNoFacts)
	if err := setAsideExplore(e.run, 2); err != nil {
		t.Fatal(err)
	}
	writeTo(t, e.run.QuestionsPath(1), "Q1 [choice]: the round 2 question?\n")
	if err := setAsideExplore(e.run, 2); err != nil {
		t.Fatal(err)
	}
	if !fileExists(e.run.QuestionsPath(1)) {
		t.Fatal("the second start moved the questions file that round 2 wrote")
	}
	if got := readFile(t, filepath.Join(e.run.ExploreDir(), "round-1", "questions-r1.md")); strings.Contains(got, "round 2") {
		t.Fatalf("round-1 holds the new questions:\n%s", got)
	}
}

// TestSetAsideSkipsRoundWithoutQuestions checks that the earlier questions go to the round of the newest earlier
// round that had a questions node, and not to a round that started at EXECUTE.
func TestSetAsideSkipsRoundWithoutQuestions(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExploreWith(questionsNoFacts)
	if err := store.SaveRound(e.run, store.Round{
		N: 2, Start: store.StepExecute, Step: store.StepExecute, Status: store.RoundRunning,
		Nodes: []store.Node{{ID: "code-followup", Kind: store.KindCode}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := setAsideExplore(e.run, 3); err != nil {
		t.Fatal(err)
	}
	if !fileExists(filepath.Join(e.run.ExploreDir(), "round-1", "questions-r1.md")) {
		t.Fatal("the questions of round 1 are not in explore/round-1")
	}
	if fileExists(filepath.Join(e.run.ExploreDir(), "round-2")) {
		t.Fatal("a round that started at EXECUTE got a set-aside folder")
	}
}

// TestTestsOutFenceLongerThanOutputBackticks checks that a test output with a ``` line is in a longer fence,
// so that the line does not close the fence in out/tests.md.
func TestTestsOutFenceLongerThanOutputBackticks(t *testing.T) {
	e := newEnv(t, "auto")
	writeTo(t, e.run.TestsPath(1, "app"), "before\n```\ninside\n```\nafter\n")
	recs := map[string]testRecord{"app": {Ran: true, OK: true, Command: "make test"}}
	if err := writeTestsOut(e.run, 1, []string{"app"}, recs); err != nil {
		t.Fatal(err)
	}
	got := readFile(t, e.run.TestsOutPath(1))
	if !strings.Contains(got, "\n````text\nbefore\n```\ninside\n```\nafter\n````\n") {
		t.Fatalf("tests.md does not wrap the output in a 4 backtick fence:\n%s", got)
	}
}
