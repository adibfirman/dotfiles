package cli

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// folderSnapshot returns every path under dir with its content, so a test can tell whether a folder changed.
func folderSnapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		if d.IsDir() {
			out[rel+"/"] = ""
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		out[rel] = string(data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// runRowsOf runs `forge runs --json` and returns its rows.
func runRowsOf(t *testing.T, e Env) []runRow {
	t.Helper()
	code, out, errOut := runCmd(e, "runs", "--json")
	if code != 0 {
		t.Fatalf("runs exit %d: %s", code, errOut)
	}
	var rows []runRow
	if err := json.Unmarshal([]byte(out), &rows); err != nil {
		t.Fatalf("runs is not JSON: %v\n%s", err, out)
	}
	return rows
}

// rowFor returns the row of the run folder dir.
func rowFor(t *testing.T, rows []runRow, dir string) runRow {
	t.Helper()
	for _, r := range rows {
		if r.Dir == dir {
			return r
		}
	}
	t.Fatalf("no row for %s in %+v", dir, rows)
	return runRow{}
}

// TestRenameNewRunChangesRunJSONAndList checks rename of a new run, with the run as a plain argument and with --run.
func TestRenameNewRunChangesRunJSONAndList(t *testing.T) {
	repo := newRepo(t)
	e, _ := testEnv(t, repo, nil)
	dir := startNoDrive(t, e, "# Old title\n")
	code, out, errOut := runCmd(e, "rename", dir, "  New   title  ")
	if code != 0 {
		t.Fatalf("rename exit %d: %s", code, errOut)
	}
	if out != "renamed: New title\n" {
		t.Fatalf("stdout = %q", out)
	}
	if run := loadRunFile(t, dir); run.Title != "New title" {
		t.Fatalf("run.json title = %q, want New title", run.Title)
	}
	if row := rowFor(t, runRowsOf(t, e), dir); row.Title != "New title" || row.Old {
		t.Fatalf("runs row = %+v, want the new title", row)
	}
	if code, _, errOut := runCmd(e, "rename", "--run", dir, "Third title"); code != 0 {
		t.Fatalf("rename --run exit %d: %s", code, errOut)
	}
	if row := rowFor(t, runRowsOf(t, e), dir); row.Title != "Third title" {
		t.Fatalf("runs row after --run = %+v, want Third title", row)
	}
}

// TestRenameOldRunShowsInListAndLeavesFolder checks rename of an old run: the list shows the title,
// and no file in the old folder changes.
func TestRenameOldRunShowsInListAndLeavesFolder(t *testing.T) {
	repo := newRepo(t)
	e, _ := testEnv(t, repo, nil)
	dir := writeOldRun(t, e, repo, "old-5", "fix/old-5")
	before := folderSnapshot(t, dir)
	code, out, errOut := runCmd(e, "rename", dir, "Renamed old run")
	if code != 0 {
		t.Fatalf("rename of an old run: exit %d: %s", code, errOut)
	}
	if out != "renamed: Renamed old run\n" {
		t.Fatalf("stdout = %q", out)
	}
	row := rowFor(t, runRowsOf(t, e), dir)
	if !row.Old || row.Title != "Renamed old run" || row.Ticket != "old-5" {
		t.Fatalf("runs row = %+v, want an old run titled Renamed old run", row)
	}
	if after := folderSnapshot(t, dir); !reflect.DeepEqual(before, after) {
		t.Fatalf("the old run folder changed")
	}
}

// TestRenameRefusesEmptyTitle checks that a blank title is refused and nothing changes.
func TestRenameRefusesEmptyTitle(t *testing.T) {
	repo := newRepo(t)
	e, _ := testEnv(t, repo, nil)
	dir := startNoDrive(t, e, "# Keep me\n")
	before := loadRunFile(t, dir).Title
	code, _, errOut := runCmd(e, "rename", dir, "   ")
	if code != 1 || !strings.Contains(errOut, "the title is empty") {
		t.Fatalf("exit %d, stderr %q: want a refusal for an empty title", code, errOut)
	}
	if after := loadRunFile(t, dir).Title; after != before {
		t.Fatalf("run title = %q after a refused rename, want %q", after, before)
	}
}

// TestRenameCutsLongTitle checks that a title of more than 120 characters is cut to 120.
func TestRenameCutsLongTitle(t *testing.T) {
	repo := newRepo(t)
	e, _ := testEnv(t, repo, nil)
	dir := startNoDrive(t, e, "# Long\n")
	long := strings.Repeat("a", 150)
	if code, _, errOut := runCmd(e, "rename", dir, long); code != 0 {
		t.Fatalf("rename exit %d: %s", code, errOut)
	}
	if got := loadRunFile(t, dir).Title; len(got) != 120 {
		t.Fatalf("title length = %d, want 120", len(got))
	}
}

// TestRenameUsage checks that rename with no title is a usage error.
func TestRenameUsage(t *testing.T) {
	repo := newRepo(t)
	e, _ := testEnv(t, repo, nil)
	if code, _, _ := runCmd(e, "rename"); code != 2 {
		t.Fatalf("rename with no arguments: exit %d, want 2", code)
	}
}

// TestRenameRefusedForAgent checks that an agent cannot rename a run.
func TestRenameRefusedForAgent(t *testing.T) {
	repo := newRepo(t)
	e, _ := testEnv(t, repo, nil)
	dir := startNoDrive(t, e, "# Agent rename\n")
	agent, _ := testEnv(t, repo, map[string]string{"FORGE_NODE": "explore-t1-t1"})
	code, _, errOut := runCmd(agent, "rename", dir, "Agent title")
	if code != 1 || !strings.Contains(errOut, "this command is for the user, not for an agent") {
		t.Fatalf("exit %d, stderr %q: want an agent refusal", code, errOut)
	}
	if run := loadRunFile(t, dir); run.Title == "Agent title" {
		t.Fatalf("an agent changed the title")
	}
}
