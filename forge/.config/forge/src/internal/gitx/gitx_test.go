package gitx

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// runGit runs git in dir for test setup. It does not use the code under test.
func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v: %s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

// writeFile writes body to dir/name, creating the parent folders.
func writeFile(t *testing.T, dir, name, body string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// newRepo makes a repo on branch main with one commit, and a user set in the repo.
func newRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	runGit(t, dir, "init", "-b", "main")
	runGit(t, dir, "config", "user.name", "forge test")
	runGit(t, dir, "config", "user.email", "test@example.com")
	runGit(t, dir, "config", "commit.gpgsign", "false")
	writeFile(t, dir, "README.md", "hi\n")
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "commit", "-m", "first")
	return dir
}

// repoWith makes a repo whose files are all committed.
func repoWith(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := newRepo(t)
	if len(files) == 0 {
		return dir // the first commit already holds README.md
	}
	for name, body := range files {
		writeFile(t, dir, name, body)
	}
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "commit", "-m", "fixture")
	return dir
}

func TestPackageManager(t *testing.T) {
	tests := []struct {
		name     string
		files    map[string]string
		untrack  string
		pmOnPath bool
		want     string
	}{
		{
			name:    "tracked yarn lock wins over untracked pnpm lock",
			files:   map[string]string{"package.json": "{}", "yarn.lock": "x"},
			untrack: "pnpm-lock.yaml",
			want:    "yarn",
		},
		{
			name:     "pm on PATH wins",
			files:    map[string]string{"package.json": "{}"},
			pmOnPath: true,
			want:     "pm",
		},
		{
			name:  "no package.json gives empty",
			files: map[string]string{"yarn.lock": "x"},
			want:  "",
		},
		{
			name:  "no lock file gives npm",
			files: map[string]string{"package.json": "{}"},
			want:  "npm",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := repoWith(t, tt.files)
			if tt.untrack != "" {
				writeFile(t, dir, tt.untrack, "x")
			}
			if got := PackageManager(dir, tt.pmOnPath); got != tt.want {
				t.Fatalf("PackageManager() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestTestCommand(t *testing.T) {
	withTestScript := map[string]string{"package.json": `{"scripts":{"test":"vitest"}}`}
	tests := []struct {
		name        string
		files       map[string]string
		nodeModules bool
		in          TestInput
		wantCommand string
		wantReason  string
	}{
		{
			name:        "config command wins over plan and package manager",
			files:       withTestScript,
			nodeModules: true,
			in:          TestInput{ConfigCommand: "cfg-test", PlanCommand: "plan-test"},
			wantCommand: "cfg-test",
		},
		{
			name:        "plan command wins over package manager",
			files:       withTestScript,
			nodeModules: true,
			in:          TestInput{PlanCommand: "make check"},
			wantCommand: "make check",
		},
		{
			name:       "plan none gives the reason",
			files:      withTestScript,
			in:         TestInput{PlanCommand: "none: no tests here"},
			wantReason: "no tests here",
		},
		{
			name:        "tracked yarn lock gives yarn test",
			files:       map[string]string{"package.json": `{"scripts":{"test":"vitest"}}`, "yarn.lock": "x"},
			nodeModules: true,
			wantCommand: "yarn test",
		},
		{
			name:        "npm gives npm run test",
			files:       withTestScript,
			nodeModules: true,
			wantCommand: "npm run test",
		},
		{
			name:       "missing node_modules gives the reason",
			files:      withTestScript,
			wantReason: missingModules,
		},
		{
			name:        "repo with no test script gives the reason",
			files:       map[string]string{"package.json": `{"scripts":{"build":"tsc"}}`},
			nodeModules: true,
			wantReason:  "no test command found",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := repoWith(t, tt.files)
			if tt.nodeModules {
				if err := os.MkdirAll(filepath.Join(dir, "node_modules"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			tt.in.Worktree = dir
			command, reason := TestCommand(tt.in)
			if command != tt.wantCommand || reason != tt.wantReason {
				t.Fatalf("TestCommand() = (%q, %q), want (%q, %q)", command, reason, tt.wantCommand, tt.wantReason)
			}
		})
	}
}

func TestRunTests(t *testing.T) {
	worktree := t.TempDir()
	const path = "/forge/test/bin:/usr/bin:/bin"

	t.Run("passing command gives ok and its output", func(t *testing.T) {
		out := filepath.Join(t.TempDir(), "logs", "out.txt")
		ok, err := RunTests(worktree, "echo hello", path, out, 10*time.Second)
		if err != nil || !ok {
			t.Fatalf("RunTests() = (%v, %v), want (true, nil)", ok, err)
		}
		if body := readFile(t, out); !strings.Contains(body, "hello") {
			t.Fatalf("output file = %q, want it to hold hello", body)
		}
	})

	t.Run("failing command gives not ok and no error", func(t *testing.T) {
		out := filepath.Join(t.TempDir(), "out.txt")
		ok, err := RunTests(worktree, "echo oops; exit 3", path, out, 10*time.Second)
		if err != nil || ok {
			t.Fatalf("RunTests() = (%v, %v), want (false, nil)", ok, err)
		}
		if body := readFile(t, out); !strings.Contains(body, "oops") {
			t.Fatalf("output file = %q, want it to hold oops", body)
		}
	})

	t.Run("command gets the given PATH and CI=1", func(t *testing.T) {
		out := filepath.Join(t.TempDir(), "out.txt")
		if _, err := RunTests(worktree, `echo "$PATH|$CI"`, path, out, 10*time.Second); err != nil {
			t.Fatal(err)
		}
		if body := readFile(t, out); !strings.Contains(body, path+"|1") {
			t.Fatalf("output file = %q, want it to hold %q", body, path+"|1")
		}
	})

	t.Run("timeout is a failed run with a line in the file", func(t *testing.T) {
		out := filepath.Join(t.TempDir(), "out.txt")
		ok, err := RunTests(worktree, "sleep 5", path, out, 200*time.Millisecond)
		if err != nil || ok {
			t.Fatalf("RunTests() = (%v, %v), want (false, nil)", ok, err)
		}
		if body := readFile(t, out); !strings.Contains(body, "timed out") {
			t.Fatalf("output file = %q, want it to say timed out", body)
		}
	})
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestChangedSince(t *testing.T) {
	dir := repoWith(t, map[string]string{"b.txt": "one\n"})
	base := runGit(t, dir, "rev-parse", "HEAD")

	writeFile(t, dir, "a.txt", "new\n")
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "commit", "-m", "add a")
	writeFile(t, dir, "a.txt", "changed again\n") // committed and modified: listed once
	writeFile(t, dir, "b.txt", "two\n")           // tracked, modified, not committed
	writeFile(t, dir, "c.txt", "untracked\n")     // untracked

	got, err := ChangedSince(dir, base)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"a.txt", "b.txt", "c.txt"}
	if !slices.Equal(got, want) {
		t.Fatalf("ChangedSince() = %v, want %v", got, want)
	}
}

func TestDirty(t *testing.T) {
	dir := repoWith(t, map[string]string{"x.txt": "x\n"})
	got, err := Dirty(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("Dirty() after a commit of everything = %v, want empty", got)
	}

	writeFile(t, dir, "y/z.txt", "z\n")
	got, err = Dirty(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []string{"y/z.txt"}) {
		t.Fatalf("Dirty() = %v, want [y/z.txt]", got)
	}
}

func TestAddRepoWorktree(t *testing.T) {
	repo := repoWith(t, nil)
	head := runGit(t, repo, "rev-parse", "HEAD")

	t.Run("new branch starts from the base", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "wt-a")
		if err := AddRepoWorktree(repo, path, "feat/a", "main", false); err != nil {
			t.Fatal(err)
		}
		got, ok := WorktreeOf(repo, "feat/a")
		if !ok || !samePath(got, path) {
			t.Fatalf("WorktreeOf(feat/a) = (%q, %v), want %q", got, ok, path)
		}
		if h := runGit(t, path, "rev-parse", "HEAD"); h != head {
			t.Fatalf("new branch HEAD = %s, want base %s", h, head)
		}
	})

	t.Run("second call with the same path does nothing", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "wt-b")
		if err := AddRepoWorktree(repo, path, "feat/b", "main", false); err != nil {
			t.Fatal(err)
		}
		if err := AddRepoWorktree(repo, path, "feat/b", "main", false); err != nil {
			t.Fatalf("second call: %v", err)
		}
		got, ok := WorktreeOf(repo, "feat/b")
		if !ok || !samePath(got, path) {
			t.Fatalf("WorktreeOf(feat/b) = (%q, %v), want %q", got, ok, path)
		}
	})

	t.Run("existing branch gets a worktree", func(t *testing.T) {
		runGit(t, repo, "branch", "existing", "main")
		path := filepath.Join(t.TempDir(), "wt-c")
		if err := AddRepoWorktree(repo, path, "existing", "main", false); err != nil {
			t.Fatal(err)
		}
		got, ok := WorktreeOf(repo, "existing")
		if !ok || !samePath(got, path) {
			t.Fatalf("WorktreeOf(existing) = (%q, %v), want %q", got, ok, path)
		}
	})
}

func TestCreateRunWorktree(t *testing.T) {
	t.Setenv("FORGE_HERDR", "")
	repo := repoWith(t, nil)
	path := filepath.Join(t.TempDir(), "run-wt")

	var calls []string
	fakeHerdr := func(name string, args ...string) (string, error) {
		calls = append(calls, name+" "+strings.Join(args, " "))
		branch := argAfter(args, "--branch")
		runGit(t, repo, "worktree", "add", "-b", branch, path)
		return "", nil
	}

	got, err := CreateRunWorktree(repo, "fix/run", "main", fakeHerdr)
	if err != nil {
		t.Fatal(err)
	}
	if !samePath(got, path) {
		t.Fatalf("CreateRunWorktree() = %q, want %q", got, path)
	}
	want := "herdr worktree create --cwd " + repo + " --branch fix/run --base main --no-focus --json"
	if len(calls) != 1 || calls[0] != want {
		t.Fatalf("herdr calls = %q, want [%q]", calls, want)
	}

	again, err := CreateRunWorktree(repo, "fix/run", "main", fakeHerdr)
	if err != nil {
		t.Fatal(err)
	}
	if !samePath(again, path) || len(calls) != 1 {
		t.Fatalf("second call = %q with %d herdr calls, want the same path and no new call", again, len(calls))
	}
}

// argAfter returns the argument that follows flag, or "" when flag is missing.
func argAfter(args []string, flag string) string {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag {
			return args[i+1]
		}
	}
	return ""
}

func TestWorkspaceRepos(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"repo-a", "repo-b", "worktrees", ".hidden"} {
		if err := os.MkdirAll(filepath.Join(root, name), 0o755); err != nil {
			t.Fatal(err)
		}
		runGit(t, filepath.Join(root, name), "init")
	}
	if err := os.MkdirAll(filepath.Join(root, "notes"), 0o755); err != nil {
		t.Fatal(err)
	}

	got := WorkspaceRepos(root)
	want := []string{"repo-a", "repo-b"}
	if !slices.Equal(got, want) {
		t.Fatalf("WorkspaceRepos() = %v, want %v", got, want)
	}
}

func TestMainCheckoutFromLinkedWorktree(t *testing.T) {
	main := newRepo(t)
	linked := filepath.Join(t.TempDir(), "linked")
	runGit(t, main, "worktree", "add", "-b", "linked", linked)

	got, err := MainCheckout(linked)
	if err != nil {
		t.Fatal(err)
	}
	if !samePath(got, main) {
		t.Fatalf("MainCheckout(linked) = %q, want %q", got, main)
	}
}

// TestRunTestsHoldsACISlot checks that a test run holds a ci slot of the queue while it runs,
// tells the command with FORGE_SLOT_HELD=1, and frees the slot at the end.
func TestRunTestsHoldsACISlot(t *testing.T) {
	slots := filepath.Join(t.TempDir(), "slots")
	t.Setenv("FORGE_SLOT_DIR", slots)
	t.Setenv("FORGE_SLOT_HELD", "")
	t.Setenv("FORGE_SLOT", "")
	wt := t.TempDir()
	out := filepath.Join(t.TempDir(), "out.txt")
	cmd := `test "$FORGE_SLOT_HELD" = 1 && ls "$FORGE_SLOT_DIR"/run-*.json`
	ok, err := RunTests(wt, cmd, os.Getenv("PATH"), out, time.Minute)
	if err != nil || !ok {
		data, _ := os.ReadFile(out)
		t.Fatalf("RunTests = %v, %v, want ok; output:\n%s", ok, err, data)
	}
	if left, _ := filepath.Glob(filepath.Join(slots, "run-*.json")); len(left) != 0 {
		t.Errorf("slot files left after the run: %q", left)
	}
}

// TestConfigCheckCommand checks the "check" key: the repo entry wins, the shared command is the fallback, and the
// old "checks" key is ignored.
func TestConfigCheckCommand(t *testing.T) {
	main := t.TempDir()
	if got := ConfigCheckCommand(main, "app"); got != "" {
		t.Fatalf("no config file: got %q, want empty", got)
	}
	if err := os.MkdirAll(filepath.Join(main, ".forge"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := `{"checks": "light", "check": {"command": "make lint", "repos": {"app": "npx eslint src/a.ts"}}}`
	if err := os.WriteFile(filepath.Join(main, ".forge", "config.json"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := ConfigCheckCommand(main, "app"); got != "npx eslint src/a.ts" {
		t.Errorf("repo entry: got %q", got)
	}
	if got := ConfigCheckCommand(main, "other"); got != "make lint" {
		t.Errorf("shared command: got %q", got)
	}
}
