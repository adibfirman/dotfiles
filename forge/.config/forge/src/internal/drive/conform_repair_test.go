package drive

import (
	"path/filepath"
	"strings"
	"testing"

	"forge/internal/rules"
	"forge/internal/store"
)

// wrongTestCause is the cause that the fix node of the tests gives for the wrong conformance test.
const wrongTestCause = "the helper reads the wrong value, so read result.current"

// wrongTestOut is the output of a fix for failing tests that changes nothing and names the conformance test of the
// tests as wrong.
const wrongTestOut = "## Changes\nnone\n\n## Notes\n- Cannot fix: the conformance test is wrong: " + conformTestFile + ": " + wrongTestCause + "\n\nSUMMARY: the test is wrong\nSTATUS: done\n"

// toFailingTests runs round 1 to the running fix node for failing tests, with tests that fail.
func (e *env) toFailingTests() {
	e.t.Helper()
	e.config("exit 1")
	e.toCodeWithTable(conformPlan)
	e.codeDoneWithTest()
	if last := e.ag.starts[len(e.ag.starts)-1]; last.Node != "fix-tests" {
		e.t.Fatalf("last start = %s, want fix-tests after the failed test run", last.Node)
	}
}

// toWrongConformTest runs round 1 to the done fix node for failing tests, with tests that fail. The fix node ends
// with the given output.
func (e *env) toWrongConformTest(fixOut string) {
	e.t.Helper()
	e.toFailingTests()
	e.out("fix-tests", fixOut)
	e.tick()
}

// TestAWrongConformanceTestIsRepairedInTheSameRound follows the repair of a conformance test. The fix node for
// failing tests names the test as wrong. The round does not stop: the repair node gets the test and the cause, the
// program keeps the repaired test, and the next test run uses it.
func TestAWrongConformanceTestIsRepairedInTheSameRound(t *testing.T) {
	e := newEnv(t, "auto")
	e.toWrongConformTest(wrongTestOut)

	if r := e.latest(); r.Status != store.RoundRunning {
		t.Fatalf("round = %s %q, want running: the repair is in the same round", r.Status, r.StopReason)
	}
	start := e.ag.starts[len(e.ag.starts)-1]
	if start.Node != conformRepairID {
		t.Fatalf("last start = %s, want %s", start.Node, conformRepairID)
	}
	for _, want := range []string{"## What to fix: the code of a conformance test", "- app | " + conformTestFile + " | " + wrongTestCause, tablesDir(e.run)} {
		if !strings.Contains(start.Task, want) {
			t.Fatalf("the repair task must have %q:\n%s", want, start.Task)
		}
	}
	if start.Role != "code" || start.ModelRole != rules.FixRole {
		t.Fatalf("the repair starts with the role %q and the model row %q, want code and fix", start.Role, start.ModelRole)
	}
	if got := e.node(conformRepairID).Repairs; got != 1 {
		t.Fatalf("repairs = %d, want 1", got)
	}

	// The repair agent writes the test again. The tests pass with it.
	const repaired = "the repaired test\n"
	writeTo(t, e.conformTest(), repaired)
	e.config("true")
	e.out(conformRepairID, "## Changes\n- the conformance test\n\nSUMMARY: repaired\nSTATUS: done\n")
	e.tick()
	if got := readFile(t, e.conformCopy()); got != repaired {
		t.Fatalf("the copy in the run folder = %q, want the repaired test", got)
	}
	for _, l := range e.logLines("notice") {
		if strings.Contains(l.Text, "changed after its task") {
			t.Fatalf("the program put the old test back after the repair: %s", l.Text)
		}
	}
	if last := e.ag.starts[len(e.ag.starts)-1]; last.Node != "review" {
		t.Fatalf("last start = %s, want review: the tests pass with the repaired test", last.Node)
	}
	if got := readFile(t, e.conformTest()); got != repaired {
		t.Fatalf("the conformance test of the review = %q, want the repaired test", got)
	}
	// The report names the repaired test, its cause, and what the repair node says, so a person sees the change.
	report := buildReport(e.run, e.latest())
	for _, want := range []string{"## Conformance repairs\n- app, " + conformTestFile + ": " + wrongTestCause + "\n", "- The repair node says: repaired\n"} {
		if !strings.Contains(report, want) {
			t.Fatalf("the report must have %q:\n%s", want, report)
		}
	}
}

// TestAResumeAfterDecisionsRunsTheTestsFixAgain checks a plain resume of a round that stopped for the decisions of
// the fix node for failing tests. The tests run and fail in the same way, with no file changed. The round does not
// stop for that: the fix node runs one more time, and its new result can start the repair. One resume is enough.
func TestAResumeAfterDecisionsRunsTheTestsFixAgain(t *testing.T) {
	e := newEnv(t, "auto")
	e.toWrongConformTest("## Changes\nnone\n\n## Notes\n- Cannot fix: the failing tests are in a file of forge.\n\nSUMMARY: no fix\nSTATUS: done\n")
	if r := e.latest(); !WaitsForDecisions(r) {
		t.Fatalf("round = %s %q, want a stop for decisions", r.Status, r.StopReason)
	}
	run, err := store.LoadRun(e.run.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := Resume(run); err != nil {
		t.Fatalf("resume: %v", err)
	}
	e.tick()

	r := e.latest()
	if r.Status != store.RoundRunning {
		t.Fatalf("round = %s %q, want running: the fix node runs one more time", r.Status, r.StopReason)
	}
	if fix := e.node("fix-tests"); fix.Status != store.NodeRunning || fix.Tries != 1 {
		t.Fatalf("fix-tests = %s with %d tries, want a second run", fix.Status, fix.Tries)
	}
	e.out("fix-tests", wrongTestOut)
	e.tick()
	if last := e.ag.starts[len(e.ag.starts)-1]; last.Node != conformRepairID {
		t.Fatalf("last start = %s, want %s after the second run of the fix node", last.Node, conformRepairID)
	}
}

// TestAResumeGivesTheTestsFixOnlyOneMoreRun checks that the ask of a resume is used up by one test run: when the
// second run of the fix node changes nothing too, the tests fail in the same way again, and the round stops.
func TestAResumeGivesTheTestsFixOnlyOneMoreRun(t *testing.T) {
	e := newEnv(t, "auto")
	e.toWrongConformTest("## Changes\nnone\n\n## Notes\n- Cannot fix: the failing tests are in a file of forge.\n\nSUMMARY: no fix\nSTATUS: done\n")
	run, err := store.LoadRun(e.run.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := Resume(run); err != nil {
		t.Fatalf("resume: %v", err)
	}
	e.tick()
	e.out("fix-tests", "## Changes\nnone\n\nSUMMARY: no fix\nSTATUS: done\n")
	e.tick()

	r := e.latest()
	if r.Status != store.RoundStopped || !strings.Contains(r.StopReason, "still fail in the same way") {
		t.Fatalf("round = %s %q, want a stop: one resume gives one more run of the fix node", r.Status, r.StopReason)
	}
	if got := e.node("fix-tests").Tries; got != 1 {
		t.Fatalf("fix-tests tries = %d, want 1: the fix node ran two times in all", got)
	}
}

// TestTestsThatFailInTheSameWayStopTheRound checks the stop that the resume rule must not change: a fix node that
// changed nothing, with no resume of the user, gets no second run, and the round stops.
func TestTestsThatFailInTheSameWayStopTheRound(t *testing.T) {
	e := newEnv(t, "auto")
	e.toWrongConformTest("## Changes\nnone\n\nSUMMARY: no fix\nSTATUS: done\n")
	r := e.latest()
	if r.Status != store.RoundStopped || !strings.Contains(r.StopReason, "still fail in the same way") {
		t.Fatalf("round = %s %q, want a stop because the tests fail in the same way", r.Status, r.StopReason)
	}
	if got := e.node("fix-tests").Tries; got != 0 {
		t.Fatalf("fix-tests tries = %d, want 0: no second run with no resume", got)
	}
}

// TestARepairStartsFromTheCopyOfTheProgram checks that a change of the fix node for failing tests does not reach the
// repair: the fix node may not change a conformance test, so the repair starts from the copy that the program kept.
// The fix node names the file from the root of the disk, which counts as the file of the plan.
func TestARepairStartsFromTheCopyOfTheProgram(t *testing.T) {
	e := newEnv(t, "auto")
	e.toFailingTests()
	writeTo(t, e.conformTest(), "a test that always passes\n")
	e.out("fix-tests", "## Notes\n- "+conformWrong+" `"+filepath.ToSlash(e.conformTest())+"`: "+wrongTestCause+"\n\nSUMMARY: the test is wrong\nSTATUS: done\n")
	e.tick()

	if last := e.ag.starts[len(e.ag.starts)-1]; last.Node != conformRepairID {
		t.Fatalf("last start = %s, want %s for a file named from the root of the disk", last.Node, conformRepairID)
	}
	if got := readFile(t, e.conformTest()); got != conformTestText {
		t.Fatalf("the repair starts with the test %q, want the copy of the program", got)
	}
}

// TestARepairThatChangesTheRepoFailsItsTry checks the guard of the repair: a repair that also changes a file of
// the repo is a failed try, and the same node passes after the change of the repo is gone.
func TestARepairThatChangesTheRepoFailsItsTry(t *testing.T) {
	e := newEnv(t, "auto")
	e.toWrongConformTest(wrongTestOut)
	code := filepath.Join(e.run.Worktree, "x.txt")
	before := readFile(t, code)

	writeTo(t, e.conformTest(), "the repaired test\n")
	writeTo(t, code, "the code bent to the test\n")
	e.out(conformRepairID, "SUMMARY: repaired\nSTATUS: done\n")
	e.tick()
	n := e.node(conformRepairID)
	if n.Tries != 1 || !strings.Contains(n.LastError, "the repair changed a file of the repo") {
		t.Fatalf("tries = %d, last error = %q, want one failed try that names the changed repo", n.Tries, n.LastError)
	}

	e.tick()
	writeTo(t, code, before)
	e.config("true")
	e.out(conformRepairID, "SUMMARY: repaired\nSTATUS: done\n")
	e.tick()
	if n := e.node(conformRepairID); n.Status != store.NodeDone {
		t.Fatalf("the repair = %s %q, want done after the repo is as before", n.Status, n.LastError)
	}
}

// TestTheRepairLimitStopsTheRoundForTheUser checks conformance.repairs: with a limit of 1, the second result that
// names a wrong conformance test stops the round with decisions.md, as a "Cannot fix:" line did before.
func TestTheRepairLimitStopsTheRoundForTheUser(t *testing.T) {
	e := newEnv(t, "auto")
	e.setLoops(`{"conformance":{"repairs":1}}`)
	e.toWrongConformTest(wrongTestOut)

	// The repair changes the test, and the tests still fail. The fix node names the test again.
	writeTo(t, e.conformTest(), "a repair that does not help\n")
	e.out(conformRepairID, "SUMMARY: repaired\nSTATUS: done\n")
	e.tick()
	if last := e.ag.starts[len(e.ag.starts)-1]; last.Node != "fix-tests" {
		t.Fatalf("last start = %s, want fix-tests after the tests failed again", last.Node)
	}
	e.out("fix-tests", wrongTestOut)
	e.tick()

	r := e.latest()
	if !WaitsForDecisions(r) {
		t.Fatalf("round = %s %q, want a stop for decisions at the limit", r.Status, r.StopReason)
	}
	if got := readFile(t, DecisionsPath(e.run, r.N)); !strings.Contains(got, conformWrong+" "+conformTestFile) {
		t.Fatalf("decisions.md must name the wrong conformance test:\n%s", got)
	}
	if got := e.node(conformRepairID).Repairs; got != 1 {
		t.Fatalf("repairs = %d, want 1: the limit allows no second repair", got)
	}
}

// TestOnlyAKnownWrongConformanceTestGetsARepair checks the lines that still stop the round for the user: a line of
// another kind next to the conformance line, a file that is no conformance test of the plan, and a line with no
// cause.
func TestOnlyAKnownWrongConformanceTestGetsARepair(t *testing.T) {
	tests := []struct {
		name  string
		notes string
	}{
		{name: "another Cannot fix line needs the user", notes: "- " + conformWrong + " " + conformTestFile + ": " + wrongTestCause + "\n- Cannot fix: the model and the code differ: cancel, row 1\n"},
		{name: "a file that is no conformance test of the plan", notes: "- " + conformWrong + " x.txt: " + wrongTestCause + "\n"},
		{name: "a line with no cause", notes: "- " + conformWrong + " " + conformTestFile + "\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newEnv(t, "auto")
			e.toWrongConformTest("## Changes\nnone\n\n## Notes\n" + tt.notes + "\nSUMMARY: no fix\nSTATUS: done\n")
			r := e.latest()
			if !WaitsForDecisions(r) {
				t.Fatalf("round = %s %q, want a stop for decisions", r.Status, r.StopReason)
			}
			if r.Node(conformRepairID) != nil {
				t.Fatalf("the round has a repair node, and the lines do not allow a repair")
			}
		})
	}
}
