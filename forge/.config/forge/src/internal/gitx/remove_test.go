package gitx

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// failingHerdr makes RemoveWorktree take the git path, because herdr list fails.
func failingHerdr(name string, args ...string) (string, error) {
	return "", errors.New("herdr is not here")
}

// linkedWorktree adds a worktree of a new branch to repo and returns its path.
func linkedWorktree(t *testing.T, repo, branch string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "wt")
	runGit(t, repo, "worktree", "add", "-b", branch, path)
	return path
}

func TestIsLinkedWorktree(t *testing.T) {
	repo := newRepo(t)
	wt := linkedWorktree(t, repo, "feat/linked")
	if IsLinkedWorktree(repo) {
		t.Error("IsLinkedWorktree(main checkout) = true, want false")
	}
	if !IsLinkedWorktree(wt) {
		t.Error("IsLinkedWorktree(linked worktree) = false, want true")
	}
}

func TestRemoveWorktreeKeepsBranch(t *testing.T) {
	repo := newRepo(t)
	wt := linkedWorktree(t, repo, "feat/keep")
	if err := RemoveWorktree(repo, wt, false, failingHerdr); err != nil {
		t.Fatalf("RemoveWorktree: %v", err)
	}
	if _, err := os.Stat(wt); !os.IsNotExist(err) {
		t.Errorf("worktree folder still there: %v", err)
	}
	if list := runGit(t, repo, "worktree", "list", "--porcelain"); strings.Contains(list, "feat/keep") {
		t.Errorf("git worktree list still shows the branch:\n%s", list)
	}
	runGit(t, repo, "show-ref", "--verify", "refs/heads/feat/keep")
}

func TestRemoveWorktreeForce(t *testing.T) {
	repo := newRepo(t)
	wt := linkedWorktree(t, repo, "feat/dirty")
	writeFile(t, wt, "README.md", "changed\n")

	if err := RemoveWorktree(repo, wt, false, failingHerdr); err == nil {
		t.Fatal("RemoveWorktree(force=false) on a dirty worktree = nil, want an error")
	}
	if _, err := os.Stat(wt); err != nil {
		t.Fatalf("dirty worktree gone after a failed remove: %v", err)
	}
	if err := RemoveWorktree(repo, wt, true, failingHerdr); err != nil {
		t.Fatalf("RemoveWorktree(force=true): %v", err)
	}
	if _, err := os.Stat(wt); !os.IsNotExist(err) {
		t.Errorf("worktree folder still there: %v", err)
	}
	runGit(t, repo, "show-ref", "--verify", "refs/heads/feat/dirty")
}

func TestRemoveWorktreeUsesHerdrWorkspace(t *testing.T) {
	t.Setenv("FORGE_HERDR", "")
	repo := newRepo(t)
	wt := linkedWorktree(t, repo, "feat/ws")
	var calls []string
	fake := func(name string, args ...string) (string, error) {
		calls = append(calls, name+" "+strings.Join(args, " "))
		if args[1] == "list" {
			return `{"result":{"worktrees":[{"path":"` + wt + `","open_workspace_id":"w9"}]}}`, nil
		}
		return "", nil
	}
	if err := RemoveWorktree(repo, wt, true, fake); err != nil {
		t.Fatalf("RemoveWorktree: %v", err)
	}
	want := "herdr worktree remove --workspace w9 --force"
	if len(calls) != 2 || calls[1] != want {
		t.Errorf("calls = %q, want second call %q", calls, want)
	}
}

func TestPruneWorktrees(t *testing.T) {
	repo := newRepo(t)
	wt := linkedWorktree(t, repo, "feat/gone")
	if err := os.RemoveAll(wt); err != nil {
		t.Fatal(err)
	}
	if err := PruneWorktrees(repo); err != nil {
		t.Fatalf("PruneWorktrees: %v", err)
	}
	if list := runGit(t, repo, "worktree", "list", "--porcelain"); strings.Contains(list, "feat/gone") {
		t.Errorf("worktree record still listed:\n%s", list)
	}
}
