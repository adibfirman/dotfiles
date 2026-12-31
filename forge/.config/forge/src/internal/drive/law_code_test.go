package drive

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"forge/internal/store"
)

// secLawsText has one access law and one other law.
const secLawsText = "## Laws\n- draft-keeps-row | Draft file keeps its row | R1 | SEC\n- other-law | Another rule | R3\n\n## Tests\n- R2 | the name shows\n"

// toReviewWithLaw runs round 1 with the law draft-keeps-row up to the review node. The code task writes x.txt.
func (e *env) toReviewWithLaw() {
	e.t.Helper()
	e.config("true")
	e.toExploreWith(questionsTwoFacts)
	e.factDone(1, 1)
	e.factDone(1, 2)
	e.tick()
	e.writeSpec(specText)
	e.out("explore", "SUMMARY: spec written\nSTATUS: done\n")
	e.tick()
	e.writeLaws(oneLawText, "draft-keeps-row")
	e.out("laws", "SUMMARY: laws written\nSTATUS: done\n")
	e.tick()
	e.writeProof("draft-keeps-row", "VERDICT: PASS\nMUTATION: caught\nSUMMARY: proved\nSTATUS: done\n")
	e.tick()
	writeTo(e.t, e.run.PlanPath(e.latest().N), planText)
	e.out("plan", "SUMMARY: plan written\nSTATUS: done\n")
	e.tick()
	e.writeCode()
	e.out("code-t1", "SUMMARY: code written\nSTATUS: done\n")
	e.tick()
}

// reviewFailsWith writes the review text, runs one tick, and checks that the review try failed with the text.
func reviewFailsWith(t *testing.T, e *env, text, want string) {
	t.Helper()
	e.out("review", text)
	e.tick()
	if got := e.node("review").LastError; !strings.Contains(got, want) {
		t.Fatalf("last error = %q, want it to contain %q", got, want)
	}
	for _, n := range e.ag.nodesStarted() {
		if n == "commit-app" {
			t.Fatal("a commit started after a review that failed")
		}
	}
}

const reviewSkills = "SKILLS: technical, code-review\n## Risks\n- none\nCOMPARE: match\n"

// TestLawsInCodeMissingSectionFailsTry checks that a review with a law and no ## Laws in the code section fails.
func TestLawsInCodeMissingSectionFailsTry(t *testing.T) {
	e := newEnv(t, "auto")
	e.toReviewWithLaw()
	reviewFailsWith(t, e, reviewSkills+"VERDICT: pass\nSTATUS: done\n", "the review has no ## Laws in the code section")
}

// TestLawsInCodeFileMissingFailsTry checks that a named file that is not in the worktree fails the try.
func TestLawsInCodeFileMissingFailsTry(t *testing.T) {
	e := newEnv(t, "auto")
	e.toReviewWithLaw()
	reviewFailsWith(t, e, reviewSkills+"VERDICT: pass\n## Laws in the code\n- draft-keeps-row: gone.go:1 (the row)\n## Comments\n- none\nSTATUS: done\n",
		"laws in the code: draft-keeps-row names gone.go:1, and that file is not there")
}

// TestLawsInCodeLineBeyondEndFailsTry checks that a line number past the end of the file fails the try.
func TestLawsInCodeLineBeyondEndFailsTry(t *testing.T) {
	e := newEnv(t, "auto")
	e.toReviewWithLaw()
	reviewFailsWith(t, e, reviewSkills+"VERDICT: pass\n## Laws in the code\n- draft-keeps-row: x.txt:2 (the row)\n## Comments\n- none\nSTATUS: done\n",
		"laws in the code: draft-keeps-row names x.txt:2, and that file has only 1 lines")
}

// TestLawsInCodePathLeavesWorktreeFailsTry checks that a path with .. that leaves the worktree fails the try.
func TestLawsInCodePathLeavesWorktreeFailsTry(t *testing.T) {
	e := newEnv(t, "auto")
	e.toReviewWithLaw()
	reviewFailsWith(t, e, reviewSkills+"VERDICT: pass\n## Laws in the code\n- draft-keeps-row: ../x.txt:1 (the row)\n## Comments\n- none\nSTATUS: done\n",
		"laws in the code: draft-keeps-row names ../x.txt, and that path leaves the worktree")
}

// TestLawsInCodeNoneWithPassFailsTry checks that a law with no code needs the verdict fix.
func TestLawsInCodeNoneWithPassFailsTry(t *testing.T) {
	e := newEnv(t, "auto")
	e.toReviewWithLaw()
	reviewFailsWith(t, e, reviewSkills+"VERDICT: pass\n## Laws in the code\n- draft-keeps-row: none\n## Comments\n- none\nSTATUS: done\n",
		"a law has no code, so the verdict must be fix")
}

// TestLawsInCodeNoneWithFixStartsFixNode checks that a law with no code and the verdict fix starts the fix node.
func TestLawsInCodeNoneWithFixStartsFixNode(t *testing.T) {
	e := newEnv(t, "auto")
	e.toReviewWithLaw()
	e.out("review", reviewSkills+"VERDICT: fix\n## Must fix\n- laws/laws.md:3: no code keeps the law draft-keeps-row\n## Laws in the code\n- draft-keeps-row: none\n## Comments\n- none\nSTATUS: done\n")
	e.tick()
	if fix := e.ag.starts[len(e.ag.starts)-1]; fix.Node != "fix-review" || !strings.Contains(fix.Task, "no code keeps the law draft-keeps-row") {
		t.Fatalf("last start = %s, task:\n%s", fix.Node, fix.Task)
	}
}

// TestReportCoversLawsWithSec checks ## What the proofs cover: the limits, and the code that the review names for each law.
func TestReportCoversLawsWithSec(t *testing.T) {
	e := newEnv(t, "auto")
	e.writeLaws(secLawsText)
	writeTo(e.t, e.run.OutPath(1, "review"), "VERDICT: pass\nCOMPARE: match\n## Laws in the code\n- draft-keeps-row: x.txt:1 (the row is written)\n## Comments\n- none\n")
	out := buildReport(e.run, store.Round{N: 1})
	for _, want := range []string{
		"## What the proofs cover\n",
		"- A law is proved on a small model of the rules",
		"  - draft-keeps-row (SEC): x.txt:1\n",
		"  - other-law: not named\n",
		"- A test line is checked by the tests of the plan, not by a proof.\n",
		"- Behaviour that the spec does not name has no proof and no test line.\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("report lacks %q:\n%s", want, out)
		}
	}
}

// TestReportCoversNoLaw checks that a run with no law says so and keeps the last two lines.
func TestReportCoversNoLaw(t *testing.T) {
	e := newEnv(t, "auto")
	e.writeLaws("## Laws\n\n## Tests\n- R1 | the name shows\n")
	out := buildReport(e.run, store.Round{N: 1})
	if !strings.Contains(out, "## What the proofs cover\nThis run has no law.\n") {
		t.Fatalf("report lacks the no-law text:\n%s", out)
	}
	if strings.Contains(out, "A law is proved on a small model") {
		t.Errorf("report with no law still has the proof bullet:\n%s", out)
	}
	if !strings.Contains(out, "- A test line is checked by the tests of the plan, not by a proof.\n") {
		t.Errorf("report lacks the last two lines:\n%s", out)
	}
}

// wantLawPath returns the real path of a file that the test has made, for comparison with lawFilePath.
func wantLawPath(t *testing.T, path string) string {
	t.Helper()
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	return real
}

// TestLawFilePathWorkspace checks the paths of a run with two repos, A and B. Only A has changes in some cases.
// The paths are checked against the repos of the run, not against the repos with changes.
func TestLawFilePathWorkspace(t *testing.T) {
	base := t.TempDir()
	wtA := filepath.Join(base, "A")
	wtB := filepath.Join(base, "B")
	outside := filepath.Join(base, "outside", "secret.go")
	writeTo(t, filepath.Join(wtA, "src", "x.go"), "a\n")
	writeTo(t, filepath.Join(wtA, "src", "only-a.go"), "a\n")
	writeTo(t, filepath.Join(wtB, "src", "y.go"), "b\n")
	writeTo(t, filepath.Join(wtB, "src", "shared.go"), "b\n")
	writeTo(t, filepath.Join(wtA, "src", "shared.go"), "a\n")
	writeTo(t, outside, "secret\n")
	if err := os.Symlink(outside, filepath.Join(wtA, "link.go")); err != nil {
		t.Fatal(err)
	}
	run := store.Run{Repos: []store.Repo{{Name: "A", Worktree: wtA}, {Name: "B", Worktree: wtB}}}
	tests := []struct {
		name        string
		file        string
		want        string
		wantProblem string
	}{
		{name: "repo A with the name, the failing case", file: "A/src/x.go", want: filepath.Join(wtA, "src", "x.go")},
		{name: "code in repo B, which has no change", file: "B/src/y.go", want: filepath.Join(wtB, "src", "y.go")},
		{name: "no repo name, one repo has the file", file: "src/only-a.go", want: filepath.Join(wtA, "src", "only-a.go")},
		{name: "no repo name, two repos have the file", file: "src/shared.go", wantProblem: "the path does not start with the name of a repo of the run"},
		{name: "a repo that the run does not have", file: "zzz/src/x.go", wantProblem: "the path does not start with the name of a repo of the run"},
		{name: "absolute path inside a worktree of the run", file: filepath.Join(wtB, "src", "y.go"), want: filepath.Join(wtB, "src", "y.go")},
		{name: "absolute path outside", file: "/etc/hosts", wantProblem: "that path leaves the worktree"},
		{name: "dot dot", file: "../x.go", wantProblem: "that path leaves the worktree"},
		{name: "symbolic link out of the worktree", file: "A/link.go", wantProblem: "that path leaves the worktree"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, problem := lawFilePath(run, tt.file)
			if problem != tt.wantProblem {
				t.Fatalf("problem = %q, want %q", problem, tt.wantProblem)
			}
			if tt.want != "" && got != wantLawPath(t, tt.want) {
				t.Errorf("path = %q, want %q", got, wantLawPath(t, tt.want))
			}
		})
	}
}

// TestLawFilePathOneRepo checks the paths of a run with one repo, and of a run with no repo list.
func TestLawFilePathOneRepo(t *testing.T) {
	base := t.TempDir()
	wt := filepath.Join(base, "app")
	outside := filepath.Join(base, "outside", "secret.go")
	writeTo(t, filepath.Join(wt, "src", "a.go"), "a\n")
	writeTo(t, outside, "secret\n")
	if err := os.Symlink(outside, filepath.Join(wt, "link.go")); err != nil {
		t.Fatal(err)
	}
	run := store.Run{Repos: []store.Repo{{Name: "app", Worktree: wt}}}
	noList := store.Run{Worktree: wt}
	tests := []struct {
		name        string
		run         store.Run
		file        string
		want        string
		wantProblem string
	}{
		{name: "path from the worktree", run: run, file: "src/a.go", want: filepath.Join(wt, "src", "a.go")},
		{name: "repo name in front, file not there under it", run: run, file: "app/src/a.go", want: filepath.Join(wt, "src", "a.go")},
		{name: "path from the worktree, no repo list", run: noList, file: "src/a.go", want: filepath.Join(wt, "src", "a.go")},
		{name: "symbolic link out of the worktree", run: run, file: "link.go", wantProblem: "that path leaves the worktree"},
		{name: "dot dot", run: run, file: "../x.go", wantProblem: "that path leaves the worktree"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, problem := lawFilePath(tt.run, tt.file)
			if problem != tt.wantProblem {
				t.Fatalf("problem = %q, want %q", problem, tt.wantProblem)
			}
			if tt.want != "" && got != wantLawPath(t, tt.want) {
				t.Errorf("path = %q, want %q", got, wantLawPath(t, tt.want))
			}
		})
	}
}
