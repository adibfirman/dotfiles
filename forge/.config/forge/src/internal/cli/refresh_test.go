package cli

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"forge/internal/refs"
)

// TestRefsRefreshThroughCLI checks that refs refresh stores a new copy with a new number and prints it as JSON.
func TestRefsRefreshThroughCLI(t *testing.T) {
	repo := newRepo(t)
	e, _ := testEnv(t, repo, nil)
	e.Refs = noNetRefs()
	dir := startNoDrive(t, e, "# Refresh refs\n")
	notes := filepath.Join(t.TempDir(), "notes.md")
	writeFile(t, notes, "first\n")

	if code, _, errOut := runCmd(e, "refs", "add", notes, "--run", dir); code != 0 {
		t.Fatalf("refs add exit %d: %s", code, errOut)
	}
	writeFile(t, notes, "second\n")

	code, out, errOut := runCmd(e, "refs", "refresh", "1", "--run", dir)
	if code != 0 {
		t.Fatalf("refs refresh exit %d: %s", code, errOut)
	}
	var item map[string]any
	if err := json.Unmarshal([]byte(out), &item); err != nil {
		t.Fatalf("refs refresh printed %q, %v", out, err)
	}
	if item["n"] != float64(2) || item["source"] != notes {
		t.Errorf("refresh item = %v, want n 2 with source %s", item, notes)
	}
	list, err := refs.List(dir)
	if err != nil || len(list) != 2 {
		t.Fatalf("list = %+v, %v; want two references", list, err)
	}
}

// TestRefsRefreshRefusesAgent checks that an agent is refused refs refresh and the list does not change.
func TestRefsRefreshRefusesAgent(t *testing.T) {
	repo := newRepo(t)
	e, _ := testEnv(t, repo, nil)
	e.Refs = noNetRefs()
	dir := startNoDrive(t, e, "# Agent refresh\n")
	notes := filepath.Join(t.TempDir(), "notes.md")
	writeFile(t, notes, "x\n")
	if code, _, errOut := runCmd(e, "refs", "add", notes, "--run", dir); code != 0 {
		t.Fatalf("refs add exit %d: %s", code, errOut)
	}

	agent := e
	agent.Getenv = func(k string) string {
		if k == "FORGE_NODE" {
			return "code"
		}
		return ""
	}
	code, _, errOut := runCmd(agent, "refs", "refresh", "1", "--run", dir)
	if code != 1 || !strings.Contains(errOut, "not for an agent") {
		t.Fatalf("agent refs refresh: exit %d, stderr %q", code, errOut)
	}
	list, err := refs.List(dir)
	if err != nil || len(list) != 1 {
		t.Errorf("list after refused refresh = %+v, %v; want one reference", list, err)
	}
}

// TestRefsRefreshUsageErrors checks that a missing or non-number reference number is a usage error (exit 2).
func TestRefsRefreshUsageErrors(t *testing.T) {
	repo := newRepo(t)
	e, _ := testEnv(t, repo, nil)
	e.Refs = noNetRefs()
	dir := startNoDrive(t, e, "# Usage refresh\n")

	for _, args := range [][]string{
		{"refs", "refresh", "--run", dir},
		{"refs", "refresh", "abc", "--run", dir},
		{"refs", "refresh", "-1", "--run", dir},
	} {
		if code, _, errOut := runCmd(e, args...); code != 2 {
			t.Errorf("%v: exit %d, want 2: %s", args, code, errOut)
		}
	}
}
