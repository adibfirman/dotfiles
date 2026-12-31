package drive

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"forge/internal/store"
)

// TestUnchangedRepoIsNotTestedAgain checks that a repo with no change since its last passing run is not run again.
func TestUnchangedRepoIsNotTestedAgain(t *testing.T) {
	e := newEnv(t, "auto")
	count := filepath.Join(t.TempDir(), "count")
	e.config("echo run >> " + count)
	e.toReview()
	e.out("review", "SKILLS: technical, code-review\n## Risks\n- none\nVERDICT: fix\nCOMPARE: match\n## Must fix\n- x.txt: change it\nSTATUS: done\n")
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

// TestStillFailingWithNewOutputGetsAFix checks that tests that fail again with no tracked file changed, but with
// another failure, get one more fix: the fix can change files that git ignores, such as generated code.
func TestStillFailingWithNewOutputGetsAFix(t *testing.T) {
	e := newEnv(t, "auto")
	gen := filepath.Join(t.TempDir(), "generated")
	e.config("if test -f " + gen + "; then echo panic in the new code; else echo build failed; fi; exit 1")
	e.toReview()
	writeTo(t, gen, "regenerated\n")
	e.out("fix-tests", "SUMMARY: ran the generator\nSTATUS: done\n")
	e.tick()
	r := e.latest()
	if r.Status == store.RoundStopped {
		t.Fatalf("round stopped (%s), want one more fix for the new failure", r.StopReason)
	}
	if fix := r.Node("fix-tests"); fix == nil || fix.Status == store.NodeDone {
		t.Fatalf("fix-tests is not waiting or running again: %+v", fix)
	}
}

// TestOutputPrint checks that the print ignores times, addresses, and line order, and tells another failure apart.
func TestOutputPrint(t *testing.T) {
	dir := t.TempDir()
	a, b, c := filepath.Join(dir, "a.txt"), filepath.Join(dir, "b.txt"), filepath.Join(dir, "c.txt")
	writeTo(t, a, "--- FAIL: TestX (0.01s)\npanic at 0x103aada44\n")
	writeTo(t, b, "panic at 0x2201ff10\n--- FAIL: TestX (0.73s)\n")
	writeTo(t, c, "build failed\n")
	if outputPrint(a) != outputPrint(b) {
		t.Error("the same failure with other times, addresses, and order: want the same print")
	}
	if outputPrint(a) == outputPrint(c) {
		t.Error("another failure: want another print")
	}
	if outputPrint(filepath.Join(dir, "none.txt")) != "" {
		t.Error("a missing file: want an empty print")
	}
}
