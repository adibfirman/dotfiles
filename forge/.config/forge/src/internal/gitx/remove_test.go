package gitx

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
	if err := RemoveWorktree(repo, wt, false); err != nil {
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

	if err := RemoveWorktree(repo, wt, false); err == nil {
		t.Fatal("RemoveWorktree(force=false) on a dirty worktree = nil, want an error")
	}
	if _, err := os.Stat(wt); err != nil {
		t.Fatalf("dirty worktree gone after a failed remove: %v", err)
	}
	if err := RemoveWorktree(repo, wt, true); err != nil {
		t.Fatalf("RemoveWorktree(force=true): %v", err)
	}
	if _, err := os.Stat(wt); !os.IsNotExist(err) {
		t.Errorf("worktree folder still there: %v", err)
	}
	runGit(t, repo, "show-ref", "--verify", "refs/heads/feat/dirty")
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
