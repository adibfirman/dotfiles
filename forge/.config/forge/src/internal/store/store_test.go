package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// useRegistry points the registry at an empty file in a temp folder for one test.
func useRegistry(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "runs.jsonl")
	t.Setenv("FORGE_REGISTRY", path)
	return path
}

// newRun creates a run folder under main for the given id.
func newRun(t *testing.T, main, id string) Run {
	t.Helper()
	run, err := CreateRun(Run{
		ID:      id,
		Title:   "Title " + id,
		Branch:  "fix/" + id,
		Main:    main,
		Mode:    "repo",
		Explore: "auto",
		Created: "2026-02-01T10:00:00Z",
	}, "request text")
	if err != nil {
		t.Fatalf("CreateRun(%s): %v", id, err)
	}
	return run
}

// assertKeys checks that the JSON object of v has exactly the wanted keys.
func assertKeys(t *testing.T, v any, want []string) {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("unmarshal keys: %v", err)
	}
	got := make([]string, 0, len(m))
	for k := range m {
		got = append(got, k)
	}
	sort.Strings(got)
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("json keys = %v, want %v", got, want)
	}
}

func TestRunJSONUsesSpecFieldNames(t *testing.T) {
	run := Run{
		Format:   3,
		ID:       "test-639",
		Title:    "Show the update notice once",
		Branch:   "fix/TEST-639",
		Main:     "/main",
		Mode:     "repo",
		Worktree: "/wt",
		Repos: []Repo{{
			Name: "app", Path: "/ws/app", Worktree: "/ws/wt/app",
			Branch: "fix/TEST-639", Base: "main", BaseCommit: "abc",
		}},
		Explore: "auto",
		Space:   "s1",
		From:    "/old",
		Created: "2026-02-01T10:00:00Z",
		Dir:     "/run",
	}
	assertKeys(t, run, []string{"format", "id", "title", "branch", "main", "mode",
		"worktree", "repos", "explore", "space", "from", "created"})
	assertKeys(t, run.Repos[0], []string{"name", "path", "worktree", "branch", "base", "baseCommit"})

	data, err := json.Marshal(run)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var got Run
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	run.Dir = "" // Dir is not stored in run.json, so it does not come back.
	if !reflect.DeepEqual(got, run) {
		t.Errorf("round trip = %+v, want %+v", got, run)
	}
}

func TestRoundJSONUsesSpecFieldNames(t *testing.T) {
	round := Round{
		N:           1,
		Start:       StepExplore,
		Followup:    &Followup{ID: 1, Text: "more", Source: "qa", Explore: "me", At: "2026-02-01T11:00:00Z"},
		Step:        StepPlan,
		Status:      RoundRunning,
		StopReason:  "why",
		Reproved:    true,
		BaseCommits: map[string]string{"app": "abc"},
		Nodes: []Node{{
			ID: "proof-draft", Step: StepProve, Kind: KindProof, Title: "Prove a draft",
			Law: "draft", Task: "T1", Repo: "app", Deps: []string{"laws"},
			Status: NodeDone, Tries: 2, LastError: "e", Hint: "h", Summary: "s",
			Terminal: "t", Nudged: true,
			Decisions: []Decision{{At: "2026-02-01T11:00:00Z", Try: 1, Kind: DecisionRetry, Reason: "r", Hint: "h"}},
			Started:   "2026-02-01T11:00:00Z", Ended: "2026-02-01T11:05:00Z",
		}},
	}
	assertKeys(t, round, []string{"n", "start", "followup", "step", "status", "stopReason",
		"reproved", "baseCommits", "nodes"})
	assertKeys(t, round.Nodes[0], []string{"id", "step", "kind", "title", "law", "task", "repo", "deps",
		"status", "tries", "lastError", "hint", "summary", "terminal", "nudged", "decisions", "started", "ended"})
	assertKeys(t, round.Nodes[0].Decisions[0], []string{"at", "try", "kind", "reason", "hint"})
	assertKeys(t, *round.Followup, []string{"id", "text", "start", "source", "explore", "at"})

	data, err := json.Marshal(round)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var got Round
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if !reflect.DeepEqual(got, round) {
		t.Errorf("round trip = %+v, want %+v", got, round)
	}
}

func TestRefsDirIsUnderRun(t *testing.T) {
	run := Run{Dir: filepath.Join(t.TempDir(), "r1")}
	if got, want := run.RefsDir(), filepath.Join(run.Dir, "refs"); got != want {
		t.Errorf("RefsDir() = %q, want %q", got, want)
	}
}

func TestRunID(t *testing.T) {
	tests := []struct {
		name   string
		branch string
		title  string
		want   string
	}{
		{name: "branch with ticket", branch: "fix/TEST-639", title: "", want: "fix-test-639"},
		{name: "no branch uses title", branch: "", title: "Add a Thing!", want: "local-add-a-thing"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := RunID(tt.branch, tt.title); got != tt.want {
				t.Errorf("RunID(%q, %q) = %q, want %q", tt.branch, tt.title, got, tt.want)
			}
		})
	}
}

func TestSlug(t *testing.T) {
	tests := []struct {
		name     string
		text     string
		maxWords int
		want     string
	}{
		{name: "punctuation becomes one dash", text: "Add a Thing!", maxWords: 0, want: "add-a-thing"},
		{name: "word limit", text: "Add a Thing Now", maxWords: 2, want: "add-a"},
		{name: "only separators", text: "  --  ", maxWords: 0, want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Slug(tt.text, tt.maxWords); got != tt.want {
				t.Errorf("Slug(%q, %d) = %q, want %q", tt.text, tt.maxWords, got, tt.want)
			}
		})
	}
}

func TestCreateRunRefusesExistingFolder(t *testing.T) {
	useRegistry(t)
	main := t.TempDir()
	newRun(t, main, "test-1")
	_, err := CreateRun(Run{ID: "test-1", Main: main}, "again")
	if err == nil {
		t.Fatal("second CreateRun with the same id: want error, got nil")
	}
}

func TestSaveRoundThenLoad(t *testing.T) {
	useRegistry(t)
	run := newRun(t, t.TempDir(), "test-1")
	round1 := Round{
		N: 1, Start: StepExplore, Step: StepDone, Status: RoundDone,
		BaseCommits: map[string]string{"app": "a1"},
		Nodes:       []Node{{ID: "explore", Step: StepExplore, Kind: KindExplore, Status: NodeDone}},
	}
	round2 := Round{
		N: 2, Start: StepExecute, Step: StepExecute, Status: RoundRunning,
		Followup:    &Followup{ID: 1, Text: "more", Source: "user"},
		BaseCommits: map[string]string{},
		Nodes:       []Node{},
	}
	if err := SaveRound(run, round1); err != nil {
		t.Fatalf("SaveRound 1: %v", err)
	}
	if err := SaveRound(run, round2); err != nil {
		t.Fatalf("SaveRound 2: %v", err)
	}

	ns, err := Rounds(run)
	if err != nil || !reflect.DeepEqual(ns, []int{1, 2}) {
		t.Fatalf("Rounds = %v, %v; want [1 2]", ns, err)
	}
	latest, ok, err := LatestRound(run)
	if err != nil || !ok {
		t.Fatalf("LatestRound: ok=%v err=%v", ok, err)
	}
	if !reflect.DeepEqual(latest, round2) {
		t.Errorf("LatestRound = %+v, want %+v", latest, round2)
	}
	first, err := LoadRound(run, 1)
	if err != nil {
		t.Fatalf("LoadRound 1: %v", err)
	}
	if !reflect.DeepEqual(first, round1) {
		t.Errorf("LoadRound(1) = %+v, want %+v", first, round1)
	}
}

func TestFindRun(t *testing.T) {
	t.Run("run folder", func(t *testing.T) {
		useRegistry(t)
		run := newRun(t, t.TempDir(), "test-1")
		got, err := FindRun(run.Dir, "")
		if err != nil || got.ID != "test-1" {
			t.Errorf("FindRun(folder) = %q, %v; want test-1", got.ID, err)
		}
	})

	t.Run("run id through registry", func(t *testing.T) {
		useRegistry(t)
		run := newRun(t, t.TempDir(), "test-1")
		if err := Register(run); err != nil {
			t.Fatalf("Register: %v", err)
		}
		got, err := FindRun("test-1", "")
		if err != nil || got.Dir != run.Dir {
			t.Errorf("FindRun(id) dir = %q, %v; want %q", got.Dir, err, run.Dir)
		}
	})

	t.Run("relative run folder gives an absolute Dir", func(t *testing.T) {
		useRegistry(t)
		main := t.TempDir()
		run := newRun(t, main, "test-1")
		rel, err := filepath.Rel(main, run.Dir)
		if err != nil {
			t.Fatalf("Rel: %v", err)
		}
		t.Chdir(main)
		got, err := FindRun(rel, "")
		if err != nil {
			t.Fatalf("FindRun(%q): %v", rel, err)
		}
		if !filepath.IsAbs(got.Dir) {
			t.Fatalf("FindRun(%q).Dir = %q, want an absolute path", rel, got.Dir)
		}
		want, _ := filepath.EvalSymlinks(run.Dir)
		gotReal, _ := filepath.EvalSymlinks(got.Dir)
		if gotReal != want {
			t.Errorf("FindRun(%q).Dir = %q, want %q", rel, got.Dir, run.Dir)
		}
	})

	t.Run("single run above cwd", func(t *testing.T) {
		useRegistry(t)
		main := t.TempDir()
		newRun(t, main, "test-1")
		cwd := filepath.Join(main, "app", "src")
		if err := os.MkdirAll(cwd, 0o755); err != nil {
			t.Fatal(err)
		}
		got, err := FindRun("", cwd)
		if err != nil || got.ID != "test-1" {
			t.Errorf("FindRun(cwd) = %q, %v; want test-1", got.ID, err)
		}
	})

	t.Run("cwd inside worktree of a registered run", func(t *testing.T) {
		useRegistry(t)
		main := t.TempDir()
		newRun(t, main, "test-2")
		run := newRun(t, main, "test-1")
		wt := filepath.Join(main, "wt")
		cwd := filepath.Join(wt, "sub")
		if err := os.MkdirAll(cwd, 0o755); err != nil {
			t.Fatal(err)
		}
		run.Worktree = wt
		if err := Register(run); err != nil {
			t.Fatalf("Register: %v", err)
		}
		got, err := FindRun("", cwd)
		if err != nil || got.ID != "test-1" {
			t.Errorf("FindRun(worktree cwd) = %q, %v; want test-1", got.ID, err)
		}
	})

	t.Run("no single run names the ids", func(t *testing.T) {
		useRegistry(t)
		main := t.TempDir()
		newRun(t, main, "test-1")
		newRun(t, main, "test-2")
		_, err := FindRun("", main)
		if err == nil {
			t.Fatal("FindRun with two runs: want error, got nil")
		}
		if !strings.Contains(err.Error(), "test-1") || !strings.Contains(err.Error(), "test-2") {
			t.Errorf("error %q does not name both run ids", err)
		}
	})

	t.Run("unknown id", func(t *testing.T) {
		useRegistry(t)
		if _, err := FindRun("nope", ""); err == nil {
			t.Error("FindRun(unknown id): want error, got nil")
		}
	})
}

func TestEntries(t *testing.T) {
	path := useRegistry(t)
	main := t.TempDir()

	runA := newRun(t, main, "run-a")
	if err := Register(runA); err != nil {
		t.Fatalf("Register A: %v", err)
	}
	runA.Title = "Second title"
	runA.Created = "2026-02-02T10:00:00Z"
	if err := Register(runA); err != nil {
		t.Fatalf("Register A again: %v", err)
	}

	runB := newRun(t, main, "run-b")
	if err := Register(runB); err != nil {
		t.Fatalf("Register B: %v", err)
	}
	if err := Unregister(runB.Dir); err != nil {
		t.Fatalf("Unregister B: %v", err)
	}

	dirC := filepath.Join(main, ".forge", "runs", "run-c")
	if err := Register(Run{ID: "run-c", Dir: dirC, Created: "2026-02-03T10:00:00Z"}); err != nil {
		t.Fatalf("Register C: %v", err)
	}

	runD := newRun(t, main, "run-d")
	old := `{"ticket":"old-1","dir":"` + runD.Dir + `","created":"2026-01-01T00:00:00Z"}` + "\n"
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(old); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	got, err := Entries()
	if err != nil {
		t.Fatalf("Entries: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("Entries returned %d entries, want 2 (run-a and run-d): %+v", len(got), got)
	}
	if got[0].Dir != runA.Dir || got[0].Title != "Second title" {
		t.Errorf("newest entry = %+v, want run-a with the last title", got[0])
	}
	if got[1].Dir != runD.Dir || got[1].Format != 0 || got[1].Ticket != "old-1" || got[1].ID != "" {
		t.Errorf("old entry = %+v, want format 0 with ticket old-1", got[1])
	}
}

func TestPendingFollowups(t *testing.T) {
	useRegistry(t)
	run := newRun(t, t.TempDir(), "test-1")
	a, err := AppendFollowup(run, Followup{Text: "first", Source: "qa"})
	if err != nil || a.ID != 1 {
		t.Fatalf("AppendFollowup first: id=%d err=%v; want 1", a.ID, err)
	}
	b, err := AppendFollowup(run, Followup{Text: "second", Source: "user"})
	if err != nil || b.ID != 2 {
		t.Fatalf("AppendFollowup second: id=%d err=%v; want 2", b.ID, err)
	}
	round := Round{
		N: 1, Start: StepExplore, Step: StepExplore, Status: RoundRunning,
		Followup: &Followup{ID: 1, Text: "first", Source: "qa"},
	}
	if err := SaveRound(run, round); err != nil {
		t.Fatalf("SaveRound: %v", err)
	}
	pending, err := PendingFollowups(run)
	if err != nil {
		t.Fatalf("PendingFollowups: %v", err)
	}
	if len(pending) != 1 || pending[0].ID != 2 {
		t.Errorf("PendingFollowups = %+v, want only id 2", pending)
	}
}

func TestAppendLogSkipsBrokenLines(t *testing.T) {
	useRegistry(t)
	run := newRun(t, t.TempDir(), "test-1")
	if err := AppendLog(run, 1, LogLine{Node: "explore", Kind: "info", Text: "started"}); err != nil {
		t.Fatalf("AppendLog: %v", err)
	}
	f, err := os.OpenFile(run.LogPath(1), os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("not json\n"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := AppendLog(run, 1, LogLine{Node: "explore", Kind: "info", Text: "done"}); err != nil {
		t.Fatalf("AppendLog 2: %v", err)
	}
	lines, err := ReadLog(run, 1)
	if err != nil {
		t.Fatalf("ReadLog: %v", err)
	}
	if len(lines) != 2 || lines[0].Text != "started" || lines[1].Text != "done" {
		t.Fatalf("ReadLog = %+v, want the two good lines", lines)
	}
	if lines[0].TS == "" {
		t.Error("AppendLog did not set TS")
	}
}

func TestLock(t *testing.T) {
	useRegistry(t)
	run := newRun(t, t.TempDir(), "test-1")

	t.Run("second lock is refused while the first is held", func(t *testing.T) {
		unlock1, err := Lock(run)
		if err != nil {
			t.Fatalf("first Lock: %v", err)
		}
		if _, err := Lock(run); err == nil {
			t.Error("second Lock while held: want error, got nil")
		}
		unlock1()
		unlock3, err := Lock(run)
		if err != nil {
			t.Fatalf("Lock after release: %v", err)
		}
		unlock3()
	})

	t.Run("lock of a dead pid is replaced", func(t *testing.T) {
		// This pid is far above any live process id, so kill(pid, 0) reports no such process.
		if err := os.WriteFile(run.LockPath(), []byte("2147483646\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, alive := DriverPID(run); alive {
			t.Fatal("DriverPID reports a dead pid as alive")
		}
		unlock, err := Lock(run)
		if err != nil {
			t.Fatalf("Lock over dead pid: %v", err)
		}
		unlock()
	})
}

func TestRenameKeepsPlaceAndRefusesUnlisted(t *testing.T) {
	useRegistry(t)
	main := t.TempDir()

	runA := newRun(t, main, "run-a")
	if err := Register(runA); err != nil {
		t.Fatalf("Register A: %v", err)
	}
	runB := newRun(t, main, "run-b")
	runB.Created = "2026-02-02T10:00:00Z"
	if err := Register(runB); err != nil {
		t.Fatalf("Register B: %v", err)
	}
	if err := Rename(runA.Dir, "Renamed A"); err != nil {
		t.Fatalf("Rename A: %v", err)
	}

	got, err := Entries()
	if err != nil {
		t.Fatalf("Entries: %v", err)
	}
	if len(got) != 2 || got[0].Dir != runB.Dir || got[1].Dir != runA.Dir {
		t.Fatalf("order after rename = %+v, want run-b then run-a: the place stays", got)
	}
	if got[1].Title != "Renamed A" || got[1].Created != runA.Created {
		t.Errorf("renamed entry = %+v, want title Renamed A and created %s", got[1], runA.Created)
	}

	if err := Rename(filepath.Join(main, "nowhere"), "X"); err == nil {
		t.Fatal("Rename of an unlisted folder: want an error")
	}
}

func TestStateDirIsRegistryFolder(t *testing.T) {
	path := useRegistry(t)
	dir, err := StateDir()
	if err != nil {
		t.Fatalf("StateDir: %v", err)
	}
	if dir != filepath.Dir(path) {
		t.Errorf("StateDir = %q, want %q", dir, filepath.Dir(path))
	}
}

// TestRepoFolderIsTheFolderOfTheMainCheckout checks the name that the config file of a workspace uses for a repo.
// An entry of forge pr add has another name than its folder. An entry with no path keeps its name.
func TestRepoFolderIsTheFolderOfTheMainCheckout(t *testing.T) {
	if got := (Repo{Name: "app-pr-7", Path: filepath.Join("ws", "app")}).Folder(); got != "app" {
		t.Errorf("Folder() = %q, want app", got)
	}
	if got := (Repo{Name: "app"}).Folder(); got != "app" {
		t.Errorf("Folder() of an entry with no path = %q, want app", got)
	}
}

func TestStepHelpersAndUntilJSON(t *testing.T) {
	for _, s := range []string{"explore", "prove", "plan", "execute"} {
		if got, ok := ValidStep(s); !ok || string(got) != s {
			t.Errorf("ValidStep(%q) = (%q, %v), want (%q, true)", s, got, ok, s)
		}
	}
	if _, ok := ValidStep("done"); ok {
		t.Errorf("ValidStep(done) = true, want false")
	}
	if StepRank(StepExplore) != 0 || StepRank(StepPlan) != 2 || StepRank(StepDone) != 4 || StepRank(Step("bad")) != -1 {
		t.Errorf("StepRank unexpected values")
	}
	if next, ok := NextStep(StepPlan); !ok || next != StepExecute {
		t.Errorf("NextStep(plan) = (%q, %v), want (execute, true)", next, ok)
	}
	if _, ok := NextStep(StepExecute); ok {
		t.Errorf("NextStep(execute) = true, want false")
	}

	main := t.TempDir()
	made, err := CreateRun(Run{ID: "until-test", Main: main, Explore: "skip", Until: StepPlan}, "req")
	if err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	loaded, err := LoadRun(made.Dir)
	if err != nil || loaded.Until != StepPlan || loaded.Explore != "skip" {
		t.Fatalf("LoadRun = %+v, %v", loaded, err)
	}
	fu, err := AppendFollowup(made, Followup{Text: "more", Start: "explore", Explore: "skip", Until: StepProve})
	if err != nil || fu.Until != StepProve {
		t.Fatalf("AppendFollowup = %+v, %v", fu, err)
	}
	if err := SaveRound(made, Round{N: 1, Start: StepExplore, Until: StepPlan, Step: StepExplore, Status: RoundRunning, Nodes: []Node{{ID: "spec", Step: StepExplore, Kind: KindSpec, Status: NodeWaiting}}}); err != nil {
		t.Fatalf("SaveRound: %v", err)
	}
	r, err := LoadRound(made, 1)
	if err != nil || r.Until != StepPlan || len(r.Nodes) != 1 || r.Nodes[0].Kind != KindSpec {
		t.Fatalf("LoadRound = %+v, %v", r, err)
	}
}
