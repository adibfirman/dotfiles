package drive

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"forge/internal/store"
)

// configWithCheck writes .forge/config.json with a test command and a check command.
func (e *env) configWithCheck(test, check string) {
	writeTo(e.t, filepath.Join(e.run.Main, ".forge", "config.json"), fmt.Sprintf(`{"test":{"command":%q},"check":{"command":%q}}`, test, check))
}

// TestCheckFailureStartsFix checks that a check error in a changed file fails the run and starts fix-tests.
func TestCheckFailureStartsFix(t *testing.T) {
	e := newEnv(t, "auto")
	e.configWithCheck("true", "echo x.txt:1: bad line; exit 1")
	e.toReview()
	if last := e.ag.starts[len(e.ag.starts)-1]; last.Node != "fix-tests" {
		t.Fatalf("last start = %s, want fix-tests", last.Node)
	}
	recs, err := readTests(e.run, 1)
	if err != nil {
		t.Fatal(err)
	}
	for name, rec := range recs {
		if !rec.CheckRan || rec.CheckOK {
			t.Errorf("%s: check ran %v ok %v, want a failed check", name, rec.CheckRan, rec.CheckOK)
		}
	}
}

// TestCheckOldErrorsPass checks that a check error only in a file that the round did not change counts as passed.
func TestCheckOldErrorsPass(t *testing.T) {
	e := newEnv(t, "auto")
	e.configWithCheck("true", "echo old.txt:1: bad line; exit 1")
	e.toReview()
	if last := e.ag.starts[len(e.ag.starts)-1]; last.Node != "review" {
		t.Fatalf("last start = %s, want review", last.Node)
	}
}

// TestUnchangedRepoIsNotTestedAgain checks that a repo with no change since its last passing run is not run again.
func TestUnchangedRepoIsNotTestedAgain(t *testing.T) {
	e := newEnv(t, "auto")
	count := filepath.Join(t.TempDir(), "count")
	e.config("echo run >> " + count)
	e.toReview()
	e.out("review", "SKILLS: technical, code-review\nVERDICT: fix\nCOMPARE: match\n## Must fix\n- x.txt: change it\nSTATUS: done\n")
	e.tick()
	e.out("fix-review", "SUMMARY: nothing changed\nSTATUS: done\n")
	e.tick()
	data, err := os.ReadFile(count)
	if err != nil {
		t.Fatal(err)
	}
	if runs := strings.Count(string(data), "run"); runs != 1 {
		t.Fatalf("test runs = %d, want 1", runs)
	}
}

// TestMissingTestCommandStops checks that a test command whose program cannot start stops the round, with no fix.
func TestMissingTestCommandStops(t *testing.T) {
	e := newEnv(t, "auto")
	e.config("no-such-program-forge-xyz")
	e.toReview()
	r := e.latest()
	if r.Status != store.RoundStopped || !strings.Contains(r.StopReason, "could not start") {
		t.Fatalf("status %q, reason %q", r.Status, r.StopReason)
	}
	for _, s := range e.ag.starts {
		if s.Node == "fix-tests" {
			t.Fatal("a fix-tests node started for a command that could not start")
		}
	}
}

// TestStillFailingWithNoChangeStops checks that tests that fail again with no change since the last failed run stop
// the round instead of starting another fix.
func TestStillFailingWithNoChangeStops(t *testing.T) {
	e := newEnv(t, "auto")
	e.config("echo boom; exit 1")
	e.toReview()
	e.out("fix-tests", "SUMMARY: nothing to change\nSTATUS: done\n")
	e.tick()
	r := e.latest()
	if r.Status != store.RoundStopped || !strings.Contains(r.StopReason, "still fail") {
		t.Fatalf("status %q, reason %q", r.Status, r.StopReason)
	}
}

// TestPassingRunWithMissingTextPasses checks that a passing test run whose output says "command not found" is a pass.
func TestPassingRunWithMissingTextPasses(t *testing.T) {
	e := newEnv(t, "auto")
	e.config("echo 'docs: command not found is a shell message'")
	e.toReview()
	if r := e.latest(); r.Status != store.RoundRunning {
		t.Fatalf("round = %s (%s), want running", r.Status, r.StopReason)
	}
	if last := e.ag.starts[len(e.ag.starts)-1]; last.Node != "review" {
		t.Fatalf("last start = %s, want review", last.Node)
	}
}

// countRuns returns how many times the test command wrote "run" to the count file.
func countRuns(t *testing.T, path string) int {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Count(string(data), "run")
}

// TestCheckRunsFirstAfterACheckOnlyFailure checks that after a run that failed only on the check, the check runs
// first, and the tests do not run while it still fails.
func TestCheckRunsFirstAfterACheckOnlyFailure(t *testing.T) {
	e := newEnv(t, "auto")
	count := filepath.Join(t.TempDir(), "count")
	e.configWithCheck("echo run >> "+count, "echo x.txt:1: bad line; exit 1")
	e.toReview()
	writeTo(t, filepath.Join(e.run.Worktree, "x.txt"), "changed by the fix\n")
	e.out("fix-tests", "SUMMARY: changed x.txt\nSTATUS: done\n")
	e.tick()
	if runs := countRuns(t, count); runs != 1 {
		t.Fatalf("test runs = %d, want 1: the tests wait while the check fails", runs)
	}
	recs, err := readTests(e.run, 1)
	if err != nil {
		t.Fatal(err)
	}
	for name, rec := range recs {
		if rec.Ran || !strings.Contains(rec.Reason, "the check failed first") {
			t.Errorf("%s: ran %v, reason %q, want tests that did not run", name, rec.Ran, rec.Reason)
		}
	}
}

// TestTestsRunWhenTheFirstCheckPasses checks that the tests run after the check that runs first passes.
func TestTestsRunWhenTheFirstCheckPasses(t *testing.T) {
	e := newEnv(t, "auto")
	count := filepath.Join(t.TempDir(), "count")
	e.configWithCheck("echo run >> "+count, "grep -q fixed x.txt || { echo x.txt:1: bad line; exit 1; }")
	e.toReview()
	writeTo(t, filepath.Join(e.run.Worktree, "x.txt"), "fixed\n")
	e.out("fix-tests", "SUMMARY: fixed x.txt\nSTATUS: done\n")
	e.tick()
	if runs := countRuns(t, count); runs != 2 {
		t.Fatalf("test runs = %d, want 2", runs)
	}
}
