package cli

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"forge/internal/store"
)

// newWorkspace returns a workspace folder with one git repo named app. Both paths have their symlinks resolved.
func newWorkspace(t *testing.T) (string, string) {
	t.Helper()
	ws, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(ws, "app")
	if err := os.MkdirAll(app, 0o755); err != nil {
		t.Fatal(err)
	}
	gitIn(t, app, "init", "-b", "main")
	writeFile(t, filepath.Join(app, "README.md"), "hi\n")
	gitIn(t, app, "add", "README.md")
	gitIn(t, app, "commit", "-m", "init")
	return ws, app
}

// emptyOrMissing fails the test when dir exists and has entries.
func emptyOrMissing(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("%s has %d entries, want none", dir, len(entries))
	}
}

// branchExists reports whether branch is a local branch of repo.
func branchExists(repo, branch string) bool {
	return exec.Command("git", "-C", repo, "show-ref", "--verify", "--quiet", "refs/heads/"+branch).Run() == nil
}

// TestStartWithBadRefLeavesNothing checks that a failed reference fetch makes no run folder, temp folder,
// worktree folder, or branch, even when the start names a workspace repo.
func TestStartWithBadRefLeavesNothing(t *testing.T) {
	ws, app := newWorkspace(t)
	e, h := testEnv(t, ws, nil)
	e.Refs = noNetRefs()
	e.Herdr = func(string, ...string) (string, error) {
		t.Error("herdr was called")
		return "", nil
	}
	req := filepath.Join(t.TempDir(), "req.md")
	writeFile(t, req, "# Bad ref\n")
	code, _, errOut := runCmd(e, "start", req, "--branch", "feat/bad", "--repo", "app", "--no-drive", "--ref", "https://docs.invalid/page")
	if code != 1 || !strings.Contains(errOut, "ref 1 of 1 failed") {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	emptyOrMissing(t, filepath.Join(ws, ".forge", "runs"))
	emptyOrMissing(t, filepath.Join(ws, "worktrees"))
	if branchExists(app, "feat/bad") {
		t.Error("branch feat/bad was made")
	}
	if len(h.runs) != 0 {
		t.Errorf("hc run was called %d times", len(h.runs))
	}
}

// TestLaterFailureRemovesWorktreeAndBranch checks that a failed registry write removes the worktree and the
// branch that the start made, and the run folder.
func TestLaterFailureRemovesWorktreeAndBranch(t *testing.T) {
	ws, app := newWorkspace(t)
	e, _ := testEnv(t, ws, nil)
	blocker := filepath.Join(t.TempDir(), "blocker")
	writeFile(t, blocker, "a file, not a folder\n")
	t.Setenv("FORGE_REGISTRY", filepath.Join(blocker, "runs.jsonl"))
	req := filepath.Join(t.TempDir(), "req.md")
	writeFile(t, req, "# Late failure\n")
	code, _, errOut := runCmd(e, "start", req, "--branch", "feat/late", "--repo", "app", "--no-drive")
	if code != 1 || !strings.Contains(errOut, "were removed") {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	emptyOrMissing(t, filepath.Join(ws, ".forge", "runs"))
	emptyOrMissing(t, filepath.Join(ws, "worktrees"))
	if branchExists(app, "feat/late") {
		t.Error("branch feat/late was left behind")
	}
}

// TestLaunchKeepsExistingRunFolder checks that a failed run creation does not remove a folder it did not make.
func TestLaunchKeepsExistingRunFolder(t *testing.T) {
	repo := newRepo(t)
	e, _ := testEnv(t, repo, nil)
	folder := filepath.Join(repo, ".forge", "runs", "keep-me")
	writeFile(t, filepath.Join(folder, "marker.txt"), "first run")
	run := store.Run{ID: "keep-me", Title: "Keep me", Main: repo, Mode: "repo", Explore: "auto"}
	if _, _, err := e.launch(run, "second request", nil, true, staged{}, false, nil); err == nil {
		t.Fatal("launch over an existing run folder succeeded")
	}
	data, err := os.ReadFile(filepath.Join(folder, "marker.txt"))
	if err != nil || string(data) != "first run" {
		t.Fatalf("first run folder changed: %q, %v", data, err)
	}
}

// TestBadNamesRefusedBeforeGit checks that a bad branch, base, or repo name is refused before any git or herdr call.
func TestBadNamesRefusedBeforeGit(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"base starts with dash", []string{"--base", "-x"}, "not a valid git ref name"},
		{"branch starts with dash", []string{"--branch", "-x"}, "not a valid git branch name"},
		{"branch has dots", []string{"--branch", "a..b"}, "not a valid git branch name"},
		{"base has a space", []string{"--base", "a b"}, "not a valid git ref name"},
		{"repo is a path", []string{"--repo", "../x"}, "plain name"},
		{"repo base starts with dash", []string{"--repo", "app@-x"}, "not a valid git ref name"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir() // not a repo and not a workspace: only the name check can answer
			e, h := testEnv(t, dir, nil)
			e.Refs = noNetRefs()
			e.Herdr = func(string, ...string) (string, error) {
				t.Error("herdr was called")
				return "", nil
			}
			req := filepath.Join(t.TempDir(), "req.md")
			writeFile(t, req, "# Name check\n")
			code, _, errOut := runCmd(e, append([]string{"start", req, "--no-drive"}, tc.args...)...)
			if code != 1 || !strings.Contains(errOut, tc.want) || strings.Contains(errOut, "not in a git repo") {
				t.Fatalf("exit %d, stderr %q, want %q", code, errOut, tc.want)
			}
			if len(h.runs) != 0 {
				t.Errorf("hc run was called")
			}
		})
	}
}

// TestFollowupRefusesBadOldBranch checks that an old run with a bad branch name is refused before any git call.
func TestFollowupRefusesBadOldBranch(t *testing.T) {
	e, _ := testEnv(t, t.TempDir(), nil)
	oldDir := t.TempDir()
	writeFile(t, filepath.Join(oldDir, "run.json"), `{"branch":"-x","main":"`+t.TempDir()+`"}`)
	err := e.followupOld(oldDir, "more work", "explore", "", nil, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "not a valid git branch name") {
		t.Fatalf("followupOld error = %v, want the branch name refusal", err)
	}
}

// TestRenameTitleAfterEndOfFlags checks that a title that starts with "--" works as the last argument, and with --title.
func TestRenameTitleAfterEndOfFlags(t *testing.T) {
	repo := newRepo(t)
	e, _ := testEnv(t, repo, nil)
	dir := startNoDrive(t, e, "# Rename target\n")
	if code, _, errOut := runCmd(e, "rename", "--run", dir, "--x"); code != 0 {
		t.Fatalf("rename with last title --x: exit %d: %s", code, errOut)
	}
	if r, err := store.LoadRun(dir); err != nil || r.Title != "--x" {
		t.Fatalf("title after rename = %q, %v; want --x", r.Title, err)
	}
	if code, _, errOut := runCmd(e, "rename", "--run", dir, "--title", "--y"); code != 0 {
		t.Fatalf("rename with --title: exit %d: %s", code, errOut)
	}
	if r, err := store.LoadRun(dir); err != nil || r.Title != "--y" {
		t.Fatalf("title after --title = %q, %v; want --y", r.Title, err)
	}
}

// TestAgentCannotStartDriver checks that an agent is refused the drive command, and that the driver itself is not.
func TestAgentCannotStartDriver(t *testing.T) {
	e, _ := testEnv(t, t.TempDir(), map[string]string{"FORGE_NODE": "code"})
	if code, _, errOut := runCmd(e, "drive", "--run", t.TempDir()); code != 1 || !strings.Contains(errOut, "not for an agent") {
		t.Fatalf("agent drive: exit %d, stderr %q", code, errOut)
	}
	driver, _ := testEnv(t, t.TempDir(), map[string]string{"FORGE_NODE": "drive"})
	if err := driver.guardAgent("drive"); err != nil {
		t.Errorf("guardAgent for the driver = %v, want nil", err)
	}
}
