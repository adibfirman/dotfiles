package drive

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// TestNewEntries checks that only the entries that are new after the setup count as changed.
func TestNewEntries(t *testing.T) {
	got := newEntries([]string{"a.go"}, []string{"a.go", "pnpm-lock.yaml", "gen/x.go"})
	if want := []string{"pnpm-lock.yaml", "gen/x.go"}; !slices.Equal(got, want) {
		t.Errorf("newEntries = %q, want %q", got, want)
	}
}

// TestUndoFiles checks that a changed file in git gets its git version back as a literal path, that a file
// with a similar name keeps its change, and that a new file is removed.
func TestUndoFiles(t *testing.T) {
	wt := t.TempDir()
	gitRun(t, wt, "init", "-q", "-b", "main")
	writeTo(t, filepath.Join(wt, "app", "[id]", "page.tsx"), "v1\n")
	writeTo(t, filepath.Join(wt, "app", "i", "page.tsx"), "v1\n")
	gitRun(t, wt, "add", "-A")
	gitRun(t, wt, "commit", "-q", "-m", "init")
	writeTo(t, filepath.Join(wt, "app", "[id]", "page.tsx"), "v2\n")
	writeTo(t, filepath.Join(wt, "app", "i", "page.tsx"), "mine\n")
	writeTo(t, filepath.Join(wt, "new.txt"), "new\n")
	if err := undoFiles(wt, []string{"app/[id]/page.tsx", "new.txt"}); err != nil {
		t.Fatalf("undoFiles: %v", err)
	}
	if data, _ := os.ReadFile(filepath.Join(wt, "app", "[id]", "page.tsx")); string(data) != "v1\n" {
		t.Errorf("app/[id]/page.tsx = %q, want the git version", data)
	}
	if data, _ := os.ReadFile(filepath.Join(wt, "app", "i", "page.tsx")); string(data) != "mine\n" {
		t.Errorf("app/i/page.tsx = %q, want the change kept (it was not in the list)", data)
	}
	if _, err := os.Stat(filepath.Join(wt, "new.txt")); !os.IsNotExist(err) {
		t.Errorf("new.txt is still there: %v", err)
	}
}

// TestSetupSkip checks when a setup can be skipped: the same lock files, a dependency folder, and a last setup that
// worked with a command.
func TestSetupSkip(t *testing.T) {
	wt := t.TempDir()
	if err := os.WriteFile(filepath.Join(wt, "package-lock.json"), []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(wt, "node_modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	hash := lockHash(wt)
	prev := setupRecord{Command: "npm ci", Ran: true, OK: true, LockHash: hash}
	if !setupSkip(prev, true, hash, wt) {
		t.Fatal("same lock files and node_modules: want a skip")
	}
	if setupSkip(prev, true, lockHash(t.TempDir()), wt) {
		t.Error("no lock file: want no skip")
	}
	if err := os.WriteFile(filepath.Join(wt, "package-lock.json"), []byte("v2"), 0o644); err != nil {
		t.Fatal(err)
	}
	if setupSkip(prev, true, lockHash(wt), wt) {
		t.Error("changed lock file: want no skip")
	}
	if err := os.Remove(filepath.Join(wt, "node_modules")); err != nil {
		t.Fatal(err)
	}
	if setupSkip(prev, true, hash, wt) {
		t.Error("no node_modules: want no skip")
	}
}

// TestCommandRefusal checks the reasons of a refused command: a shell operator, and a blocked first word
// in any part between &&. A command with && and no blocked word may run.
func TestCommandRefusal(t *testing.T) {
	e := newEnv(t, "auto")
	rp := e.run.Repos[0]
	tests := []struct {
		command string
		want    string
	}{
		{command: "go build ./... && go test ./...", want: ""},
		{command: "go test $(go list ./...)", want: `the command has "$("`},
		{command: "pnpm test && forge remove --run x", want: `the first word "forge" is blocked`},
		{command: "FORGE_RUN=/x go test ./...", want: ""},
		{command: "cd sub && go test ./...", want: ""},
		{command: "no-such-tool-forge-xyz tests/a_test.py", want: `the program "no-such-tool-forge-xyz" is not on the PATH of the tests; run an installed tool through the package manager of the repo, for example uv run no-such-tool-forge-xyz or npx --no-install no-such-tool-forge-xyz`},
		{command: "source .env.test && go test ./...", want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.command, func(t *testing.T) {
			if got := commandRefusal(e.run, e.d, rp, tt.command); got != tt.want {
				t.Errorf("commandRefusal(%q) = %q, want %q", tt.command, got, tt.want)
			}
		})
	}
}

// TestSetupPutsBackFilesOnlyInAWorktreeThatForgeMade checks that a setup that adds a file is undone in a
// worktree that forge made, and left alone in one that it did not make. Both cases ask the coordinator again.
func TestSetupPutsBackFilesOnlyInAWorktreeThatForgeMade(t *testing.T) {
	t.Setenv("FORGE_SLOT_DIR", t.TempDir())
	for _, own := range []bool{true, false} {
		e := newEnv(t, "auto")
		rp := e.run.Repos[0]
		rp.OwnWorktree = own
		rec, again := runSetupCommand(e.run, e.d, 1, rp, "touch new-file.txt")
		_, err := os.Stat(filepath.Join(rp.Worktree, "new-file.txt"))
		if own && !os.IsNotExist(err) {
			t.Errorf("own worktree: new-file.txt is still there (reason %q)", rec.Reason)
		}
		if !own && err != nil {
			t.Errorf("user worktree: new-file.txt was removed: %v", err)
		}
		if again == "" || rec.OK {
			t.Errorf("own=%v: record = %+v, again = %q, want a failed record and a reason to ask again", own, rec, again)
		}
	}
}
