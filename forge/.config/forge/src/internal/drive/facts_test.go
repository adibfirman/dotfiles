package drive

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"forge/internal/judge"
	"forge/internal/store"
)

// factRun makes a run with one repo. Git tracks README.md, app/a.go, and vendor/lib.go, and it does not track
// lib/gen.go. The project config names vendor as code from outside. The run folder has one reference.
func factRun(t *testing.T) store.Run {
	t.Helper()
	e := newEnv(t, "auto")
	root := e.run.Worktree
	writeTo(t, filepath.Join(root, "app", "a.go"), "package app\n")
	writeTo(t, filepath.Join(root, "vendor", "lib.go"), "package lib\n")
	e.commitAll()
	writeTo(t, filepath.Join(root, "lib", "gen.go"), "package lib\n")
	writeTo(t, filepath.Join(e.run.Dir, "refs", "01-ticket.md"), "ticket\n")
	writeTo(t, filepath.Join(e.run.Main, ".forge", "config.json"), `{"outside":["vendor"]}`)
	return e.run
}

// oneFact returns a spec with the one fact F1 and this REF.
func oneFact(ref string) string {
	return "# S\n## Facts\n- F1: x. REF: " + ref + "\n## Rules\nR1: y\n"
}

// TestLabelFactsBySource checks the label of each kind of source, and that the most strict source wins.
func TestLabelFactsBySource(t *testing.T) {
	run := factRun(t)
	head := gitOut(t, run.Worktree, "rev-parse", "HEAD")
	tests := []struct {
		name string
		ref  string
		want string
	}{
		{"files in git", "app/a.go:1; README.md:1", judge.LabelOwn},
		{"a path with the name of the repo", "app/app/a.go:1", judge.LabelOwn},
		{"an absolute path in the worktree", filepath.Join(run.Worktree, "app", "a.go") + ":1", judge.LabelOwn},
		{"a commit of the repo", "commit " + head[:10], judge.LabelOwn},
		{"a file in git and a ticket", "app/a.go:1; ticket TEST-1", judge.LabelOutside},
		{"a ticket and a file in git", "ticket TEST-1; app/a.go:1", judge.LabelOutside},
		{"a file that git does not track", "lib/gen.go:1", judge.LabelOutside},
		{"a folder that the config names", "vendor/lib.go:1", judge.LabelOutside},
		{"a reference of the run", "refs/01-ticket.md", judge.LabelOutside},
		{"a link", "https://example.com/a", judge.LabelOutside},
		{"no source", "none: searched the code", judge.LabelUnknown},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			labels, problems, err := labelFacts(run, oneFact(tt.ref))
			if err != nil || len(problems) != 0 {
				t.Fatalf("problems = %q, err = %v, want neither", problems, err)
			}
			if labels["F1"] != tt.want {
				t.Fatalf("label = %q, want %q", labels["F1"], tt.want)
			}
		})
	}
}

// TestLabelFactsRefusesASourceThatIsNotThere checks that a source that the program cannot find is a problem of the
// spec and never a label in silence.
func TestLabelFactsRefusesASourceThatIsNotThere(t *testing.T) {
	run := factRun(t)
	for ref, want := range map[string]string{
		"app/b.go:1":                         "fact F1: app/b.go is not there",
		"a.go:1":                             "fact F1: a.go is not there",
		"app/":                               "fact F1: app/ is not there",
		"../app/a.go:1":                      "fact F1: ../app/a.go leaves the repo",
		"commit 0123456789":                  "fact F1: commit 0123456789 is in no repo of the run",
		"app/a.go:1; app/missing.go:2":       "fact F1: app/missing.go is not there",
		"app/missing.go:2; app/missing.go:9": "fact F1: app/missing.go is not there",
	} {
		_, problems, err := labelFacts(run, oneFact(ref))
		if err != nil || len(problems) != 1 || !strings.Contains(problems[0], want) {
			t.Errorf("REF %s: problems = %q, err = %v, want one with %q", ref, problems, err, want)
		}
	}
}

// TestLabelFactsWithTwoRepos checks that the name of the repo picks the repo, and that a path that is in both repos
// gets the most strict label of the two without it.
func TestLabelFactsWithTwoRepos(t *testing.T) {
	run := newEnv(t, "auto").run
	site := newEnv(t, "auto").run
	run.Repos = append(run.Repos, store.Repo{Name: "site", Path: site.Main, Worktree: site.Main})
	labels, problems, err := labelFacts(run, oneFact("site/README.md:1; app/README.md:1"))
	if err != nil || len(problems) != 0 || labels["F1"] != judge.LabelOwn {
		t.Fatalf("labels = %v, problems = %q, err = %v, want own", labels, problems, err)
	}
	labels, problems, err = labelFacts(run, oneFact("README.md:1"))
	if err != nil || len(problems) != 0 || labels["F1"] != judge.LabelOwn {
		t.Fatalf("labels = %v, problems = %q, err = %v, want own from both repos", labels, problems, err)
	}
	writeTo(t, filepath.Join(run.Main, ".forge", "config.json"), `{"outside":["site/README.md"]}`)
	labels, problems, err = labelFacts(run, oneFact("README.md:1"))
	if err != nil || len(problems) != 0 || labels["F1"] != judge.LabelOutside {
		t.Fatalf("labels = %v, problems = %q, err = %v, want outside from one of the two repos", labels, problems, err)
	}
}

// TestLabelFactsInAWorkspaceWithNoRepoYet checks that the repo folders of the workspace count before the plan adds a
// repo to the run, and that they do not count after that.
func TestLabelFactsInAWorkspaceWithNoRepoYet(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"site", "api"} {
		dir := filepath.Join(root, name)
		writeTo(t, filepath.Join(dir, "main.go"), "package main\n")
		gitRun(t, dir, "init", "-q", "-b", "main")
		gitRun(t, dir, "add", "-A")
		gitRun(t, dir, "commit", "-q", "-m", "init")
	}
	run := store.Run{Mode: "workspace", Main: root, Worktree: root, Dir: filepath.Join(root, ".forge", "runs", "r")}
	if labels, problems, err := labelFacts(run, oneFact("api/main.go:1")); err != nil || len(problems) != 0 || labels["F1"] != judge.LabelOwn {
		t.Fatalf("no repo yet: labels = %v, problems = %q, err = %v, want own", labels, problems, err)
	}
	site := filepath.Join(root, "site")
	run.Repos = []store.Repo{{Name: "site", Path: site, Worktree: site}}
	if labels, problems, err := labelFacts(run, oneFact("api/main.go:1")); err != nil || len(problems) != 0 || labels["F1"] != judge.LabelOutside {
		t.Fatalf("with a repo: labels = %v, problems = %q, err = %v, want outside for another repo", labels, problems, err)
	}
}

// TestSaveFactLabelsNeverLowers checks that a raised fact stays outside when its sources say own, that a fact that got
// a source is not unknown any more, and that a fact that left the spec leaves the file.
func TestSaveFactLabelsNeverLowers(t *testing.T) {
	run := newEnv(t, "auto").run
	save := func(labels map[string]string) {
		t.Helper()
		if err := saveFactLabels(run, labels); err != nil {
			t.Fatal(err)
		}
	}
	save(map[string]string{"F1": judge.LabelOwn, "F2": judge.LabelUnknown, "F3": judge.LabelOwn})
	if err := raiseFactLabels(run, []judge.Item{{ID: "F1", Text: "a library does it"}}, "the audit"); err != nil {
		t.Fatal(err)
	}
	save(map[string]string{"F1": judge.LabelOwn, "F2": judge.LabelOwn})
	labels, known, err := loadFactLabels(run)
	if err != nil || !known {
		t.Fatalf("known = %v, err = %v", known, err)
	}
	if got := labels["F1"]; got != (factRecord{Label: judge.LabelOutside, Raised: "the audit: a library does it"}) {
		t.Errorf("F1 = %+v, want outside, raised by the audit", got)
	}
	if got := labels["F2"].Label; got != judge.LabelOwn {
		t.Errorf("F2 = %s, want own after it got a source", got)
	}
	if _, ok := labels["F3"]; ok {
		t.Error("F3 is still in the file and not in the spec")
	}
}

// TestFactPlaceProblems checks which line of laws.md is enough for each label.
func TestFactPlaceProblems(t *testing.T) {
	law := "## Laws\n- draft-keeps-row | Draft file keeps its row | R1, F2, F3 | STATE\n"
	tests := []struct {
		name string
		laws string
		want []string
	}{
		{"no line", "## Laws\n- none\n", []string{"fact F2 comes from outside and has no line", "fact F3 has no source and no line"}},
		{"a law is enough for outside only", law, []string{"fact F3 has no source and no line"}},
		{"a test line with a rule and a fact", law + "\n## Tests\n- R2, F3 | the limit holds\n", nil},
		{"risk lines", "## Laws\n- none\n\n## Risks\n- F2 | old rows show\n- F3 | the draft is cut\n", nil},
		{"a fact that is not in the spec", law + "\n## Tests\n- F3 | the limit holds\n- F10 | x\n", []string{"laws.md names fact F10, and SPEC.md has no such fact"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			run := newEnv(t, "auto").run
			writeTo(t, lawsMdPath(run), tt.laws)
			laws, lines, problems, err := lawsAndTests(run)
			if err != nil || len(problems) != 0 {
				t.Fatalf("laws.md: problems = %q, err = %v", problems, err)
			}
			if got, err := factPlaceProblems(run, laws, lines); err != nil || len(got) != 0 {
				t.Fatalf("a run with no labels: problems = %q, err = %v, want neither", got, err)
			}
			if err := saveFactLabels(run, map[string]string{"F1": judge.LabelOwn, "F2": judge.LabelOutside, "F3": judge.LabelUnknown}); err != nil {
				t.Fatal(err)
			}
			got, err := factPlaceProblems(run, laws, lines)
			if err != nil || len(got) != len(tt.want) {
				t.Fatalf("problems = %q, err = %v, want %q", got, err, tt.want)
			}
			for i, want := range tt.want {
				if !strings.Contains(got[i], want) {
					t.Errorf("problem %d = %q, want %q", i, got[i], want)
				}
			}
		})
	}
}

// TestFactIDsAreInTheOrderOfTheirNumbers checks that F10 comes after F2.
func TestFactIDsAreInTheOrderOfTheirNumbers(t *testing.T) {
	got := factIDs(map[string]factRecord{"F10": {}, "F2": {}, "F1": {}})
	if !slices.Equal(got, []string{"F1", "F2", "F10"}) {
		t.Fatalf("ids = %v", got)
	}
}
