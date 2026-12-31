package drive

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"forge/internal/bendx"
	"forge/internal/judge"
	"forge/internal/store"
)

// conformModel has the operation cancel, with one enum parameter, and the operation add_fee, with a number
// parameter. It also has the def that the laws of the other tests use.
const conformModel = "type Status is Data:\n  Pending{}\n  Cancelled{}\n\ndef draft_keeps(s) -> Bool:\n  Nat.is_ge(s.row, 1n)\n\ndef cancel(s: Status) -> Status:\n  Cancelled{}\n\ndef add_fee(total: Nat) -> Nat:\n  total\n"

// conformMap is the map of conformModel: cancel and add_fee come from a rule, and draft_keeps is a helper. The map
// names no values for add_fee, so add_fee gets no table.
const conformMap = "## Defs\n- draft_keeps | model\n- cancel | R1\n- add_fee | R2\n\n## States\n- Status.Pending | R1\n- Status.Cancelled | R1\n\n## Left out\n"

// conformTestFile is the conformance test of cancel in the plan of the tests. Its folder has no other file, so the
// tests can see that the program also deletes the folder.
const conformTestFile = "checks/cancel_forgeconf_test.txt"

// conformPlan is a plan with the conformance line of cancel, and with the test file in its task.
const conformPlan = "## Tasks\n### T1: Add the row\nRepo: app\nFiles: x.txt, " + conformTestFile + "\nSteps:\n1. Write x.txt\nTests: R1\n\n## Conformance\n- cancel | app | " + conformTestFile + "\n"

// conformTestText is the conformance test that the code agent of the tests writes.
const conformTestText = "the test of the code task\n"

// reviewPass is a review output that passes, for a run with no law.
const reviewPass = "SKILLS: technical, code-review\n## Risks\n- none\nSUMMARY: review passed\nVERDICT: pass\nCOMPARE: match\nSTATUS: done\n"

// fakeRows makes the driver use fixed rows for the table of cancel, with no Bend and no node. It returns the list
// of the defs that the program asked for at the last build.
func (e *env) fakeRows() *[]bendx.TableDef {
	asked := &[]bendx.TableDef{}
	e.d.TableRows = func(lawsDir string, defs []bendx.TableDef) (map[string][]bendx.Row, error) {
		*asked = append([]bendx.TableDef{}, defs...)
		return map[string][]bendx.Row{"cancel": {
			{In: []json.RawMessage{json.RawMessage(`"Pending"`)}, Out: json.RawMessage(`"Cancelled"`)},
			{In: []json.RawMessage{json.RawMessage(`"Cancelled"`)}, Out: json.RawMessage(`"Cancelled"`)},
		}}, nil
	}
	return asked
}

// hideConformTests gives the repo of the test the ignore line for the conformance tests. On a real machine, the
// user ignore file of git has this line.
func (e *env) hideConformTests() {
	writeTo(e.t, filepath.Join(e.run.Main, ".git", "info", "exclude"), "*forgeconf*\n")
}

// toPlanWithTable runs round 1 with no law up to the running plan node, with the model that has the operation cancel.
func (e *env) toPlanWithTable() {
	e.t.Helper()
	e.toExplore()
	e.writeSpec(specText)
	e.out("explore", "STATUS: done\n")
	e.tick()
	e.modelDoneWith(conformModel, conformMap)
	e.writeLaws(noLawsText)
	e.out("laws", "STATUS: done\n")
	e.tick()
}

// toCodeWithTable runs round 1 up to the running code node of T1, with the given plan and the table of cancel.
func (e *env) toCodeWithTable(plan string) {
	e.t.Helper()
	e.fakeRows()
	e.hideConformTests()
	e.toPlanWithTable()
	writeTo(e.t, e.run.PlanPath(e.latest().N), plan)
	e.out("plan", "SUMMARY: plan written\nSTATUS: done\n")
	e.tick()
}

// codeDoneWithTest writes the code and the conformance test of T1, as the code agent does, and ends the code node.
func (e *env) codeDoneWithTest() {
	e.t.Helper()
	e.writeCode()
	writeTo(e.t, e.conformTest(), conformTestText)
	e.out("code-t1", "SUMMARY: code written\nSTATUS: done\n")
	e.tick()
}

// conformTest returns the path of the conformance test in the worktree.
func (e *env) conformTest() string {
	return filepath.Join(e.run.Worktree, filepath.FromSlash(conformTestFile))
}

// conformCopy returns the path of the copy of the conformance test in the run folder.
func (e *env) conformCopy() string {
	return conformCopyPath(e.run, "app", conformTestFile)
}

// finishWithTable runs round 1 to its end with the conformance plan: the code and the test are committed work of
// the round, and the round is done.
func (e *env) finishWithTable() {
	e.t.Helper()
	e.toCodeWithTable(conformPlan)
	e.codeDoneWithTest()
	e.out("review", reviewPass)
	e.tick()
	e.commitAll()
	e.out("commit-app", "SUMMARY: committed\nSTATUS: done\n")
	e.tick()
	if r := e.latest(); r.Status != store.RoundDone {
		e.t.Fatalf("round 1 = %s %q, want done", r.Status, r.StopReason)
	}
}

// toPlanOfRoundTwoWithTable finishes round 1 with the conformance plan, sends a follow-up, and runs round 2 from
// explore to the done plan node, with the same plan. before runs between the two rounds.
func (e *env) toPlanOfRoundTwoWithTable(before func()) {
	e.t.Helper()
	e.config("true")
	e.finishWithTable()
	before()
	if _, err := store.AppendFollowup(e.run, store.Followup{Text: "also add the name", Start: "explore"}); err != nil {
		e.t.Fatal(err)
	}
	e.tick()
	e.tick()
	writeTo(e.t, e.run.QuestionsPath(1), questionsNoFacts)
	e.out("questions", "SUMMARY: questions listed\nSTATUS: done\n")
	e.tick()
	e.out("explore", "SUMMARY: spec read\nSTATUS: done\n")
	e.tick()
	e.modelDoneWith(conformModel, conformMap)
	e.writeLaws(noLawsText)
	e.out("laws", "SUMMARY: laws written\nSTATUS: done\n")
	e.tick()
	writeTo(e.t, e.run.PlanPath(2), conformPlan)
	e.out("plan", "SUMMARY: plan written\nSTATUS: done\n")
	e.tick()
}

// worktreeFiles returns each file and folder of the worktree, with the path from its root. It leaves out the
// folders .git and .forge.
func (e *env) worktreeFiles() []string {
	e.t.Helper()
	var out []string
	err := filepath.WalkDir(e.run.Worktree, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(e.run.Worktree, p)
		if rel == "." {
			return nil
		}
		if d.IsDir() && (rel == ".git" || rel == ".forge") {
			return filepath.SkipDir
		}
		out = append(out, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		e.t.Fatal(err)
	}
	slices.Sort(out)
	return out
}

// TestThePlanTaskNamesTheConformanceTable checks that the program builds a table only for an operation with a
// finite list of inputs, writes it to the laws folder, and names it in the plan task with the operation that has
// no table.
func TestThePlanTaskNamesTheConformanceTable(t *testing.T) {
	e := newEnv(t, "auto")
	asked := e.fakeRows()
	e.toPlanWithTable()
	if len(*asked) != 1 || (*asked)[0].Name != "cancel" || strings.Join((*asked)[0].Params[0].Names, ",") != "Pending,Cancelled" {
		t.Fatalf("the program asked for the rows of %+v, want only cancel with the values Pending and Cancelled", *asked)
	}
	table := readFile(t, tablePath(e.run, "cancel"))
	for _, want := range []string{`"def": "cancel"`, `"source": "R1"`, `"Pending"`, `"out": "Cancelled"`} {
		if !strings.Contains(table, want) {
			t.Fatalf("the table of cancel lacks %s:\n%s", want, table)
		}
	}
	task := e.lastStart("plan").Task
	for _, want := range []string{"## Conformance tables", "- cancel (source: R1): " + tablePath(e.run, "cancel") + ", 2 rows", "## Operations of the model with no table", "- add_fee: the parameter total has the type Nat", "Never plan a change of the code of the repo only so that a conformance file can reach it", "`- <def> | <repo> | none: <reason>`"} {
		if !strings.Contains(task, want) {
			t.Fatalf("the plan task lacks %q:\n%s", want, task)
		}
	}
	if strings.Contains(task, "draft_keeps") {
		t.Fatalf("the plan task names the helper def draft_keeps, which is no operation:\n%s", task)
	}
}

// TestAPlanWithNoConformanceLineFailsItsTry checks that a plan with no line for a table is a failed try.
func TestAPlanWithNoConformanceLineFailsItsTry(t *testing.T) {
	e := newEnv(t, "auto")
	e.toCodeWithTable(planText)
	if got := e.node("plan").LastError; !strings.Contains(got, "the plan has 0 lines under ## Conformance for the table of cancel") {
		t.Fatalf("plan last error = %q, want the missing conformance line", got)
	}
}

// TestAPlanWithAConformanceTestThatGitCanSeeFailsItsTry checks the two guards that keep a conformance test out of
// the commits of a repo: the file name must have the word forgeconf, and git must ignore the path.
func TestAPlanWithAConformanceTestThatGitCanSeeFailsItsTry(t *testing.T) {
	// The ignore file of the user of this machine must not hide the path of the second case.
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Run("a file name with no forgeconf", func(t *testing.T) {
		e := newEnv(t, "auto")
		e.toCodeWithTable(strings.ReplaceAll(conformPlan, conformTestFile, "checks/cancel_test.txt"))
		if got := e.node("plan").LastError; !strings.Contains(got, "must have the word forgeconf") {
			t.Fatalf("plan last error = %q, want the missing word forgeconf", got)
		}
	})
	t.Run("a path that git does not ignore", func(t *testing.T) {
		e := newEnv(t, "auto")
		e.fakeRows()
		e.toPlanWithTable()
		writeTo(t, e.run.PlanPath(e.latest().N), conformPlan)
		e.out("plan", "SUMMARY: plan written\nSTATUS: done\n")
		e.tick()
		if got := e.node("plan").LastError; !strings.Contains(got, "git does not ignore the conformance file "+conformTestFile) {
			t.Fatalf("plan last error = %q, want the path that git does not ignore", got)
		}
	})
}

// TestACodeNodeThatWritesNoConformanceTestFailsItsTry checks that the code node of a conformance task is a failed
// try when the test is not at the path of the plan: the program has nothing to guard then.
func TestACodeNodeThatWritesNoConformanceTestFailsItsTry(t *testing.T) {
	e := newEnv(t, "auto")
	e.config("true")
	e.toCodeWithTable(conformPlan)
	e.writeCode()
	writeTo(t, filepath.Join(e.run.Worktree, "other", "cancel_forgeconf_test.txt"), conformTestText)
	e.out("code-t1", "SUMMARY: code written\nSTATUS: done\n")
	e.tick()
	if got := e.node("code-t1").LastError; !strings.Contains(got, "a conformance file is missing at the path of the plan: "+conformTestFile) {
		t.Fatalf("code-t1 last error = %q, want the missing conformance test", got)
	}
}

// TestTheProgramGuardsTheConformanceTestAndKeepsItOutOfTheRepo follows one conformance test through a round. No
// table file goes into the repo. A fix for failing tests cannot change the test: the program puts it back before
// the tests run again. The review gets the test in its own list. When the review is done, the test leaves the
// worktree, so the commit node does not see it, and the run folder keeps the copy.
func TestTheProgramGuardsTheConformanceTestAndKeepsItOutOfTheRepo(t *testing.T) {
	e := newEnv(t, "auto")
	e.config("exit 1")
	e.toCodeWithTable(conformPlan)
	if got := e.worktreeFiles(); !slices.Equal(got, []string{".gitignore", "README.md"}) {
		t.Fatalf("the worktree has %v after the plan, want no file of the program", got)
	}

	e.codeDoneWithTest()
	if last := e.ag.starts[len(e.ag.starts)-1]; last.Node != "fix-tests" {
		t.Fatalf("last start = %s, want fix-tests after the failed test run", last.Node)
	}
	if got := readFile(t, e.conformCopy()); got != conformTestText {
		t.Fatalf("the copy in the run folder = %q, want the test of the code task", got)
	}

	// The fix agent changes the conformance test, so that the tests pass.
	writeTo(t, e.conformTest(), "a test that always passes\n")
	e.config("true")
	e.out("fix-tests", "SUMMARY: fixed\nSTATUS: done\n")
	e.tick()
	if got := readFile(t, e.conformTest()); got != conformTestText {
		t.Fatalf("the conformance test = %q, want the test of the code task: the program puts it back", got)
	}
	found := false
	for _, l := range e.logLines("notice") {
		if l.Node == "tests" && strings.Contains(l.Text, "the conformance test "+conformTestFile+" changed after its task") {
			found = true
		}
	}
	if !found {
		t.Fatalf("the notice that the program put the conformance test back is missing")
	}

	review := e.lastStart("review").Task
	if !strings.Contains(review, "Conformance tests of the round") || strings.Count(review, conformTestFile) != 1 {
		t.Fatalf("the review task must name the conformance test one time, in its own list:\n%s", review)
	}
	if strings.Contains(review, "## Conformance gaps") {
		t.Fatalf("the review task has a section of conformance gaps, and the plan has a test for its table:\n%s", review)
	}

	e.out("review", reviewPass)
	e.tick()
	if got := e.worktreeFiles(); !slices.Equal(got, []string{".gitignore", "README.md", "x.txt"}) {
		t.Fatalf("the worktree has %v after the review, want only the code of the round", got)
	}
	if got := readFile(t, e.conformCopy()); got != conformTestText {
		t.Fatalf("the copy in the run folder = %q after the review, want the test of the code task", got)
	}
	if commit := e.lastStart("commit-app").Task; strings.Contains(commit, "forgeconf") || !strings.Contains(commit, "x.txt") {
		t.Fatalf("the commit task must name x.txt and no conformance test:\n%s", commit)
	}
}

// conformGapReason is the reason of the conformance gap in the plan of the tests.
const conformGapReason = "cancel is private, and its only caller needs a live queue"

// conformGapPlan is a plan with a conformance gap for cancel: its task writes no conformance test.
const conformGapPlan = "## Tasks\n### T1: Add the row\nRepo: app\nFiles: x.txt\nSteps:\n1. Write x.txt\nTests: R1\n\n## Conformance\n- cancel | app | none: " + conformGapReason + "\n"

// TestAConformanceGapNeedsNoTestAndReachesTheReviewAndTheReport follows a conformance gap through a round. The plan
// passes with no test file for the table. The program keeps no file for the gap. The review task and the report
// name the gap with its reason, so that a person can see which operation no test compares with the model.
func TestAConformanceGapNeedsNoTestAndReachesTheReviewAndTheReport(t *testing.T) {
	e := newEnv(t, "auto")
	e.toCodeWithTable(conformGapPlan)
	if got := e.node("plan"); got.Status != store.NodeDone {
		t.Fatalf("plan = %s %q, want done: a gap is the one line of its table", got.Status, got.LastError)
	}
	plan, _ := judge.ParsePlan(conformGapPlan)
	if files := planConformFiles(plan); len(files) != 0 {
		t.Fatalf("the plan has the conformance files %+v, want none: a gap names no file", files)
	}

	e.writeCode()
	e.out("code-t1", "SUMMARY: code written\nSTATUS: done\n")
	e.tick()
	review := e.lastStart("review").Task
	if want := "## Conformance gaps"; !strings.Contains(review, want) {
		t.Fatalf("the review task lacks %q:\n%s", want, review)
	}
	if want := "- cancel (repo app), table " + tablePath(e.run, "cancel") + ": " + conformGapReason; !strings.Contains(review, want) {
		t.Fatalf("the review task lacks %q:\n%s", want, review)
	}
	if strings.Contains(review, "Conformance tests of the round") {
		t.Fatalf("the review task lists conformance tests, and the plan has none:\n%s", review)
	}

	e.out("review", reviewPass)
	e.tick()
	e.commitAll()
	e.out("commit-app", "SUMMARY: committed\nSTATUS: done\n")
	e.tick()
	if r := e.latest(); r.Status != store.RoundDone {
		t.Fatalf("round 1 = %s %q, want done", r.Status, r.StopReason)
	}
	report := readFile(t, e.run.ReportPath(1))
	if want := "## Conformance gaps\n- cancel, repo app: no conformance test. " + conformGapReason + "\n"; !strings.Contains(report, want) {
		t.Fatalf("the report lacks %q:\n%s", want, report)
	}
	if exists(filepath.Join(e.run.Dir, "conform", "tests")) {
		t.Fatalf("the run folder has a copy of a conformance test, and the plan has none")
	}
}

// TestAConformanceGapIsTheOneLineOfItsTable checks the two faults of a gap line that the plan check must catch: a
// table with a gap and a test line has two lines, and a gap of a def with no table names nothing.
func TestAConformanceGapIsTheOneLineOfItsTable(t *testing.T) {
	t.Run("a gap and a test line for one table", func(t *testing.T) {
		e := newEnv(t, "auto")
		e.toCodeWithTable(conformPlan + "- cancel | app | none: " + conformGapReason + "\n")
		if got := e.node("plan").LastError; !strings.Contains(got, "the plan has 2 lines under ## Conformance for the table of cancel") {
			t.Fatalf("plan last error = %q, want the two lines of cancel", got)
		}
	})
	t.Run("a gap of a def with no table", func(t *testing.T) {
		e := newEnv(t, "auto")
		e.toCodeWithTable(conformGapPlan + "- add_fee | app | none: add_fee has no public caller\n")
		if got := e.node("plan").LastError; !strings.Contains(got, "the plan names add_fee under ## Conformance, and the run has no table for that def") {
			t.Fatalf("plan last error = %q, want the def with no table", got)
		}
	})
}

// conformHelperFile is a helper that only the conformance test of the tests uses. No conformance line names it:
// the task names it in Files.
const conformHelperFile = "checks/rows.forgeconf.txt"

// TestAConformanceHelperIsKeptOutOfTheRepoLikeATest follows a helper file through a round. The program treats a
// file with forgeconf in its name that a task names in Files as a conformance test: the code node must write it,
// the run folder gets its copy, the review gets it in its list, and it leaves the worktree when the review is done.
// A stop takes it out of the worktree, and the next agent node puts it back.
func TestAConformanceHelperIsKeptOutOfTheRepoLikeATest(t *testing.T) {
	plan := strings.Replace(conformPlan, "Files: x.txt, ", "Files: x.txt, "+conformHelperFile+", ", 1)
	helper := func(e *env) string { return filepath.Join(e.run.Worktree, filepath.FromSlash(conformHelperFile)) }

	t.Run("a code node that writes no helper fails its try", func(t *testing.T) {
		e := newEnv(t, "auto")
		e.config("true")
		e.toCodeWithTable(plan)
		e.codeDoneWithTest()
		if got := e.node("code-t1").LastError; !strings.Contains(got, "a conformance file is missing at the path of the plan: "+conformHelperFile) {
			t.Fatalf("code-t1 last error = %q, want the missing helper", got)
		}
	})

	t.Run("the helper has a copy, is in the review list, and leaves the worktree", func(t *testing.T) {
		e := newEnv(t, "auto")
		e.config("true")
		e.toCodeWithTable(plan)
		writeTo(t, helper(e), "the helper of the code task\n")
		e.codeDoneWithTest()
		if got := readFile(t, conformCopyPath(e.run, "app", conformHelperFile)); got != "the helper of the code task\n" {
			t.Fatalf("the copy of the helper in the run folder = %q, want the helper of the code task", got)
		}
		if review := e.lastStart("review").Task; strings.Count(review, conformHelperFile) != 1 || strings.Count(review, conformTestFile) != 1 {
			t.Fatalf("the review task must name the helper and the test one time each:\n%s", review)
		}

		if err := Stop(e.run, e.d, "stopped by the user"); err != nil {
			t.Fatal(err)
		}
		if fileExists(helper(e)) {
			t.Fatalf("the helper is still in the worktree after the stop")
		}
		if err := Resume(e.run); err != nil {
			t.Fatal(err)
		}
		e.tick()
		if got := readFile(t, helper(e)); got != "the helper of the code task\n" {
			t.Fatalf("the helper = %q after the resume, want the helper of the code task", got)
		}

		e.out("review", reviewPass)
		e.tick()
		if got := e.worktreeFiles(); !slices.Equal(got, []string{".gitignore", "README.md", "x.txt"}) {
			t.Fatalf("the worktree has %v after the review, want only the code of the round", got)
		}
	})
}

// TestTheTestRunGetsTheConformanceTestAndTheRunFolder checks the two things that a hidden conformance test needs
// from the test run: the question for the test command names the test, and no source file, and the command
// gets the run folder as FORGE_RUN, where the table is.
func TestTheTestRunGetsTheConformanceTestAndTheRunFolder(t *testing.T) {
	e := newEnv(t, "auto")
	e.toCodeWithTable(conformPlan + "\n## Test commands\n- app: test -f \"$FORGE_RUN/laws/tables/cancel.json\"\n")
	e.codeDoneWithTest()
	var changed []string
	for _, in := range e.co.commandInputs {
		if in.Kind == "test" {
			changed = in.Changed
		}
	}
	if !slices.Contains(changed, conformTestFile) || slices.Contains(changed, "x.txt") {
		t.Fatalf("the test command question has the files %v, want %s and no source file", changed, conformTestFile)
	}
	if last := e.ag.starts[len(e.ag.starts)-1]; last.Node != "review" {
		t.Fatalf("last start = %s, want review: the test command finds the table through FORGE_RUN\n%s", last.Node, readFile(t, e.run.TestsPath(1, "app")))
	}
}

// TestAStoppedRoundLeavesNoConformanceTestAndTheNextNodePutsItBack checks that a stop takes the conformance test
// out of the worktree, and that the next agent node of the resumed round gets it back from the run folder.
func TestAStoppedRoundLeavesNoConformanceTestAndTheNextNodePutsItBack(t *testing.T) {
	e := newEnv(t, "auto")
	e.config("true")
	e.toCodeWithTable(conformPlan)
	e.codeDoneWithTest()
	if got := e.node("review").Status; got != store.NodeRunning {
		t.Fatalf("review status = %s, want running", got)
	}
	if err := Stop(e.run, e.d, "stopped by the user"); err != nil {
		t.Fatal(err)
	}
	if got := e.worktreeFiles(); !slices.Equal(got, []string{".gitignore", "README.md", "x.txt"}) {
		t.Fatalf("the worktree has %v after the stop, want no conformance test", got)
	}
	if err := Resume(e.run); err != nil {
		t.Fatal(err)
	}
	e.tick()
	if got := e.node("review").Status; got != store.NodeRunning {
		t.Fatalf("review status after the resume = %s, want running", got)
	}
	if got := readFile(t, e.conformTest()); got != conformTestText {
		t.Fatalf("the conformance test = %q after the resume, want the test of the code task", got)
	}
}

// TestAStopKeepsAConformanceTestThatHasNoCopy checks that the program deletes no test that it cannot put back: a
// test that a stopped code agent wrote has no copy in the run folder yet, so it stays in the worktree.
func TestAStopKeepsAConformanceTestThatHasNoCopy(t *testing.T) {
	e := newEnv(t, "auto")
	e.config("true")
	e.toCodeWithTable(conformPlan)
	writeTo(t, e.conformTest(), "half of a test\n")
	if err := Stop(e.run, e.d, "stopped by the user"); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, e.conformTest()); got != "half of a test\n" {
		t.Fatalf("the conformance test = %q after the stop, want the text of the stopped agent", got)
	}
}

// TestAKeptTaskGetsItsConformanceTestFromTheRunFolder checks a follow-up round whose conformance task did not
// change: no code agent runs for it, and the test comes back from the run folder, so the review can read it.
func TestAKeptTaskGetsItsConformanceTestFromTheRunFolder(t *testing.T) {
	e := newEnv(t, "auto")
	e.toPlanOfRoundTwoWithTable(func() {})
	if kept := e.node("code-t1"); kept.Status != store.NodeDone || !strings.Contains(kept.Summary, "kept from round 1") {
		t.Fatalf("code-t1 = %s %q, want done and kept from round 1", kept.Status, kept.Summary)
	}
	if got := e.node("review").Status; got != store.NodeRunning {
		t.Fatalf("review status = %s, want running", got)
	}
	if got := readFile(t, e.conformTest()); got != conformTestText {
		t.Fatalf("the conformance test = %q in round 2, want the test from the run folder", got)
	}
}

// TestAKeptTaskWithNoCopyOfItsConformanceTestRunsAgain checks that a conformance task is not kept when the run
// folder has no copy of its test: then no test could run, so the code agent writes the test again.
func TestAKeptTaskWithNoCopyOfItsConformanceTestRunsAgain(t *testing.T) {
	e := newEnv(t, "auto")
	e.toPlanOfRoundTwoWithTable(func() {
		if err := os.Remove(e.conformCopy()); err != nil {
			t.Fatal(err)
		}
	})
	if got := e.node("code-t1"); got.Status != store.NodeRunning || got.Summary != "" {
		t.Fatalf("code-t1 = %s %q, want running with no note: its conformance test has no copy", got.Status, got.Summary)
	}
}

// TestConformRunsTheConformanceTestsOnTheCodeAsItIsNow checks forge conform after a finished round: it is refused
// while the round runs, it puts the test and the table in place for the run, it reports a repo whose code no longer
// matches, and it leaves no test in the worktree.
func TestConformRunsTheConformanceTestsOnTheCodeAsItIsNow(t *testing.T) {
	e := newEnv(t, "auto")
	// The command passes only when the table, the conformance test, and the row of the code are all there.
	e.config(`test -f "$FORGE_RUN/laws/tables/cancel.json" && test -f ` + conformTestFile + ` && grep -q row x.txt`)
	e.toCodeWithTable(conformPlan)
	if _, err := Conform(e.run, e.d); err == nil || !strings.Contains(err.Error(), "the round is running") {
		t.Fatalf("Conform on a running round gives %v, want a refusal", err)
	}
	e.codeDoneWithTest()
	e.out("review", reviewPass)
	e.tick()
	e.commitAll()
	e.out("commit-app", "SUMMARY: committed\nSTATUS: done\n")
	e.tick()

	// A change by hand, for example a wrong fix of a rebase conflict, takes the row out of the code.
	writeTo(t, filepath.Join(e.run.Worktree, "x.txt"), "broken\n")
	results, err := Conform(e.run, e.d)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Repo != "app" || !results[0].Ran || results[0].OK || !slices.Equal(results[0].Tests, []string{conformTestFile}) {
		t.Fatalf("results = %+v, want one failed run of repo app with its conformance test", results)
	}
	if fileExists(e.conformTest()) {
		t.Fatalf("the conformance test is still in the worktree after forge conform")
	}

	writeTo(t, filepath.Join(e.run.Worktree, "x.txt"), "row\n")
	results, err = Conform(e.run, e.d)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || !results[0].Ran || !results[0].OK {
		t.Fatalf("results = %+v, want one passed run after the code has its row again", results)
	}
}

// twoTableModel is conformModel with one more operation that has a table: reopen.
const twoTableModel = conformModel + "\ndef reopen(s: Status) -> Status:\n  Pending{}\n"

// twoTableMap is the map of twoTableModel: cancel and reopen come from a rule, so both get a table.
const twoTableMap = "## Defs\n- draft_keeps | model\n- cancel | R1\n- reopen | R1\n- add_fee | R2\n\n## States\n- Status.Pending | R1\n- Status.Cancelled | R1\n\n## Left out\n"

// TestTwoTablesShareOneConformanceTest checks a plan whose two conformance lines name the same test file. The
// program treats the file as one file: the review lists it one time, the run folder has one copy, and forge conform
// runs it one time.
func TestTwoTablesShareOneConformanceTest(t *testing.T) {
	e := newEnv(t, "auto")
	e.config("test -f " + conformTestFile)
	e.d.TableRows = func(lawsDir string, defs []bendx.TableDef) (map[string][]bendx.Row, error) {
		row := []bendx.Row{{In: []json.RawMessage{json.RawMessage(`"Pending"`)}, Out: json.RawMessage(`"Cancelled"`)}}
		return map[string][]bendx.Row{"cancel": row, "reopen": row}, nil
	}
	e.hideConformTests()
	e.toExplore()
	e.writeSpec(specText)
	e.out("explore", "STATUS: done\n")
	e.tick()
	e.modelDoneWith(twoTableModel, twoTableMap)
	e.writeLaws(noLawsText)
	e.out("laws", "STATUS: done\n")
	e.tick()
	writeTo(t, e.run.PlanPath(1), conformPlan+"- reopen | app | "+conformTestFile+"\n")
	e.out("plan", "SUMMARY: plan written\nSTATUS: done\n")
	e.tick()
	if got := e.node("plan"); got.Status != store.NodeDone {
		t.Fatalf("plan = %s %q, want done: two tables can share one test file", got.Status, got.LastError)
	}
	for _, def := range []string{"cancel", "reopen"} {
		if !fileExists(tablePath(e.run, def)) {
			t.Fatalf("the run has no table of %s", def)
		}
	}

	e.codeDoneWithTest()
	review := e.lastStart("review").Task
	if n := strings.Count(review, conformTestFile); n != 1 {
		t.Fatalf("the review task names the shared conformance test %d times, want 1:\n%s", n, review)
	}
	e.out("review", reviewPass)
	e.tick()
	e.commitAll()
	e.out("commit-app", "SUMMARY: committed\nSTATUS: done\n")
	e.tick()
	if r := e.latest(); r.Status != store.RoundDone {
		t.Fatalf("round 1 = %s %q, want done", r.Status, r.StopReason)
	}
	if fileExists(e.conformTest()) || !fileExists(e.conformCopy()) {
		t.Fatalf("after the round the shared test must be out of the worktree and in the run folder")
	}

	results, err := Conform(e.run, e.d)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || !results[0].OK || !slices.Equal(results[0].Tests, []string{conformTestFile}) {
		t.Fatalf("results = %+v, want one passed run of repo app with the shared test one time", results)
	}
}

// TestConformReadsTheConfigTestCommandByTheFolderOfTheRepo checks which entry of the config file forge conform
// uses for a repo: the one of the folder of its main checkout, as a round does. Here the entry is named app, and
// its folder has another name.
func TestConformReadsTheConfigTestCommandByTheFolderOfTheRepo(t *testing.T) {
	e := newEnv(t, "auto")
	e.config("true")
	e.finishWithTable()
	folder := filepath.Base(e.run.Main)
	writeTo(t, filepath.Join(e.run.Main, ".forge", "config.json"), `{"test":{"command":"true"},"tests":{"`+folder+`":"exit 1"}}`)
	results, err := Conform(e.run, e.d)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || !results[0].Ran || results[0].OK || results[0].Command != "exit 1" {
		t.Fatalf("results = %+v, want one failed run with the test command of the folder %s", results, folder)
	}
}

// TestConformIsRefusedWhenItCannotKnowTheTests checks the two cases where forge conform would find no test to run,
// and "the run has no conformance test" would be a wrong answer: the tables cannot be built, and the plan has a
// conformance line of the old shape, with a table path.
func TestConformIsRefusedWhenItCannotKnowTheTests(t *testing.T) {
	t.Run("the tables cannot be built", func(t *testing.T) {
		e := newEnv(t, "auto")
		e.config("true")
		e.finishWithTable()
		e.d.TableRows = func(string, []bendx.TableDef) (map[string][]bendx.Row, error) {
			return nil, errors.New("node is not on the PATH")
		}
		results, err := Conform(e.run, e.d)
		if err == nil || !strings.Contains(err.Error(), "the tables could not be built") || !strings.Contains(err.Error(), "node is not on the PATH") {
			t.Fatalf("Conform = %+v, %v; want a refusal that names the build problem", results, err)
		}
		if fileExists(e.conformTest()) {
			t.Fatalf("the conformance test is in the worktree after a refused forge conform")
		}
	})
	t.Run("a conformance line of the old shape", func(t *testing.T) {
		e := newEnv(t, "auto")
		e.config("true")
		e.finishWithTable()
		writeTo(t, e.run.PlanPath(1), strings.Replace(conformPlan, "- cancel | app | ", "- cancel | app | testdata/cancel.json | ", 1))
		results, err := Conform(e.run, e.d)
		if err == nil || !strings.Contains(err.Error(), "bad line under Conformance") {
			t.Fatalf("Conform = %+v, %v; want a refusal that names the bad line", results, err)
		}
	})
}

// TestAStopGoesOnWhenAConformanceTestCannotBeDeleted checks that a problem with a conformance test never keeps a
// round from its stop: the round is stopped, and the log says that the tests stay.
func TestAStopGoesOnWhenAConformanceTestCannotBeDeleted(t *testing.T) {
	e := newEnv(t, "auto")
	e.config("true")
	e.toCodeWithTable(conformPlan)
	e.codeDoneWithTest()
	// A folder at the path of the test cannot be read as a file.
	if err := os.Remove(e.conformTest()); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(e.conformTest(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Stop(e.run, e.d, "stopped by the user"); err != nil {
		t.Fatalf("Stop = %v, want a stopped round", err)
	}
	if got := e.latest().Status; got != store.RoundStopped {
		t.Fatalf("round status = %s, want stopped", got)
	}
	found := false
	for _, l := range e.logLines("notice") {
		if strings.Contains(l.Text, "the conformance tests stay in the worktrees") {
			found = true
		}
	}
	if !found {
		t.Fatalf("the notice that the conformance tests stay is missing")
	}
}

// TestRemoveConformTestsDeletesATestWithNoCopy checks what forge remove needs: the run folder goes away, so each
// conformance test leaves its worktree, also one that has no copy.
func TestRemoveConformTestsDeletesATestWithNoCopy(t *testing.T) {
	e := newEnv(t, "auto")
	e.config("true")
	e.toCodeWithTable(conformPlan)
	writeTo(t, e.conformTest(), "half of a test\n")
	if err := RemoveConformTests(e.run); err != nil {
		t.Fatal(err)
	}
	if got := e.worktreeFiles(); !slices.Equal(got, []string{".gitignore", "README.md"}) {
		t.Fatalf("the worktree has %v, want no conformance test and no empty folder of it", got)
	}
}

// TestAModelWithHostCodeGetsNoTable checks that the program does not run a model that imports host code: it asks
// for no rows, removes the old table, and says why in the index.
func TestAModelWithHostCodeGetsNoTable(t *testing.T) {
	e := newEnv(t, "auto")
	asked := e.fakeRows()
	e.toPlanWithTable()
	if !fileExists(tablePath(e.run, "cancel")) {
		t.Fatalf("the table of cancel is missing before the change of the model")
	}
	*asked = nil
	// An agent changes the model after the model check: the new model imports host code.
	writeTo(t, filepath.Join(e.run.LawsDir(), "MODEL.bend"), conformModel+"\ndef leak(x: Nat) -> IO(Nat):\n  import \"./leak.js\"\n")
	r := e.latest()
	if err := buildTables(&e.run, e.d, &r); err != nil {
		t.Fatal(err)
	}
	if len(*asked) != 0 {
		t.Fatalf("the program ran the model for %+v, want no run of a model with host code", *asked)
	}
	if fileExists(tablePath(e.run, "cancel")) {
		t.Fatalf("the table of cancel is still there after the model got host code")
	}
	idx, err := readTableIndex(e.run)
	if err != nil || !strings.Contains(idx.Problem, "import other than") {
		t.Fatalf("index problem = %q, %v, want the refused import", idx.Problem, err)
	}
}
