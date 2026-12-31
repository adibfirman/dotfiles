package drive

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"forge/internal/coord"
	"forge/internal/store"
)

// configChecks writes .forge/config.json with a test command that passes, and with these check commands. An empty
// command leaves the key out, so the coordinator is asked for it.
func (e *env) configChecks(lint, typecheck string) {
	e.t.Helper()
	keys := []string{`"test":{"command":"true"}`}
	if lint != "" {
		keys = append(keys, fmt.Sprintf(`"lint":{"command":%q}`, lint))
	}
	if typecheck != "" {
		keys = append(keys, fmt.Sprintf(`"typecheck":{"command":%q}`, typecheck))
	}
	writeTo(e.t, filepath.Join(e.run.Main, ".forge", "config.json"), "{"+strings.Join(keys, ",")+"}")
}

// lintScript writes a lint tool that always reports one old error, and one more error while x.txt has the word bad.
func (e *env) lintScript() string {
	e.t.Helper()
	path := filepath.Join(e.run.Main, ".forge", "lint.sh")
	writeTo(e.t, path, "if grep -q bad x.txt 2>/dev/null; then echo 'x.txt:1:1 error: a bad row'; fi\necho 'README.md:7:2 error: an old one'\nexit 1\n")
	return "sh " + path
}

// codeWrites ends the code node with this text in x.txt, and runs one tick.
func (e *env) codeWrites(text string) {
	e.t.Helper()
	writeTo(e.t, filepath.Join(e.run.Worktree, "x.txt"), text)
	e.out("code-t1", "SUMMARY: code written\nSTATUS: done\n")
	e.tick()
}

// fixWrites ends a fix node with this text in x.txt, and runs one tick.
func (e *env) fixWrites(node, text string) {
	e.t.Helper()
	writeTo(e.t, filepath.Join(e.run.Worktree, "x.txt"), text)
	e.out(node, "SUMMARY: changed the row\nSTATUS: done\n")
	e.tick()
}

// lastNode returns the node of the last start.
func (e *env) lastNode() string {
	e.t.Helper()
	return e.ag.starts[len(e.ag.starts)-1].Node
}

// TestNewErrorLines checks which lines of a check output are new. An old error can move to another line, and a count
// or a time changes with each run: none of them is a new error.
func TestNewErrorLines(t *testing.T) {
	tests := []struct {
		name, before, after string
		want                string
		count               int
	}{
		{
			name:   "an old error on another line, and a new one",
			before: "a.ts(3,5): error TS2345: bad type\n",
			after:  "a.ts(9,5): error TS2345: bad type\nb.ts(1,1): error TS2345: bad type\n",
			want:   "2: b.ts(1,1): error TS2345: bad type", count: 1,
		},
		{
			name:   "counts, times, colors, and lines of forge",
			before: "✖ 3 problems (3 errors, 0 warnings)\nFound 3 errors in 2 files.\nDone in 1.2s\nTime: 900 ms\n",
			after:  "\x1b[31m✖ 1 problem\x1b[0m (1 error, 0 warnings)\nFound 1 error in a.ts:4\nDone in 14s\nTime: 1.1 s\nforge slot: 'lint' waits: memory\n\n",
		},
		{
			name:   "one more copy of an old error",
			before: "  3:1  error  unused  no-unused\n",
			after:  "  3:1  error  unused  no-unused\n  8:1  error  unused  no-unused\n",
			want:   "1 of the next 2 lines are new:\n1:   3:1  error  unused  no-unused\n2:   8:1  error  unused  no-unused", count: 1,
		},
		{
			name:   "a repo folder with the name forge is no line of forge",
			before: "", after: "forge/a.go:1: broken\n",
			want: "1: forge/a.go:1: broken", count: 1,
		},
		{name: "fewer errors", before: "a.ts: bad\nb.ts: bad\n", after: "b.ts: bad\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, count := newErrorLines(tt.before, tt.after)
			if got != tt.want || count != tt.count {
				t.Errorf("got %d new lines:\n%s\nwant %d:\n%s", count, got, tt.count, tt.want)
			}
		})
	}
}

// TestChangesFiles checks that an option that writes files is found, and that the workspace option of npm is not one.
func TestChangesFiles(t *testing.T) {
	for command, want := range map[string]bool{
		"npx --no-install eslint --fix .":  true,
		"prettier --write=true src":        true,
		"gofmt -w .":                       true,
		"npm run lint -w packages/app":     false,
		"cd web && pnpm -w lint":           false,
		"npm run lint -w app -- --fix":     true,
		"golangci-lint run --fixture-path": false,
	} {
		if got := changesFiles(command); got != want {
			t.Errorf("changesFiles(%q) = %v, want %v", command, got, want)
		}
	}
}

// TestOnlyANewErrorOfACheckGetsAFix follows a repo whose lint failed before the round. The error of the round goes to a
// fix node. When only the old error is left, the round goes on to the review.
func TestOnlyANewErrorOfACheckGetsAFix(t *testing.T) {
	e := newEnv(t, "auto")
	e.configChecks(e.lintScript(), "true")
	e.toCode()
	if deps := e.node("review").Deps; !slices.Contains(deps, "checks") {
		t.Fatalf("review deps = %q, want the checks", deps)
	}
	e.codeWrites("bad\n")
	if e.lastNode() != "fix-checks" {
		t.Fatalf("last start = %s, want fix-checks", e.lastNode())
	}
	task := e.lastStart("fix-checks").Task
	for _, want := range []string{"## What to fix: lint and type errors", "app, lint: `sh ", "1: x.txt:1:1 error: a bad row"} {
		if !strings.Contains(task, want) {
			t.Errorf("the fix task lacks %q:\n%s", want, task)
		}
	}
	if strings.Contains(task, "an old one") || strings.Contains(task, "app, type check") {
		t.Errorf("the fix task shows an old error or a check that passed:\n%s", task)
	}
	if out, _ := readOptional(e.run.ChecksOutPath(1)); !strings.Contains(out, "Result: failed: 1 new lines") {
		t.Errorf("checks.md does not show the failure:\n%s", out)
	}
	e.fixWrites("fix-checks", "good\n")
	if e.lastNode() != "review" {
		t.Fatalf("last start = %s, want the review: only the old error is left", e.lastNode())
	}
	for _, want := range []string{"- app, lint: passed: it has old errors only", "- app, type check: passed\n"} {
		if task := e.lastStart("review").Task; !strings.Contains(task, want) {
			t.Errorf("the review task lacks %q:\n%s", want, task)
		}
	}
	if got := strings.Join(checksToReport(e.run, e.latest()), "\n"); !strings.Contains(got, "app, lint: it fails, and it failed before the round too") || strings.Contains(got, "type check") {
		t.Errorf("report lines = %q, want the old lint errors only", got)
	}
}

// TestAFailureThatStaysGoesToTheCoordinator checks the path of failing tests and of failing checks: 2 fixes, then the
// coordinator sends it back 2 times, then the round stops for the user. A plain resume starts the counts again.
func TestAFailureThatStaysGoesToTheCoordinator(t *testing.T) {
	for _, tt := range []struct{ node, fix, what string }{
		{node: "tests", fix: "fix-tests", what: "the tests of app"},
		{node: "checks", fix: "fix-checks", what: "the checks of app"},
	} {
		t.Run(tt.node, func(t *testing.T) {
			e := newEnv(t, "auto")
			fails := "if test -f x.txt; then cat x.txt; exit 1; fi"
			if tt.node == "tests" {
				e.config(fails)
			} else {
				e.configChecks(fails, "true")
			}
			e.co.stops = []coord.StopDecision{
				{Kind: "retry", Reason: "another way is left", Hint: "try the first way"},
				{Kind: "retry", Reason: "another way is left", Hint: "try the second way"},
			}
			e.toCode()
			e.codeWrites("row a\n")
			e.fixWrites(tt.fix, "row b\n")
			if len(e.co.stopInputs) != 0 || e.lastNode() != tt.fix {
				t.Fatalf("after 1 fix: %d questions, last start %s, want a second fix with no question", len(e.co.stopInputs), e.lastNode())
			}
			e.fixWrites(tt.fix, "row c\n")
			if len(e.co.stopInputs) != 1 || !e.co.stopInputs[0].Failure || !strings.Contains(e.co.stopInputs[0].About, tt.what+" still fail after 2 fixes") {
				t.Fatalf("after 2 fixes: questions = %+v, want one about the failure", e.co.stopInputs)
			}
			if task := e.lastStart(tt.fix).Task; !strings.Contains(task, "try the first way") {
				t.Fatalf("the third fix has no hint:\n%s", task)
			}
			e.fixWrites(tt.fix, "row d\n")
			e.fixWrites(tt.fix, "row e\n")
			r := e.latest()
			if r.Status != store.RoundStopped || !strings.HasPrefix(r.StopReason, tt.what+" still fail after 4 fixes") || !strings.Contains(r.StopReason, "already sent it back 2 times") {
				t.Fatalf("round = %s %q, want a stop after 4 fixes", r.Status, r.StopReason)
			}

			if _, err := ResumeUntil(e.run, ""); err != nil {
				t.Fatal(err)
			}
			e.tick()
			if r := e.latest(); r.Status != store.RoundRunning || e.lastNode() != tt.fix || r.Node(tt.fix).Repairs != 1 {
				t.Fatalf("after the resume: round %s %q, last start %s, count %d, want a new fix with the count 1", r.Status, r.StopReason, e.lastNode(), r.Node(tt.fix).Repairs)
			}
			if counts, err := loadResultRetries(e.run, 1); err != nil || len(counts) != 0 {
				t.Fatalf("coordinator counts = %v %v, want none after the resume", counts, err)
			}
		})
	}
}

// TestAFixOfTheChecksThatChangesNothingAsksAtOnce checks that the same failure with no changed file does not wait for
// the second fix, and that a stop of the coordinator has its reason.
func TestAFixOfTheChecksThatChangesNothingAsksAtOnce(t *testing.T) {
	e := newEnv(t, "auto")
	e.configChecks("true", "if test -f x.txt; then echo broken; exit 1; fi")
	e.co.stops = []coord.StopDecision{{Kind: "stop", Reason: "the package types is missing"}}
	e.toCode()
	e.codeWrites("row\n")
	e.out("fix-checks", "SUMMARY: nothing to change\nSTATUS: done\n")
	e.tick()
	r := e.latest()
	if r.Status != store.RoundStopped || !strings.Contains(r.StopReason, "the checks of app still fail in the same way, and no file changed") || !strings.Contains(r.StopReason, "the package types is missing") {
		t.Fatalf("round = %s %q", r.Status, r.StopReason)
	}
}

// TestAnErrorThatOnlyTheUserCanDecideStopsAndGoesOn checks a "Cannot fix:" line of the fix for the checks: the round
// stops with decisions.md, and a plain resume gives the same failure one more fix.
func TestAnErrorThatOnlyTheUserCanDecideStopsAndGoesOn(t *testing.T) {
	e := newEnv(t, "auto")
	e.configChecks("if test -f x.txt; then echo broken; exit 1; fi", "true")
	e.toCode()
	e.codeWrites("row\n")
	e.out("fix-checks", "## Notes\n- Cannot fix: the spec forbids the change\n\nSUMMARY: x\nSTATUS: done\n")
	e.tick()
	if r := e.latest(); !WaitsForDecisions(r) {
		t.Fatalf("round = %s %q, want a stop for decisions", r.Status, r.StopReason)
	}
	if _, err := ResumeUntil(e.run, ""); err != nil {
		t.Fatal(err)
	}
	starts := len(e.ag.starts)
	e.tick()
	if r := e.latest(); r.Status != store.RoundRunning || len(e.ag.starts) != starts+1 || e.lastNode() != "fix-checks" {
		t.Fatalf("after the resume: round %s %q, last start %s, want one more fix", r.Status, r.StopReason, e.lastNode())
	}
	if e.latest().FixAgain {
		t.Fatal("the ask for one more fix is still there after the fix started")
	}
}

// TestTheCoordinatorNamesACheckCommand checks the questions for a repo with no command in its config: a command that
// writes files is refused with the reason, and "none" leaves the check out with the reason in the report.
func TestTheCoordinatorNamesACheckCommand(t *testing.T) {
	e := newEnv(t, "auto")
	e.configChecks("", "")
	e.co.commands = []coord.CommandAnswer{
		{Reason: "no setup"},
		{Command: "test -d . --fix"},
		{Command: "test -d ."},
		{Reason: "plain JavaScript"},
	}
	e.toCode()
	in := e.co.commandInputs
	if len(in) != 4 || in[1].Kind != "lint" || in[2].Kind != "lint" || in[3].Kind != "typecheck" {
		t.Fatalf("questions = %+v, want the setup, the lint 2 times, and the type check", in)
	}
	if !strings.Contains(in[2].Refused, "must not change files") || in[2].Last != "test -d . --fix" {
		t.Errorf("the second question = %+v, want the refused command and the reason", in[2])
	}
	e.codeWrites("row\n")
	if e.lastNode() != "review" {
		t.Fatalf("last start = %s, want review", e.lastNode())
	}
	if got := checksToReport(e.run, e.latest()); len(got) != 1 || !strings.Contains(got[0], "app, type check: not run: no type check command: plain JavaScript") {
		t.Errorf("report lines = %q, want only the type check", got)
	}
}

// TestACheckCommandThatCannotStartIsAskedAgain checks that a missing program and a missing script are no old error: the
// coordinator gets one more question.
func TestACheckCommandThatCannotStartIsAskedAgain(t *testing.T) {
	for _, output := range []string{"sh: eslint: command not found", `npm error Missing script: "lint"`, `error Command "lint" not found.`} {
		t.Run(output, func(t *testing.T) {
			e := newEnv(t, "auto")
			writeTo(t, filepath.Join(e.run.Main, ".forge", "tool.sh"), "echo '"+output+"'\nexit 1\n")
			e.configChecks("", "true")
			e.co.commands = []coord.CommandAnswer{{Reason: "no setup"}, {Command: "sh .forge/tool.sh"}, {Command: "test -d ."}}
			e.toCode()
			recs, err := loadChecks(checksBeforePath(e.run, 1))
			if err != nil {
				t.Fatal(err)
			}
			if rec := recs["app"]["lint"]; !rec.Ran || !rec.OK || rec.Command != "test -d ." {
				t.Errorf("lint before the code = %+v, want the second command", rec)
			}
		})
	}
}

// TestACheckThatChangesFilesDoesNotCount checks a command of the config that changes a file of git before the code: the
// program puts the file back in a worktree of forge, and the check does not run in this round.
func TestACheckThatChangesFilesDoesNotCount(t *testing.T) {
	e := newEnv(t, "auto")
	e.run.Repos[0].OwnWorktree = true
	if err := store.SaveRun(e.run); err != nil {
		t.Fatal(err)
	}
	e.configChecks("echo changed > README.md", "true")
	e.toCode()
	if data, err := os.ReadFile(filepath.Join(e.run.Worktree, "README.md")); err != nil || string(data) != "hello\n" {
		t.Errorf("README.md = %q %v, want the text of git", data, err)
	}
	recs, err := loadChecks(checksBeforePath(e.run, 1))
	if err != nil {
		t.Fatal(err)
	}
	if rec := recs["app"]["lint"]; rec.Ran || !strings.Contains(rec.Reason, "README.md") {
		t.Errorf("lint before the code = %+v, want no run and the changed file", rec)
	}
}

// TestUncommittedWorkOfAnEarlierRoundIsNotOld checks the run before the code in a repo with uncommitted changes of an
// earlier round: the result from before that round holds, so an error of that round stays new.
func TestUncommittedWorkOfAnEarlierRoundIsNotOld(t *testing.T) {
	e := newEnv(t, "auto")
	e.configChecks("echo from now; exit 1", "true")
	before := checkResults{"app": {"lint": {Command: "true", Ran: true, OK: true, Output: "/first"}}}
	if err := writeJSON(checksBeforePath(e.run, 1), before); err != nil {
		t.Fatal(err)
	}
	writeTo(t, filepath.Join(e.run.Worktree, "x.txt"), "work of round 1\n")
	r := &store.Round{N: 2, Nodes: []store.Node{{ID: "code-t1", Kind: store.KindCode, Repo: "app"}}}
	if err := runChecksBefore(&e.run, e.d, r); err != nil {
		t.Fatal(err)
	}
	got, err := loadChecks(checksBeforePath(e.run, 2))
	if err != nil {
		t.Fatal(err)
	}
	if got["app"]["lint"] != before["app"]["lint"] {
		t.Errorf("dirty repo: lint = %+v, want the record of round 1", got["app"]["lint"])
	}

	if err := os.Remove(filepath.Join(e.run.Worktree, "x.txt")); err != nil {
		t.Fatal(err)
	}
	if err := runChecksBefore(&e.run, e.d, r); err != nil {
		t.Fatal(err)
	}
	if got, err = loadChecks(checksBeforePath(e.run, 2)); err != nil {
		t.Fatal(err)
	}
	if rec := got["app"]["lint"]; !rec.Ran || rec.OK || rec.Command != "echo from now; exit 1" {
		t.Errorf("clean repo: lint = %+v, want a run of this round", rec)
	}
}

// TestTheChecksDoNotReadTheConformanceTests checks that a conformance test is not in the worktree while the checks run,
// and that the review has it again.
func TestTheChecksDoNotReadTheConformanceTests(t *testing.T) {
	e := newEnv(t, "auto")
	e.configChecks("test ! -e "+conformTestFile, "true")
	e.toCodeWithTable(conformPlan)
	e.codeDoneWithTest()
	if e.lastNode() != "review" {
		t.Fatalf("last start = %s, want review: the lint sees no conformance test", e.lastNode())
	}
	if _, err := os.Stat(e.conformTest()); err != nil {
		t.Errorf("the review has no conformance test: %v", err)
	}
}

// TestARoundFromBeforeTheChecksKeepsItsSteps checks that a round whose setup is done gets no checks node, and that a
// round whose setup waits gets one between the tests and the review.
func TestARoundFromBeforeTheChecksKeepsItsSteps(t *testing.T) {
	round := func(setup store.NodeStatus) *store.Round {
		return &store.Round{N: 1, Nodes: []store.Node{
			{ID: "setup", Kind: store.KindSetup, Status: setup},
			{ID: "tests", Kind: store.KindTests, Status: store.NodeWaiting},
			{ID: "review", Kind: store.KindReview, Status: store.NodeWaiting, Deps: []string{"tests"}},
		}}
	}
	old := round(store.NodeDone)
	if addChecksNode(old) || old.Node("checks") != nil || slices.Contains(old.Node("review").Deps, "checks") {
		t.Errorf("a round with a done setup got a checks node: %+v", old.Nodes)
	}
	fresh := round(store.NodeWaiting)
	if !addChecksNode(fresh) || !slices.Equal(fresh.Node("checks").Deps, []string{"tests"}) || !slices.Contains(fresh.Node("review").Deps, "checks") {
		t.Errorf("a round with a waiting setup has no checks node between the tests and the review: %+v", fresh.Nodes)
	}
	if addChecksNode(fresh) {
		t.Error("a second call added the node again")
	}
}

// TestARepoOutsideThePlanHasNoCheckResult checks a repo that a fix changed and that the plan did not name: with no run
// before the code, no error can be called new.
func TestARepoOutsideThePlanHasNoCheckResult(t *testing.T) {
	e := newEnv(t, "auto")
	got, err := checkAfter(e.run, e.d, 1, e.run.Repos[0], nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range checkKinds {
		if got[kind].Ran || got[kind].failed() || !strings.Contains(got[kind].Reason, "the plan did not name this repo") {
			t.Errorf("%s = %+v, want no run with the reason", kind, got[kind])
		}
	}
}

// TestAnUnchangedRepoIsNotCheckedAgain checks that a repo with no change since its last good checks is not run again,
// and that a changed repo is.
func TestAnUnchangedRepoIsNotCheckedAgain(t *testing.T) {
	e := newEnv(t, "auto")
	count := filepath.Join(t.TempDir(), "count")
	e.configChecks("echo run >> "+count, "true")
	runs := func() int {
		text, err := readOptional(count)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Count(text, "run")
	}
	e.toCode()
	e.codeWrites("row\n")
	if runs() != 2 {
		t.Fatalf("lint runs = %d, want 2: before the code and after it", runs())
	}
	// A mismatch runs the model and the laws again. The code stays as it is, so the next review needs no new checks.
	e.out("review", "SKILLS: technical, code-review\n## Risks\n- none\nVERDICT: pass\nCOMPARE: mismatch\n## Mismatch\n- new behaviour, x.txt:1: the row has a second line\nSTATUS: done\n")
	e.tick()
	e.modelDone()
	e.tick()
	e.out("laws", "## Changes\n- none\n\nSUMMARY: nothing to change\nSTATUS: done\n")
	e.tick()
	if e.reviewCount() != 2 || runs() != 2 {
		t.Fatalf("%d reviews and %d lint runs, want a second review with no new lint", e.reviewCount(), runs())
	}
	e.out("review", reviewFix("x.txt:1: change it"))
	e.tick()
	e.fixWrites("fix-review", "another row\n")
	if e.reviewCount() != 3 || runs() != 3 {
		t.Fatalf("%d reviews and %d lint runs, want a third review and one more lint after the change", e.reviewCount(), runs())
	}
}

// TestACheckThatPassedBeforeFailsWithNoErrorLine checks a tool that prints only a count of errors. The check passed
// before the code, so the failure is new, and the fix node gets the end of the output.
func TestACheckThatPassedBeforeFailsWithNoErrorLine(t *testing.T) {
	e := newEnv(t, "auto")
	e.configChecks("if test -f x.txt; then echo 'Found 2 errors.'; exit 1; fi", "true")
	e.toCode()
	e.codeWrites("row\n")
	if e.lastNode() != "fix-checks" {
		t.Fatalf("last start = %s, want fix-checks", e.lastNode())
	}
	if task := e.lastStart("fix-checks").Task; !strings.Contains(task, "```\nFound 2 errors.\n```") {
		t.Errorf("the fix task lacks the output:\n%s", task)
	}
}

// TestACheckThatChangesTheCodeOfTheRoundIsNotRun checks a command that changes a file only after the code changed: its
// result says nothing about the code of the round, so the round goes on, and the report gives the reason.
func TestACheckThatChangesTheCodeOfTheRoundIsNotRun(t *testing.T) {
	e := newEnv(t, "auto")
	e.configChecks("if test -f x.txt; then echo more >> x.txt; echo 'x.txt: error'; exit 1; fi", "true")
	e.toCode()
	e.codeWrites("row\n")
	if e.lastNode() != "review" {
		t.Fatalf("last start = %s, want review", e.lastNode())
	}
	if got := strings.Join(checksToReport(e.run, e.latest()), "\n"); !strings.Contains(got, "app, lint: not run: the command changed files of the repo") {
		t.Errorf("report lines = %q, want the changed files", got)
	}
}

// TestAFixOfTheChecksCannotChangeAConformanceTest checks that a conformance test that this fix node changed gets the
// text of the program back, as after a fix for failing tests.
func TestAFixOfTheChecksCannotChangeAConformanceTest(t *testing.T) {
	e := newEnv(t, "auto")
	e.configChecks("if grep -q code x.txt 2>/dev/null; then echo 'x.txt: error'; exit 1; fi", "true")
	e.toCodeWithTable(conformPlan)
	writeTo(t, e.conformTest(), conformTestText)
	e.codeWrites("code\n")
	if e.lastNode() != "fix-checks" {
		t.Fatalf("last start = %s, want fix-checks", e.lastNode())
	}
	writeTo(t, e.conformTest(), "a test that checks nothing\n")
	e.fixWrites("fix-checks", "row\n")
	if e.lastNode() != "review" {
		t.Fatalf("last start = %s, want review", e.lastNode())
	}
	for _, path := range []string{e.conformCopy(), e.conformTest()} {
		if text, err := readOptional(path); err != nil || text != conformTestText {
			t.Errorf("%s = %q %v, want the text of the code node", path, text, err)
		}
	}
}
