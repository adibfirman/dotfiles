package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"forge/internal/hc"
	"forge/internal/store"
)

// removeEnv returns an Env whose herdr call always fails, so a worktree delete goes through git.
func removeEnv(t *testing.T) (Env, *recHC, string) {
	t.Helper()
	repo := newRepo(t)
	e, h := testEnv(t, repo, nil)
	e.Herdr = func(string, ...string) (string, error) { return "", errors.New("no herdr in tests") }
	return e, h, repo
}

// linkWorktree makes a real git worktree on branch fix/x and points run.json of the run at it.
func linkWorktree(t *testing.T, dir, repo string) string {
	t.Helper()
	parent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	wt := filepath.Join(parent, "wt")
	gitIn(t, repo, "worktree", "add", "-b", "fix/x", wt)
	pointRunAt(t, dir, wt, "fix/x")
	return wt
}

// pointRunAt rewrites run.json so that the first repo of the run uses the worktree.
func pointRunAt(t *testing.T, dir, wt, branch string) {
	t.Helper()
	run := loadRunFile(t, dir)
	run.Worktree = wt
	run.Branch = branch
	run.Repos[0].Worktree = wt
	run.Repos[0].Branch = branch
	if err := store.SaveRun(run); err != nil {
		t.Fatal(err)
	}
}

// pathExists reports whether the path exists.
func pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// worktreeListed reports whether git lists the worktree path for the repo.
func worktreeListed(t *testing.T, repo, wt string) bool {
	t.Helper()
	return strings.Contains(gitIn(t, repo, "worktree", "list", "--porcelain"), "worktree "+wt+"\n")
}

// TestRemoveYesDeletesCleanWorktreeAndKeepsBranch checks R31 R32 R33 R34 and the law folder-after-worktrees.
func TestRemoveYesDeletesCleanWorktreeAndKeepsBranch(t *testing.T) {
	e, _, repo := removeEnv(t)
	dir := startNoDrive(t, e, "# Clean\n")
	wt := linkWorktree(t, dir, repo)
	code, out, errOut := runCmd(e, "remove", "--run", dir, "--yes")
	if code != 0 {
		t.Fatalf("remove exit %d: %s", code, errOut)
	}
	if pathExists(wt) {
		t.Fatalf("worktree folder still exists")
	}
	if worktreeListed(t, repo, wt) {
		t.Fatalf("git still lists the worktree")
	}
	if !branchExists(repo, "fix/x") {
		t.Fatalf("branch fix/x was deleted")
	}
	if pathExists(dir) {
		t.Fatalf("run folder still exists")
	}
	if !pathExists(repo) {
		t.Fatalf("main checkout is gone")
	}
	if !strings.Contains(out, "deleted worktree "+wt) {
		t.Fatalf("stdout does not name the deleted worktree: %q", out)
	}
}

// TestRemovePlanPrintsJSONAndDeletesNothing checks that --plan counts an untracked file and changes nothing.
func TestRemovePlanPrintsJSONAndDeletesNothing(t *testing.T) {
	e, _, repo := removeEnv(t)
	dir := startNoDrive(t, e, "# Plan\n")
	wt := linkWorktree(t, dir, repo)
	writeFile(t, filepath.Join(wt, "new.txt"), "x\n")
	code, out, errOut := runCmd(e, "remove", "--run", dir, "--plan")
	if code != 0 {
		t.Fatalf("plan exit %d: %s", code, errOut)
	}
	var plan struct {
		Delete []struct {
			Path    string `json:"path"`
			Changes int    `json:"changes"`
		} `json:"delete"`
	}
	if err := json.Unmarshal([]byte(out), &plan); err != nil {
		t.Fatalf("plan is not JSON: %v\n%s", err, out)
	}
	if len(plan.Delete) != 1 || plan.Delete[0].Path != wt || plan.Delete[0].Changes != 1 {
		t.Fatalf("plan delete = %+v, want one entry for %s with 1 change", plan.Delete, wt)
	}
	if !pathExists(wt) || !pathExists(dir) {
		t.Fatalf("--plan deleted something")
	}
}

// TestRemovePromptAnswers checks R44 R45 R46 on a terminal.
func TestRemovePromptAnswers(t *testing.T) {
	for _, answer := range []string{"n\n", "\n", "maybe\n"} {
		e, _, repo := removeEnv(t)
		dir := startNoDrive(t, e, "# Prompt\n")
		wt := linkWorktree(t, dir, repo)
		e.IsTerminal = func() bool { return true }
		e.Stdin = strings.NewReader(answer)
		code, out, _ := runCmd(e, "remove", "--run", dir)
		if code != 1 || !strings.Contains(out, "kept run "+loadRunFile(t, dir).ID) {
			t.Fatalf("answer %q: exit %d, stdout %q", answer, code, out)
		}
		if !pathExists(wt) || !pathExists(dir) {
			t.Fatalf("answer %q deleted something", answer)
		}
	}
	for _, answer := range []string{"Y\n", "YES\n"} {
		e, _, repo := removeEnv(t)
		dir := startNoDrive(t, e, "# Prompt\n")
		wt := linkWorktree(t, dir, repo)
		e.IsTerminal = func() bool { return true }
		e.Stdin = strings.NewReader(answer)
		code, _, errOut := runCmd(e, "remove", "--run", dir)
		if code != 0 {
			t.Fatalf("answer %q: exit %d: %s", answer, code, errOut)
		}
		if pathExists(wt) || pathExists(dir) {
			t.Fatalf("answer %q did not remove", answer)
		}
	}
}

// TestRemovePromptShowsThePlan checks R44.
func TestRemovePromptShowsThePlan(t *testing.T) {
	e, _, repo := removeEnv(t)
	dir := startNoDrive(t, e, "# Show\n")
	wt := linkWorktree(t, dir, repo)
	e.IsTerminal = func() bool { return true }
	e.Stdin = strings.NewReader("n\n")
	_, out, _ := runCmd(e, "remove", "--run", dir)
	id := loadRunFile(t, dir).ID
	for _, want := range []string{id, "live agents", wt, dir, "Remove? [y/N]"} {
		if !strings.Contains(out, want) {
			t.Fatalf("stdout misses %q:\n%s", want, out)
		}
	}
}

// TestRemoveNeedsYesWithoutTerminal checks R49.
func TestRemoveNeedsYesWithoutTerminal(t *testing.T) {
	e, _, repo := removeEnv(t)
	dir := startNoDrive(t, e, "# No tty\n")
	wt := linkWorktree(t, dir, repo)
	code, _, errOut := runCmd(e, "remove", "--run", dir)
	if code == 0 || !strings.Contains(errOut, "--yes") {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	if !pathExists(wt) || !pathExists(dir) {
		t.Fatalf("something was deleted")
	}
}

// TestRemoveDirtyWorktree checks R47 R50 R51.
func TestRemoveDirtyWorktree(t *testing.T) {
	t.Run("yes keeps it", func(t *testing.T) {
		e, _, repo := removeEnv(t)
		dir := startNoDrive(t, e, "# Dirty\n")
		wt := linkWorktree(t, dir, repo)
		writeFile(t, filepath.Join(wt, "new.txt"), "x\n")
		code, out, errOut := runCmd(e, "remove", "--run", dir, "--yes")
		if code != 0 {
			t.Fatalf("exit %d: %s", code, errOut)
		}
		if !pathExists(filepath.Join(wt, "new.txt")) {
			t.Fatalf("dirty worktree was deleted")
		}
		if !strings.Contains(out, "keep worktree "+wt) || !strings.Contains(out, "uncommitted changes") {
			t.Fatalf("stdout does not name the kept worktree: %q", out)
		}
	})
	t.Run("yes force deletes it", func(t *testing.T) {
		e, _, repo := removeEnv(t)
		dir := startNoDrive(t, e, "# Dirty\n")
		wt := linkWorktree(t, dir, repo)
		writeFile(t, filepath.Join(wt, "new.txt"), "x\n")
		if code, _, errOut := runCmd(e, "remove", "--run", dir, "--yes", "--force"); code != 0 {
			t.Fatalf("exit %d: %s", code, errOut)
		}
		if pathExists(wt) || worktreeListed(t, repo, wt) {
			t.Fatalf("dirty worktree stayed with --force")
		}
	})
	t.Run("answer y deletes it", func(t *testing.T) {
		e, _, repo := removeEnv(t)
		dir := startNoDrive(t, e, "# Dirty\n")
		wt := linkWorktree(t, dir, repo)
		writeFile(t, filepath.Join(wt, "new.txt"), "x\n")
		e.IsTerminal = func() bool { return true }
		e.Stdin = strings.NewReader("y\n")
		if code, _, errOut := runCmd(e, "remove", "--run", dir); code != 0 {
			t.Fatalf("exit %d: %s", code, errOut)
		}
		if pathExists(wt) {
			t.Fatalf("dirty worktree stayed after y")
		}
	})
}

// TestRemoveKeepsMainCheckout checks R36 R37 and the law own-worktrees-only.
func TestRemoveKeepsMainCheckout(t *testing.T) {
	e, _, repo := removeEnv(t)
	dir := startNoDrive(t, e, "# Here\n")
	code, out, errOut := runCmd(e, "remove", "--run", dir, "--yes")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if !pathExists(filepath.Join(repo, "README.md")) {
		t.Fatalf("main checkout was touched")
	}
	if !strings.Contains(out, "keep worktree "+repo+": "+keepNotMade) {
		t.Fatalf("stdout does not keep the checkout: %q", out)
	}
	if strings.Contains(out, "deleted worktree") {
		t.Fatalf("stdout reports a delete: %q", out)
	}
}

// TestRemoveKeepsWorktreeOfAnotherRun checks R38.
func TestRemoveKeepsWorktreeOfAnotherRun(t *testing.T) {
	e, _, repo := removeEnv(t)
	first := startNoDrive(t, e, "# First run\n")
	second := startNoDrive(t, e, "# Second run\n")
	if first == second {
		t.Fatalf("two runs share the folder %s", first)
	}
	wt := linkWorktree(t, first, repo)
	pointRunAt(t, second, wt, "fix/x")
	code, out, errOut := runCmd(e, "remove", "--run", first, "--yes")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if !pathExists(wt) {
		t.Fatalf("worktree of another run was deleted")
	}
	if !strings.Contains(out, "another run uses it") {
		t.Fatalf("stdout does not give the reason: %q", out)
	}
}

// TestRemoveKillsRunTerminalsAndKeepsBusyWorktree checks R27 R28 R39.
func TestRemoveKillsRunTerminalsAndKeepsBusyWorktree(t *testing.T) {
	e, h, repo := removeEnv(t)
	dir := startNoDrive(t, e, "# Busy\n")
	wt := linkWorktree(t, dir, repo)
	id := loadRunFile(t, dir).ID
	h.terms = []hc.Terminal{
		{Address: "t1", State: "live", Labels: map[string]string{"forge": id + "/1/plan"}},
		{Address: "t2", State: "live", Labels: map[string]string{"forge.spaces": dir}},
		{Address: "t3", State: "live", Cwd: filepath.Join(wt, "sub"), Labels: map[string]string{}},
	}
	code, out, errOut := runCmd(e, "remove", "--run", dir, "--yes")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if strings.Join(h.killed, ",") != "t1,t2" {
		t.Fatalf("killed = %v, want t1 and t2 only", h.killed)
	}
	if !pathExists(wt) {
		t.Fatalf("worktree with a user pane was deleted")
	}
	if !strings.Contains(out, "keep worktree "+wt+": "+keepOtherPane) {
		t.Fatalf("stdout does not name the kept worktree: %q", out)
	}
}

// TestRemoveKeepsWorktreeThatChangedAfterThePlan checks R40.
func TestRemoveKeepsWorktreeThatChangedAfterThePlan(t *testing.T) {
	e, h, repo := removeEnv(t)
	dir := startNoDrive(t, e, "# Late\n")
	wt := linkWorktree(t, dir, repo)
	h.onTerms = func(call int) {
		if call == 2 {
			writeFile(t, filepath.Join(wt, "late.txt"), "x\n")
		}
	}
	code, out, errOut := runCmd(e, "remove", "--run", dir, "--yes")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if !pathExists(filepath.Join(wt, "late.txt")) {
		t.Fatalf("worktree with a late change was deleted")
	}
	if !strings.Contains(out, "keep worktree "+wt) {
		t.Fatalf("stdout does not name the kept worktree: %q", out)
	}
}

// TestRemoveFailureKeepsRunFolderAndSecondRemoveFinishes checks R41 R42 and the law folder-after-worktrees.
func TestRemoveFailureKeepsRunFolderAndSecondRemoveFinishes(t *testing.T) {
	e, _, repo := removeEnv(t)
	dir := startNoDrive(t, e, "# Locked\n")
	wt := linkWorktree(t, dir, repo)
	gitIn(t, repo, "worktree", "lock", wt)
	code, _, errOut := runCmd(e, "remove", "--run", dir, "--yes")
	if code != 1 || !strings.Contains(errOut, wt) {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	if !pathExists(dir) || !pathExists(wt) {
		t.Fatalf("a failed remove deleted the run folder or the worktree")
	}
	gitIn(t, repo, "worktree", "unlock", wt)
	if code, _, errOut := runCmd(e, "remove", "--run", dir, "--yes"); code != 0 {
		t.Fatalf("second remove exit %d: %s", code, errOut)
	}
	if pathExists(dir) || pathExists(wt) {
		t.Fatalf("second remove did not finish")
	}
}

// TestHelpSaysBranchesStayAndWorktreesGo checks R53.
func TestHelpSaysBranchesStayAndWorktreesGo(t *testing.T) {
	e, _, _ := removeEnv(t)
	code, out, errOut := runCmd(e, "help")
	if code != 0 {
		t.Fatalf("help exit %d: %s", code, errOut)
	}
	if !strings.Contains(out, "Branches stay") || !strings.Contains(out, "worktrees") {
		t.Fatalf("help misses the remove wording:\n%s", out)
	}
}
