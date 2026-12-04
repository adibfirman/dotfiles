package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestConformCommand checks forge conform from the command line. A run with no round is refused. A run with no
// conformance test says so. With a conformance test, the command prints the result of the repo, it ends with exit
// code 1 when the repo fails, and it leaves no conformance test in the worktree.
func TestConformCommand(t *testing.T) {
	e, _, run := chatSetup(t)
	if code, _, errOut := runCmd(e, "conform", "--run", run.Dir); code != 1 || !strings.Contains(errOut, "the run has no round") {
		t.Fatalf("conform with no round: exit %d, %q", code, errOut)
	}
	waitingRound(t, run)
	if code, out, errOut := runCmd(e, "conform", "--run", run.Dir); code != 0 || !strings.Contains(out, "the run has no conformance test") {
		t.Fatalf("conform with no conformance test: exit %d, %q, %q", code, out, errOut)
	}

	// The run gets a plan with one conformance test, the table of its def, and the copy of the test.
	repo := run.Repos[0]
	const test = "checks/cancel_forgeconf_test.txt"
	writeFile(t, run.PlanPath(1), "## Tasks\n### T1: Add the row\nRepo: "+repo.Name+"\nFiles: x.txt, "+test+"\nSteps:\n1. Write x.txt\nTests: R1\n\n## Conformance\n- cancel | "+repo.Name+" | "+test+"\n")
	writeFile(t, filepath.Join(run.LawsDir(), "tables", "cancel.json"), "{}\n")
	writeFile(t, filepath.Join(run.Dir, "conform", "tests", repo.Name, filepath.FromSlash(test)), "the test\n")
	config := filepath.Join(run.Main, ".forge", "config.json")

	writeFile(t, config, `{"test":{"command":"test -f `+test+` && echo the row is wrong && false"}}`)
	code, out, errOut := runCmd(e, "conform", "--run", run.Dir)
	if code != 1 || !strings.Contains(out, repo.Name+": failed") || !strings.Contains(out, "the row is wrong") || !strings.Contains(errOut, "1 of 1 repos did not pass") {
		t.Fatalf("conform with a failing test: exit %d\nstdout: %s\nstderr: %s", code, out, errOut)
	}
	if exists(filepath.Join(repo.Worktree, "checks")) {
		t.Fatalf("the conformance test is still in the worktree after forge conform")
	}

	writeFile(t, config, `{"test":{"command":"test -f `+test+`"}}`)
	code, out, errOut = runCmd(e, "conform", "--run", run.Dir)
	if code != 0 || !strings.Contains(out, repo.Name+": passed: 1 conformance test files") {
		t.Fatalf("conform with a passing test: exit %d\nstdout: %s\nstderr: %s", code, out, errOut)
	}
}

// TestRemoveDeletesTheConformanceTestOfAWorktreeThatStays checks forge remove on a run in the main checkout. The
// checkout stays, and the run folder goes away, so the conformance test of the run must leave the checkout too.
func TestRemoveDeletesTheConformanceTestOfAWorktreeThatStays(t *testing.T) {
	e, _, run := chatSetup(t)
	waitingRound(t, run)
	repo := run.Repos[0]
	const test = "checks/cancel_forgeconf_test.txt"
	writeFile(t, run.PlanPath(1), "## Tasks\n### T1: Add the row\nRepo: "+repo.Name+"\nFiles: x.txt, "+test+"\nSteps:\n1. Write x.txt\nTests: R1\n\n## Conformance\n- cancel | "+repo.Name+" | "+test+"\n")
	writeFile(t, filepath.Join(run.LawsDir(), "tables", "cancel.json"), "{}\n")
	// A stopped code agent left the test in the checkout. Git ignores it, as on a real machine.
	writeFile(t, filepath.Join(repo.Worktree, ".git", "info", "exclude"), "*forgeconf*\n.forge/\n")
	writeFile(t, filepath.Join(repo.Worktree, filepath.FromSlash(test)), "the test\n")

	if code, _, errOut := runCmd(e, "remove", "--run", run.Dir, "--yes"); code != 0 {
		t.Fatalf("remove: exit %d, %q", code, errOut)
	}
	if !exists(repo.Worktree) {
		t.Fatalf("the main checkout is gone")
	}
	if exists(filepath.Join(repo.Worktree, "checks")) {
		t.Fatalf("the conformance test is still in the checkout after forge remove")
	}
}
