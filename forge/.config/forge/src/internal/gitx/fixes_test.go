package gitx

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// commitAll stages every change in dir and commits it.
func commitAll(t *testing.T, dir, msg string) {
	t.Helper()
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "-c", "user.name=forge", "-c", "user.email=forge@example.com",
		"-c", "commit.gpgsign=false", "commit", "-q", "-m", msg)
}

func TestChangedSinceSpecialNames(t *testing.T) {
	dir := t.TempDir()
	runGit(t, dir, "init", "-q")
	writeFile(t, dir, "base.txt", "base")
	commitAll(t, dir, "base")
	writeFile(t, dir, "café ü.txt", "committed")
	writeFile(t, dir, `a "b".txt`, "committed")
	commitAll(t, dir, "special names")
	writeFile(t, dir, "naïve x.txt", "untracked")

	got, err := ChangedSince(dir, "HEAD~1")
	if err != nil {
		t.Fatalf("ChangedSince: %v", err)
	}
	want := []string{`a "b".txt`, "café ü.txt", "naïve x.txt"}
	if !slices.Equal(got, want) {
		t.Fatalf("ChangedSince = %q; want %q", got, want)
	}
}

func TestRunTestsTimeoutKillsGroup(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "child.pid")
	out := filepath.Join(dir, "out", "tests.log")
	command := fmt.Sprintf("sh -c 'sleep 30 & echo $! > %s; wait'", pidFile)

	start := time.Now()
	ok, err := RunTests(dir, command, os.Getenv("PATH"), out, time.Second)
	if err != nil {
		t.Fatalf("RunTests: %v", err)
	}
	if ok {
		t.Fatal("RunTests reported a timed out command as passed")
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("RunTests took %s after a 1 second timeout", elapsed)
	}

	data, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("read child pid: %v", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatalf("child pid %q: %v", data, err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for syscall.Kill(pid, 0) == nil {
		if time.Now().After(deadline) {
			t.Fatalf("child process %d is still alive after the timeout", pid)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestRunTestsSetsForgeNodeTests(t *testing.T) {
	t.Setenv("FORGE_NODE", "driver")
	dir := t.TempDir()
	out := filepath.Join(dir, "tests.log")
	ok, err := RunTests(dir, "echo $FORGE_NODE", os.Getenv("PATH"), out, 10*time.Second)
	if err != nil || !ok {
		t.Fatalf("RunTests = %v, %v; want pass", ok, err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(data)); got != "tests" {
		t.Fatalf("FORGE_NODE in the test command = %q; want tests", got)
	}
}

func TestTestCommandNoneRule(t *testing.T) {
	cases := []struct {
		plan, cmd, reason string
	}{
		{"nonexistent-tool test", "nonexistent-tool test", ""},
		{"none", "", ""},
		{"NONE: no tests in this repo", "", "no tests in this repo"},
		{"none:docs only", "", "docs only"},
	}
	for _, c := range cases {
		cmd, reason := TestCommand(TestInput{Worktree: t.TempDir(), PlanCommand: c.plan})
		if cmd != c.cmd || reason != c.reason {
			t.Errorf("plan %q: got command %q reason %q; want command %q reason %q",
				c.plan, cmd, reason, c.cmd, c.reason)
		}
	}
}

func TestValidRef(t *testing.T) {
	valid := []string{"main", "feature/x-1", "v1.2", "café"}
	for _, name := range valid {
		if !ValidRef(name) {
			t.Errorf("ValidRef(%q) = false; want true", name)
		}
	}
	invalid := []string{"", "-x", "a b", "a..b", "a/", "a.lock", "a~1", "a^", "a:b", "a?", "a*", "a[b", `a\b`, "a\tb", "a\x01b"}
	for _, name := range invalid {
		if ValidRef(name) {
			t.Errorf("ValidRef(%q) = true; want false", name)
		}
	}
}
