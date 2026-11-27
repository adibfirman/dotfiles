package cli

import (
	"path/filepath"
	"testing"
)

// TestStartRecordsWhoMadeTheWorktree checks the ownWorktree field of a repo run: true when herdr makes a new
// worktree for the branch, and false when the branch already has a worktree, such as the user's own.
func TestStartRecordsWhoMadeTheWorktree(t *testing.T) {
	for _, tc := range []struct {
		name     string
		existing bool
		want     bool
	}{
		{name: "new worktree", existing: false, want: true},
		{name: "the branch already has a worktree", existing: true, want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := newRepo(t)
			e, _ := testEnv(t, repo, nil)
			e.Herdr = fakeHerdr(t, repo)
			if tc.existing {
				gitIn(t, repo, "worktree", "add", "-b", "fix/own", filepath.Join(t.TempDir(), "mine"), "main")
			}
			file := filepath.Join(t.TempDir(), "req.md")
			writeFile(t, file, "# Own worktree\n")
			code, out, errOut := runCmd(e, "start", file, "--branch", "fix/own", "--no-drive")
			if code != 0 {
				t.Fatalf("exit %d: %s", code, errOut)
			}
			run := loadRunFile(t, lastLine(out))
			if len(run.Repos) != 1 || run.Repos[0].OwnWorktree != tc.want {
				t.Errorf("repos = %+v, want ownWorktree %v", run.Repos, tc.want)
			}
		})
	}
}
