package drive

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"forge/internal/agent"
	"forge/internal/bendx"
	"forge/internal/coord"
	"forge/internal/hc"
	"forge/internal/store"
)

// specText is a spec with two rules, one user decision, and the sections that the checks read.
const specText = `# Test run
## Goal
Show the request.
## Facts
- F1: The app has a readme. REF: README.md:1
## Rules
R1: the draft file keeps its row.
R2: the name is shown.
## Decisions
D1: keep the row. (user)
## Out of scope
none
## Assumptions
none
## Follow-ups
`

// noLawsText has no law, so PROVE has no proof node.
const noLawsText = "## Laws\n- none\n\n## Tests\n- R1 | the draft keeps its row\n- R2 | the name shows\n"

// oneLawText has one law that uses one invariant of the model.
const oneLawText = "## Laws\n- draft-keeps-row | Draft file keeps its row | R1 | STATE\n\n## Tests\n- R2 | the name shows\n"

// lawsInCode is the section of a review that finds the code of draft-keeps-row in x.txt, which writeCode makes.
const lawsInCode = "## Laws in the code\n- draft-keeps-row: x.txt:1 (the row is written)\n\n## Comments\n- none\n"

// planText has one task in repo app and no test command, so the test command comes from the config.
const planText = `## Tasks
### T1: Add the row
Repo: app
Files: x.txt
Steps:
1. Write x.txt
Tests: R1
`

// fakeAgents records the agent calls and plays the terminal state of each node.
type fakeAgents struct {
	starts    []agent.Spec
	nodeState map[string]hc.State
	termNode  map[string]string
	nudged    []string
	closed    []string
	closeErr  error
}

func newFakeAgents() *fakeAgents {
	return &fakeAgents{nodeState: map[string]hc.State{}, termNode: map[string]string{}}
}

// Start records the start and gives the terminal the name of the try.
func (f *fakeAgents) Start(sp agent.Spec) (agent.Started, error) {
	f.starts = append(f.starts, sp)
	term := fmt.Sprintf("t-%s-%d", sp.Node, sp.Try)
	f.termNode[term] = sp.Node
	return agent.Started{Terminal: term}, nil
}

// State returns the state that a test set for the node, or working.
func (f *fakeAgents) State(term string) hc.State {
	if st, ok := f.nodeState[f.termNode[term]]; ok {
		return st
	}
	return hc.Working
}

// Nudge records the reminder.
func (f *fakeAgents) Nudge(term, outPath string, proof bool) error {
	f.nudged = append(f.nudged, term)
	return nil
}

// Close records the closed terminal.
func (f *fakeAgents) Close(run store.Run, round int, node string, try int, term string) error {
	if term != "" {
		f.closed = append(f.closed, node)
	}
	return f.closeErr
}

// Archive moves the output of an earlier try, as the real agent package does.
func (f *fakeAgents) Archive(run store.Run, round int, node string, try int) error {
	return agent.ArchiveOutput(run, round, node, try)
}

// nodesStarted lists the node of each start, in order.
func (f *fakeAgents) nodesStarted() []string {
	var out []string
	for _, sp := range f.starts {
		out = append(out, sp.Node)
	}
	return out
}

// fakeCoord answers with scripted decisions. With no script left, it says retry with a fixed hint.
type fakeCoord struct {
	decisions     []coord.Decision
	inputs        []coord.FailureInput
	stops         []coord.StopDecision
	stopInputs    []coord.StopInput
	commands      []coord.CommandAnswer
	commandInputs []coord.CommandInput
}

// AskStop returns the next scripted answer about a result stop, or stop with a fixed reason.
func (c *fakeCoord) AskStop(ctx context.Context, in coord.StopInput) coord.StopDecision {
	c.stopInputs = append(c.stopInputs, in)
	if len(c.stops) == 0 {
		return coord.StopDecision{Kind: "stop", Reason: "default"}
	}
	dec := c.stops[0]
	c.stops = c.stops[1:]
	return dec
}

// Decide returns the next scripted decision.
func (c *fakeCoord) Decide(ctx context.Context, in coord.FailureInput) coord.Decision {
	c.inputs = append(c.inputs, in)
	if len(c.decisions) == 0 {
		return coord.Decision{Kind: "retry", Reason: "default", Hint: "default hint"}
	}
	dec := c.decisions[0]
	c.decisions = c.decisions[1:]
	return dec
}

// Command returns the next scripted command answer. With no script left, it answers the hint of the plan:
// a plan test line runs as before, a plan line "none: <reason>" gives none with that reason, and a setup gets none.
func (c *fakeCoord) Command(ctx context.Context, in coord.CommandInput) coord.CommandAnswer {
	c.commandInputs = append(c.commandInputs, in)
	if len(c.commands) > 0 {
		a := c.commands[0]
		c.commands = c.commands[1:]
		return a
	}
	if lower := strings.ToLower(in.Hint); lower == "none" || strings.HasPrefix(lower, "none:") {
		return coord.CommandAnswer{Reason: strings.TrimSpace(strings.TrimPrefix(in.Hint[len("none"):], ":"))}
	}
	return coord.CommandAnswer{Command: in.Hint}
}

// fakeBend answers every Bend run as a good proof does. PROOF.bend --verdict prints ALL PROOFS CHECK, but in the
// folder mutant/check it prints SOME PROOFS FAIL: the copy of a law next to a caught mutant fails.
// MODEL.bend --check-only prints ALL PROOFS CHECK, and LAWS.bend is accepted.
func fakeBend(dir string, args ...string) (int, string) {
	if len(args) >= 2 && args[1] == "--verdict" {
		if filepath.Base(dir) == "check" && filepath.Base(filepath.Dir(dir)) == "mutant" {
			return 1, "SOME PROOFS FAIL"
		}
		return 0, "ALL PROOFS CHECK"
	}
	if len(args) >= 2 && args[1] == "--check-only" {
		return 0, "ALL PROOFS CHECK"
	}
	return 0, ""
}

// env is one run in a temporary repo, with the fakes that the driver uses.
type env struct {
	t     *testing.T
	run   store.Run
	d     *Deps
	ag    *fakeAgents
	co    *fakeCoord
	clock time.Time
	// noApprove makes writeLaws leave the laws with no approval, so that a test can see the stop for the approval.
	noApprove bool
	// noPBT makes writeLaws leave the laws with no random test, so that a test can see the PBT nodes run.
	noPBT bool
	// testFile, when set, is a test file that writeCode writes too, so that the round has a test to run.
	testFile string
}

// newEnv makes a repo with one commit, and a run in it with one repo named app.
func newEnv(t *testing.T, explore string) *env {
	t.Helper()
	main := t.TempDir()
	gitRun(t, main, "init", "-q", "-b", "main")
	writeTo(t, filepath.Join(main, ".gitignore"), ".forge/\n")
	writeTo(t, filepath.Join(main, "README.md"), "hello\n")
	gitRun(t, main, "add", "-A")
	gitRun(t, main, "commit", "-q", "-m", "init")
	head := gitOut(t, main, "rev-parse", "HEAD")
	run, err := store.CreateRun(store.Run{
		ID: "test-1", Title: "Test run", Branch: "fix/TEST-1", Main: main, Mode: "repo", Worktree: main,
		Repos:   []store.Repo{{Name: "app", Path: main, Worktree: main, Branch: "fix/TEST-1", Base: "main", BaseCommit: head}},
		Explore: explore,
	}, "the request")
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, run: run, ag: newFakeAgents(), co: &fakeCoord{}, clock: time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC)}
	e.d = e.deps()
	return e
}

// testFloor is a small deny floor for the tests. It has no rule for the test commands that the tests run.
const testFloor = `{"permissions":{"deny":["Bash(forge remove:*)","Bash(curl:*)"]}}`

// strongPBT is the run of a good script: it passes on the model, and it fails on each broken model.
func strongPBT(_, _, model string) (bendx.PBTResult, error) {
	if model == "" {
		return bendx.PBTResult{Passed: true, NumRuns: bendx.DefaultPBTRuns, Hits: 500, Runs: []bendx.PBTRun{{NumRuns: bendx.DefaultPBTRuns}}}, nil
	}
	return failedPBT("[5]"), nil
}

// failedPBT is a run that found this input.
func failedPBT(input string) bendx.PBTResult {
	return bendx.PBTResult{NumRuns: 3, Runs: []bendx.PBTRun{{Failed: true, NumRuns: 3, Counterexample: json.RawMessage(input), Message: "Property failed"}}}
}

// deps returns Deps with the current fakes of the env and the clock of the env.
// The home folder has the deny floor and an empty SOURCES.md, as the real forge home has.
func (e *env) deps() *Deps {
	home := e.t.TempDir()
	writeTo(e.t, filepath.Join(home, "deny-floor.json"), testFloor)
	writeTo(e.t, filepath.Join(home, "SOURCES.md"), "")
	return &Deps{
		Agent: e.ag,
		Bend: bendx.Checker{
			Exec: fakeBend,
			PBT:  strongPBT,
		},
		Coord:       e.co,
		Now:         func() time.Time { return e.clock },
		Sleep:       func(time.Duration) {},
		Home:        home,
		AgentPath:   os.Getenv("PATH"),
		TestTimeout: time.Minute,
		MaxParallel: 4,
	}
}

// tick loads run.json, then runs one tick. A tick error fails the test.
func (e *env) tick() TickResult {
	e.t.Helper()
	run, err := store.LoadRun(e.run.Dir)
	if err != nil {
		e.t.Fatal(err)
	}
	res, err := Tick(run, e.d)
	if err != nil {
		e.t.Fatalf("tick: %v", err)
	}
	return res
}

// latest returns the newest round of the run.
func (e *env) latest() store.Round {
	e.t.Helper()
	r, ok, err := store.LatestRound(e.run)
	if err != nil || !ok {
		e.t.Fatalf("no round: %v", err)
	}
	return r
}

// node returns one node of the newest round.
func (e *env) node(id string) store.Node {
	e.t.Helper()
	r := e.latest()
	n := r.Node(id)
	if n == nil {
		e.t.Fatalf("no node %s", id)
	}
	return *n
}

// out writes the output file of a node in the newest round.
func (e *env) out(node, text string) {
	e.t.Helper()
	writeTo(e.t, e.run.OutPath(e.latest().N, node), text)
}

// writeSpec writes SPEC.md.
func (e *env) writeSpec(text string) {
	writeTo(e.t, e.run.SpecPath(), text)
}

// testModel is the model that the model agent of the tests writes. The laws of the tests use its one def.
const testModel = "def draft_keeps(s) -> Bool:\n  Nat.is_ge(s.row, 1n)\n"

// testModelMap is the map of testModel.
const testModelMap = "## Defs\n- draft_keeps | model\n\n## States\n\n## Left out\n"

// modelRuns reports whether the newest round has a model node that runs now.
func (e *env) modelRuns() bool {
	r, ok, err := store.LatestRound(e.run)
	if err != nil || !ok {
		return false
	}
	n := r.Node("model")
	return n != nil && n.Status == store.NodeRunning
}

// auditNone is the output of an audit with no finding.
const auditNone = "## Findings\n- none\n\n## Raised facts\n- none\n\nSUMMARY: no finding\nSTATUS: done\n"

// modelDoneWith writes the model, its map, and the output of the model node, as the model agent does. Then it runs
// one tick: the model node is done. When the audit node runs after it, it writes an audit with no finding and runs
// one more tick. Then the laws node starts. When the audit node is done with no agent, it runs one more tick too.
func (e *env) modelDoneWith(model, mapText string) {
	e.t.Helper()
	writeTo(e.t, filepath.Join(e.run.LawsDir(), "MODEL.bend"), model)
	writeTo(e.t, filepath.Join(e.run.LawsDir(), "model.md"), mapText)
	e.out("model", "SUMMARY: model written\nSTATUS: done\n")
	e.tick()
	r := e.latest()
	switch a := r.Node("audit"); {
	case a != nil && a.Status == store.NodeRunning:
		e.out("audit", auditNone)
		e.tick()
	case a != nil && a.Status == store.NodeDone && r.Node("laws") == nil:
		// The audit node needed no agent, because the model did not change. The next tick adds the laws node.
		e.tick()
	}
}

// modelDone is modelDoneWith for the model of the tests.
func (e *env) modelDone() {
	e.t.Helper()
	e.modelDoneWith(testModel, testModelMap)
}

// writeLaws writes laws.md and the law files of the given slugs, as the laws agent does. When the model node runs,
// it finishes the model node first, so the laws node has started when the test writes the laws output.
// A run with no model yet gets the model of the tests, because the laws check reads it.
// It also writes the note of each law. It records the approval of the laws unless noApprove is set, and a strong random
// test of each law unless noPBT is set.
func (e *env) writeLaws(text string, slugs ...string) {
	if e.modelRuns() {
		e.modelDone()
	}
	writeTo(e.t, filepath.Join(e.run.LawsDir(), "laws.md"), text)
	if modelPath := filepath.Join(e.run.LawsDir(), "MODEL.bend"); !exists(modelPath) {
		writeTo(e.t, modelPath, testModel)
	}
	for _, s := range slugs {
		writeTo(e.t, filepath.Join(e.run.LawDir(s), "LAWS.bend"), "run:\n  M.draft_keeps\n")
		writeTo(e.t, filepath.Join(e.run.LawDir(s), "NOTE.md"), "Intent: the draft file keeps its row.\nWhy: a lost row loses the work of the user.\nDefs: "+e.firstDef()+"\n")
		if !e.noPBT {
			e.strongTest(s)
		}
	}
	if !e.noApprove {
		e.approveLaws(slugs...)
	}
}

// firstDef returns the first def of the model.
func (e *env) firstDef() string {
	e.t.Helper()
	names := bendx.DefNames(readFile(e.t, filepath.Join(e.run.LawsDir(), "MODEL.bend")))
	if len(names) == 0 {
		e.t.Fatal("the model has no def")
	}
	return names[0]
}

// strongTest records a strong random test of a law for its files as they are now.
func (e *env) strongTest(slug string) {
	e.t.Helper()
	rec, err := pbtNow(e.run, slug)
	if err != nil {
		e.t.Fatal(err)
	}
	rec.PBTVerdict = bendx.PBTVerdict{Result: bendx.PBTStrong, Runs: bendx.DefaultPBTRuns, Hits: 500}
	if err := savePBT(e.run, 1, slug, rec); err != nil {
		e.t.Fatal(err)
	}
}

// approveLaws records the hashes that the given laws have now as approved by the user, so that a test flow does
// not stop for the approval. Each law gets a strong random test first, unless noPBT is set.
func (e *env) approveLaws(slugs ...string) {
	e.t.Helper()
	approved, err := store.LoadApproved(e.run)
	if err != nil {
		e.t.Fatal(err)
	}
	for _, s := range slugs {
		if !e.noPBT {
			e.strongTest(s)
		}
		h, err := bendx.Hashes(e.run.LawsDir(), s)
		if err != nil {
			e.t.Fatal(err)
		}
		approved[s] = store.Approved{Model: h.Model, Laws: h.Laws}
	}
	if err := store.SaveApproved(e.run, approved); err != nil {
		e.t.Fatal(err)
	}
}

// writeProof writes the proof files of a law and its result.md.
func (e *env) writeProof(slug, result string) {
	lawDir := e.run.LawDir(slug)
	writeTo(e.t, filepath.Join(lawDir, "PROOF.bend"), "run:\n  M.draft_keeps\n")
	writeTo(e.t, filepath.Join(lawDir, "cex", "PROOF.bend"), "run:\n  M.draft_keeps\n")
	writeTo(e.t, filepath.Join(lawDir, "mutant", "MODEL.bend"), "def draft_keeps(s) -> Bool:\n  Nat.is_ge(s.row, 1n)\n\ndef other(s) -> Bool:\n  Nat.is_ge(s.row, 2n)\n")
	writeTo(e.t, filepath.Join(lawDir, "result.md"), result)
}

// writeCode writes the file that the code task of T1 makes.
func (e *env) writeCode() {
	writeTo(e.t, filepath.Join(e.run.Worktree, "x.txt"), "row\n")
	if e.testFile != "" {
		writeTo(e.t, filepath.Join(e.run.Worktree, e.testFile), "test\n")
	}
}

// config writes .forge/config.json with the test command.
func (e *env) config(command string) {
	writeTo(e.t, filepath.Join(e.run.Main, ".forge", "config.json"), fmt.Sprintf(`{"test":{"command":%q}}`, command))
}

// commitAll commits every change of the repo, as the commit agent does.
func (e *env) commitAll() {
	gitRun(e.t, e.run.Worktree, "add", "-A")
	gitRun(e.t, e.run.Worktree, "commit", "-q", "-m", "fix: add the row")
}

// logKinds returns the log lines of the newest round with the kind.
func (e *env) logLines(kind string) []store.LogLine {
	e.t.Helper()
	lines, err := store.ReadLog(e.run, e.latest().N)
	if err != nil {
		e.t.Fatal(err)
	}
	var out []store.LogLine
	for _, l := range lines {
		if l.Kind == kind {
			out = append(out, l)
		}
	}
	return out
}

// questionsNoFacts has one choice question and no fact question, so the explore node starts at once.
const questionsNoFacts = "Q1 [choice]: keep the name in the header?\n"

// questionsTwoFacts has two fact questions and one choice question.
const questionsTwoFacts = "Q1 [fact]: where is the draft file?\nQ2 [fact]: how is the row kept?\nQ3 [choice]: keep the name in the header?\n"

// toExplore runs round 1 up to the explore node, with no fact question.
func (e *env) toExplore() {
	e.toExploreWith(questionsNoFacts)
}

// toExploreWith runs round 1 up to the explore node. The questions node writes questionsText and is done.
// With fact questions, the fact nodes start at once, and the explore node waits for them.
func (e *env) toExploreWith(questionsText string) {
	e.tick()
	e.tick()
	writeTo(e.t, e.run.QuestionsPath(1), questionsText)
	e.out("questions", "SUMMARY: questions listed\nSTATUS: done\n")
	e.tick()
}

// factDone writes the facts file and the output of one fact node of fact round k.
func (e *env) factDone(k, n int) {
	e.t.Helper()
	writeTo(e.t, e.run.FactPath(k, n), "ANSWER: the readme says hello.\nREF: README.md:1\n")
	e.out(fmt.Sprintf("fact-r%d-q%d", k, n), "SUMMARY: found\nSTATUS: done\n")
}

// toCode runs round 1 with no law up to the code node, with the default plan.
func (e *env) toCode() {
	e.toCodeWith(planText)
}

// toCodeWith runs round 1 with no law up to the code node, with the given plan text.
func (e *env) toCodeWith(plan string) {
	e.toExplore()
	e.writeSpec(specText)
	e.out("explore", "SUMMARY: spec written\nSTATUS: done\n")
	e.tick()
	e.writeLaws(noLawsText)
	e.out("laws", "SUMMARY: laws written\nSTATUS: done\n")
	e.tick()
	writeTo(e.t, e.run.PlanPath(e.latest().N), plan)
	e.out("plan", "SUMMARY: plan written\nSTATUS: done\n")
	e.tick()
}

// toReview runs round 1 with no law up to the review node.
func (e *env) toReview() {
	e.toReviewWith(planText)
}

// toReviewWith runs round 1 with no law up to the review node, with the given plan text.
func (e *env) toReviewWith(plan string) {
	e.toCodeWith(plan)
	e.writeCode()
	e.out("code-t1", "SUMMARY: code written\nSTATUS: done\n")
	e.tick()
}

// planWithCommand returns the plan text with a test command for repo app.
func planWithCommand(command string) string {
	return planText + "## Test commands\n- app: " + command + "\n"
}

// finishSimple runs round 1 with no law to its end: the report is written and the round is done.
func (e *env) finishSimple() {
	e.toReview()
	e.out("review", "SKILLS: technical, code-review\n## Risks\n- none\nSUMMARY: review passed\nVERDICT: pass\nCOMPARE: match\nSTATUS: done\n")
	e.tick()
	e.commitAll()
	e.out("commit-app", "SUMMARY: committed\nSTATUS: done\n")
	e.tick()
}

// gitRun runs git in dir and fails the test on error.
func gitRun(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}

// gitOut runs git in dir and returns its trimmed output.
func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSpace(string(out))
}

// writeTo writes a file and creates its folder.
func writeTo(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// readFile returns the text of a file and fails the test when it cannot be read.
func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// TestHappyPath runs one repo through explore, laws, one proof, plan, code, tests, review, commit, and report.
func TestHappyPath(t *testing.T) {
	e := newEnv(t, "auto")
	e.config("true")
	e.toExploreWith(questionsTwoFacts)
	if e.node("fact-r1-q1").Status != store.NodeRunning || e.node("fact-r1-q2").Status != store.NodeRunning {
		t.Fatal("the two fact nodes do not run at the same time")
	}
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
	writeTo(t, e.run.PlanPath(e.latest().N), planText)
	e.out("plan", "SUMMARY: plan written\nSTATUS: done\n")
	e.tick()
	e.writeCode()
	e.out("code-t1", "SUMMARY: code written\nSTATUS: done\n")
	e.tick()
	e.out("review", "SKILLS: technical, code-review\n## Risks\n- none\nSUMMARY: review passed\nVERDICT: pass\nCOMPARE: match\n"+lawsInCode+"STATUS: done\n")
	e.tick()
	e.commitAll()
	e.out("commit-app", "SUMMARY: committed\nSTATUS: done\n")
	e.tick()
	res := e.tick()

	want := []string{"questions", "fact-r1-q1", "fact-r1-q2", "explore", "model", "audit", "laws", "proof-draft-keeps-row", "plan", "code-t1", "review", "commit-app"}
	if got := e.ag.nodesStarted(); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("agent starts = %v, want %v", got, want)
	}
	if !res.Finished {
		t.Fatalf("the tick after the report should finish the run, got %+v", res)
	}
	r := e.latest()
	if r.Status != store.RoundDone {
		t.Fatalf("round status = %s, want done", r.Status)
	}
	proved, err := store.LoadProved(e.run)
	if err != nil || proved["draft-keeps-row"].Round != 1 {
		t.Fatalf("proved.json = %+v, %v; want the law proved in round 1", proved, err)
	}
	report := readFile(t, e.run.ReportPath(1))
	if !strings.Contains(report, "## What changed") || strings.Contains(report, "## Tests not run") {
		t.Fatalf("report has the wrong sections:\n%s", report)
	}
}

// TestNoLawsGoesToPlan checks that a spec with no law starts the plan with no proof node.
func TestNoLawsGoesToPlan(t *testing.T) {
	e := newEnv(t, "auto")
	e.toReview()
	want := []string{"questions", "explore", "model", "audit", "laws", "plan", "code-t1", "review"}
	if got := e.ag.nodesStarted(); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("agent starts = %v, want %v", got, want)
	}
	for _, n := range e.latest().Nodes {
		if n.Kind == store.KindProof {
			t.Fatalf("a proof node %s exists with no law", n.ID)
		}
	}
}

// TestFailedTryRetryKeepsContext checks the retry section, the error, the hint, and the tries count.
func TestFailedTryRetryKeepsContext(t *testing.T) {
	e := newEnv(t, "auto")
	e.co.decisions = []coord.Decision{
		{Kind: "retry", Reason: "first", Hint: "H1"},
		{Kind: "retry", Reason: "second", Hint: "H2"},
	}
	e.toExplore()
	e.out("explore", "STATUS: failed: x\n")
	e.tick()
	if len(e.ag.starts) != 3 {
		t.Fatalf("starts = %d after one failed try, want 3 (questions, explore, and the retry at once)", len(e.ag.starts))
	}
	second := e.lastStart("explore").Task
	if !strings.Contains(second, "## Earlier tries") || !strings.Contains(second, "x") || !strings.Contains(second, "H1") {
		t.Fatalf("second try has no context:\n%s", second)
	}
	e.out("explore", "STATUS: failed: y\n")
	e.tick()
	if got := e.node("explore").Tries; got != 2 {
		t.Fatalf("tries = %d, want 2", got)
	}
	third := e.lastStart("explore").Task
	for _, want := range []string{"## Earlier tries", "Try 1 failed with: x. Hint then: H1.", "The last error\ny", "H2"} {
		if !strings.Contains(third, want) {
			t.Fatalf("third try lacks %q:\n%s", want, third)
		}
	}
}

// TestChangeDecisionReplacesTask checks that the override file replaces the task text of the next try.
func TestChangeDecisionReplacesTask(t *testing.T) {
	e := newEnv(t, "auto")
	e.co.decisions = []coord.Decision{{Kind: "change", Reason: "unclear", Task: "NEW TASK TEXT"}}
	e.toExplore()
	e.out("explore", "STATUS: failed: x\n")
	e.tick()
	if got := e.ag.starts[len(e.ag.starts)-1].Task; got != "NEW TASK TEXT" {
		t.Fatalf("next task = %q, want the changed text", got)
	}
	override := filepath.Join(e.run.RoundDir(1), "tasks", "explore-override.md")
	if got := readFile(t, override); got != "NEW TASK TEXT" {
		t.Fatalf("override file = %q", got)
	}
}

// TestStopAndResume checks that a stop ends the round for the user, and that Resume starts it again.
func TestStopAndResume(t *testing.T) {
	e := newEnv(t, "auto")
	e.co.decisions = []coord.Decision{{Kind: "stop", Reason: "needs the user"}}
	e.toExplore()
	e.out("explore", "STATUS: failed: x\n")
	e.tick()
	r := e.latest()
	if r.Status != store.RoundStopped {
		t.Fatalf("round status = %s, want stopped", r.Status)
	}
	report := readFile(t, e.run.ReportPath(1))
	if !strings.HasPrefix(report, "## Stopped\n") {
		t.Fatalf("report does not start with ## Stopped:\n%s", report)
	}
	if res := e.tick(); !res.Finished {
		t.Fatalf("a stopped round must finish the driver, got %+v", res)
	}
	if err := Resume(e.run); err != nil {
		t.Fatal(err)
	}
	e.tick()
	if got := e.latest().Status; got != store.RoundRunning {
		t.Fatalf("round status after resume = %s, want running", got)
	}
	if got := len(e.ag.starts); got != 3 {
		t.Fatalf("starts = %d after resume, want 3 (questions, explore, then explore again)", got)
	}
}

// TestFourthFailureWritesNotice checks the notice line at the 4th failed try.
func TestFourthFailureWritesNotice(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExplore()
	for i := 1; i <= 4; i++ {
		e.out("explore", fmt.Sprintf("STATUS: failed: f%d\n", i))
		e.tick()
	}
	found := false
	for _, l := range e.logLines("notice") {
		if l.Text == "Write the spec failed 4 times" {
			found = true
		}
	}
	if !found {
		t.Fatal("no notice line for the 4th failed try")
	}
}

// TestSameErrorFourTimesStopsTheRound checks that 4 failed tries in a row with the same error stop the round.
func TestSameErrorFourTimesStopsTheRound(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExplore()
	for i := 1; i <= 4; i++ {
		e.out("explore", "STATUS: failed: boom\n")
		e.tick()
	}
	r := e.latest()
	if r.Status != store.RoundStopped || !strings.Contains(r.StopReason, "4 times in a row with the same error") {
		t.Fatalf("status %q, reason %q, want a stopped round after 4 same errors", r.Status, r.StopReason)
	}
}

// TestIdleAgentGetsOneReminderThenFails checks the reminder and the 2 minute wait.
func TestIdleAgentGetsOneReminderThenFails(t *testing.T) {
	t.Run("auto", func(t *testing.T) {
		e := newEnv(t, "auto")
		e.toExplore()
		e.ag.nodeState["explore"] = hc.Idle
		e.tick()
		if len(e.ag.nudged) != 1 {
			t.Fatalf("reminders = %d, want 1", len(e.ag.nudged))
		}
		e.clock = e.clock.Add(2*time.Minute + time.Second)
		e.tick()
		if got := e.node("explore").LastError; got != "the agent ended its turn with no output file" {
			t.Fatalf("last error = %q", got)
		}
	})
}

// TestGoneTerminalFailsTry checks that a closed terminal with no output is a failed try.
func TestGoneTerminalFailsTry(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExplore()
	e.ag.nodeState["explore"] = hc.Gone
	e.tick()
	if got := e.node("explore").LastError; got != "the terminal closed with no output" {
		t.Fatalf("last error = %q", got)
	}
}

// TestANoteOnAProofCaseRunsTheLawsAndTheProofAgain checks the way out of a proof case: the note of the user runs the
// model node and the laws node with the fix case and the note, and then the proof again.
func TestANoteOnAProofCaseRunsTheLawsAndTheProofAgain(t *testing.T) {
	e := newEnv(t, "auto")
	e.toProofCase()
	if err := ResumeWithNote(e.run, "draft-keeps-row: change the law, it must allow two rows"); err != nil {
		t.Fatal(err)
	}
	e.tick()
	e.modelDone()
	if got := e.proofStarts("laws"); got != 2 {
		t.Fatalf("laws starts = %d, want 2", got)
	}
	again := e.lastStart("laws")
	for _, want := range []string{"## Fix cases", "Law: draft-keeps-row", "Use case: A draft with two rows.", "## Note from the user\ndraft-keeps-row: change the law, it must allow two rows\n"} {
		if !strings.Contains(again.Task, want) {
			t.Fatalf("the laws task lacks %q:\n%s", want, again.Task)
		}
	}
	if got := e.node("proof-draft-keeps-row").Status; got != store.NodeWaiting {
		t.Fatalf("proof status = %s, want waiting for the laws node", got)
	}
	e.writeLaws(oneLawText, "draft-keeps-row")
	e.out("laws", "STATUS: done\n")
	e.tick()
	e.writeProof("draft-keeps-row", "VERDICT: PASS\nMUTATION: caught\nSTATUS: done\n")
	e.tick()
	if got := e.proofStarts("proof-draft-keeps-row"); got != 2 {
		t.Fatalf("proof starts = %d, want 2", got)
	}
	proved, err := store.LoadProved(e.run)
	if err != nil || proved["draft-keeps-row"].Round != 1 {
		t.Fatalf("proved.json = %+v, %v", proved, err)
	}
}

// TestFailingTestsStartFix checks that a failed test run starts fix-tests with the output, then runs again.
func TestFailingTestsStartFix(t *testing.T) {
	e := newEnv(t, "auto")
	e.config("echo boom; exit 1")
	e.toReview()
	fix := e.ag.starts[len(e.ag.starts)-1]
	if fix.Node != "fix-tests" || !strings.Contains(fix.Task, "boom") {
		t.Fatalf("last start = %s, task lacks the output:\n%s", fix.Node, fix.Task)
	}
	e.config("true")
	e.out("fix-tests", "SUMMARY: fixed\nSTATUS: done\n")
	e.tick()
	if last := e.ag.starts[len(e.ag.starts)-1]; last.Node != "review" {
		t.Fatalf("after the fix, the next start = %s, want review", last.Node)
	}
}

// TestReviewFixRunsTestsAndReviewAgain checks VERDICT: fix, the fix node, the tests, and the review again.
func TestReviewFixRunsTestsAndReviewAgain(t *testing.T) {
	e := newEnv(t, "auto")
	e.config("true")
	e.toReview()
	e.out("review", "SKILLS: technical, code-review\n## Risks\n- none\nVERDICT: fix\nCOMPARE: match\n## Must fix\n- x.txt: change it\nSTATUS: done\n")
	e.tick()
	fix := e.ag.starts[len(e.ag.starts)-1]
	if fix.Node != "fix-review" || !strings.Contains(fix.Task, "- x.txt: change it") {
		t.Fatalf("last start = %s, task:\n%s", fix.Node, fix.Task)
	}
	writeTo(e.t, filepath.Join(e.run.Worktree, "x.txt"), "row fixed\n")
	e.out("fix-review", "SUMMARY: fixed\nSTATUS: done\n")
	e.tick()
	reviews := 0
	for _, n := range e.ag.nodesStarted() {
		if n == "review" {
			reviews++
		}
	}
	if reviews != 2 {
		t.Fatalf("review starts = %d, want 2", reviews)
	}
}

// TestReviewTaskListsUntrackedFile checks that the review task names a new file that git does not track.
func TestReviewTaskListsUntrackedFile(t *testing.T) {
	e := newEnv(t, "auto")
	e.config("true")
	e.toReview()
	review := e.ag.starts[len(e.ag.starts)-1]
	if review.Node != "review" {
		t.Fatalf("last start = %s, want review", review.Node)
	}
	if !strings.Contains(review.Task, "Changed files of the round") || !strings.Contains(review.Task, "  x.txt\n") {
		t.Fatalf("review task lacks the untracked file x.txt:\n%s", review.Task)
	}
}

// TestMismatchReprovesOnceThenStops checks the first mismatch (spec note, laws again) and the second (stop).
func TestMismatchReprovesOnceThenStops(t *testing.T) {
	e := newEnv(t, "auto")
	e.config("true")
	e.toReview()
	e.out("review", "SKILLS: technical, code-review\n## Risks\n- none\nVERDICT: pass\nCOMPARE: mismatch\n## Mismatch\nR9 is not covered by a law\nSTATUS: done\n")
	e.tick()
	spec := readFile(t, e.run.SpecPath())
	if !strings.Contains(spec, "R9 is not covered by a law") {
		t.Fatalf("SPEC.md has no note of the mismatch:\n%s", spec)
	}
	e.modelDone()
	last := e.ag.starts[len(e.ag.starts)-1]
	if last.Node != "laws" || !strings.Contains(last.Task, "## Mismatch from the review") {
		t.Fatalf("laws did not run with the mismatch: %s", last.Node)
	}
	e.out("laws", "STATUS: done\n")
	e.tick()
	e.out("review", "SKILLS: technical, code-review\n## Risks\n- none\nVERDICT: pass\nCOMPARE: mismatch\n## Mismatch\nstill different\nSTATUS: done\n")
	e.tick()
	r := e.latest()
	if r.Status != store.RoundStopped || !strings.Contains(r.StopReason, "still differ") {
		t.Fatalf("round = %s %q, want stopped for the second mismatch", r.Status, r.StopReason)
	}
	if !strings.HasPrefix(readFile(t, e.run.ReportPath(1)), "## Stopped\n") {
		t.Fatal("report does not start with ## Stopped")
	}
}

// TestCommitLeftFilesFailTry checks that a commit which leaves files is a failed try that names them.
func TestCommitLeftFilesFailTry(t *testing.T) {
	e := newEnv(t, "auto")
	e.config("true")
	e.toReview()
	e.out("review", "SKILLS: technical, code-review\n## Risks\n- none\nVERDICT: pass\nCOMPARE: match\nSTATUS: done\n")
	e.tick()
	e.out("commit-app", "STATUS: done\n")
	e.tick()
	if got := e.node("commit-app").LastError; !strings.Contains(got, "x.txt") {
		t.Fatalf("last error = %q, want the file x.txt", got)
	}
}

// TestFollowupStartsRound checks that a follow-up always starts a round at explore, the note in SPEC.md, and the
// round log. No follow-up asks the coordinator.
func TestFollowupStartsRound(t *testing.T) {
	t.Run("a follow-up that names prove starts at explore", func(t *testing.T) {
		e := newEnv(t, "auto")
		e.config("true")
		e.finishSimple()
		e.writeLaws(oneLawText)
		if _, err := store.AppendFollowup(e.run, store.Followup{Text: "also do Y", Start: "prove"}); err != nil {
			t.Fatal(err)
		}
		e.tick()
		r := e.latest()
		if r.N != 2 || r.Start != store.StepExplore || r.Node("questions") == nil || r.Node("model") != nil {
			t.Fatalf("round 2 = %+v, want explore with the questions node and no model node yet", r)
		}
		if len(e.co.inputs) != 0 || len(e.co.stopInputs) != 0 {
			t.Fatal("the coordinator was asked, but a follow-up needs no coordinator call")
		}
		if got := readFile(t, e.run.SpecPath()); !strings.Contains(got, "- 2026-11-23: also do Y") {
			t.Fatalf("SPEC.md note = %q, want a note with no source label", got)
		}
		if got := e.logLines("round"); len(got) != 1 || !strings.Contains(got[0].Text, "a follow-up starts at explore") {
			t.Fatalf("round log = %+v, want the explore reason", got)
		}
	})
	t.Run("no flag starts at explore with questions", func(t *testing.T) {
		e := newEnv(t, "auto")
		e.config("true")
		e.finishSimple()
		e.writeLaws(oneLawText)
		if _, err := store.AppendFollowup(e.run, store.Followup{Text: "also do Y", Start: "explore"}); err != nil {
			t.Fatal(err)
		}
		e.tick()
		if r := e.latest(); r.N != 2 || r.Start != store.StepExplore || r.Node("questions") == nil {
			t.Fatalf("round 2 = %+v, want explore with questions", r)
		}
	})
	t.Run("old line with no start field starts at explore", func(t *testing.T) {
		e := newEnv(t, "auto")
		e.config("true")
		e.finishSimple()
		e.writeLaws(oneLawText)
		writeTo(t, e.run.FollowupsPath(), `{"id":1,"text":"also do Y","source":"qa"}`+"\n")
		e.tick()
		if r := e.latest(); r.N != 2 || r.Start != store.StepExplore {
			t.Fatalf("round 2 starts at %s, want explore", r.Start)
		}
	})
}

// TestWorkspacePlanAddsRepo checks that a repo named by the plan gets its worktree and its run.json entry.
func TestWorkspacePlanAddsRepo(t *testing.T) {
	root := t.TempDir()
	writeTo(t, filepath.Join(root, "web", "README.md"), "web\n")
	gitRun(t, filepath.Join(root, "web"), "init", "-q", "-b", "main")
	gitRun(t, filepath.Join(root, "web"), "add", "-A")
	gitRun(t, filepath.Join(root, "web"), "commit", "-q", "-m", "init")
	run, err := store.CreateRun(store.Run{
		ID: "test-1", Title: "Test run", Branch: "fix/TEST-1", Main: root, Mode: "workspace", Worktree: root,
		Repos: []store.Repo{}, Explore: "auto",
	}, "the request")
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, run: run, ag: newFakeAgents(), co: &fakeCoord{}, clock: time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC)}
	e.d = e.deps()
	e.toExplore()
	e.writeSpec(specText)
	e.out("explore", "STATUS: done\n")
	e.tick()
	e.writeLaws(noLawsText)
	e.out("laws", "STATUS: done\n")
	e.tick()
	webPlan := strings.ReplaceAll(planText, "Repo: app", "Repo: web")
	writeTo(t, e.run.PlanPath(e.latest().N), webPlan)
	e.out("plan", "STATUS: done\n")
	e.tick()
	wt := filepath.Join(root, "worktrees", "test-1", "web")
	if _, err := os.Stat(wt); err != nil {
		t.Fatalf("worktree of web is missing: %v", err)
	}
	loaded, err := store.LoadRun(run.Dir)
	if err != nil || repoByName(loaded, "web") == nil {
		t.Fatalf("run.json has no repo web: %+v, %v", loaded.Repos, err)
	}
	// The explore task names web, a repo folder that run.json did not have when explore started.
	found := false
	for _, sp := range e.ag.starts {
		if sp.Node == "explore" {
			found = true
			want := fmt.Sprintf("Repo folders of the workspace: web (%s/web)", root)
			if !strings.Contains(sp.Task, want) {
				t.Fatalf("explore task does not name the repo folder web: %s", sp.Task)
			}
		}
	}
	if !found {
		t.Fatal("no explore node started")
	}
}

// TestNoTestCommandReportsNotRun checks that a repo with no test command gives the report its first section.
func TestNoTestCommandReportsNotRun(t *testing.T) {
	e := newEnv(t, "auto")
	e.testFile = "x_test.go"
	e.finishSimple()
	report := readFile(t, e.run.ReportPath(1))
	if !strings.HasPrefix(report, "## Tests not run\n- app: no test command found\n") {
		t.Fatalf("report does not start with the not-run section:\n%s", report)
	}
}

// TestNoTestFileReportsNotRun checks that a round that changed no test file runs no test, and says so.
func TestNoTestFileReportsNotRun(t *testing.T) {
	e := newEnv(t, "auto")
	e.finishSimple()
	report := readFile(t, e.run.ReportPath(1))
	if !strings.HasPrefix(report, "## Tests not run\n- app: the round changed no test file\n") {
		t.Fatalf("report does not start with the not-run section:\n%s", report)
	}
}

// TestRestartJudgesFinishedOutput checks that a new driver judges a finished output and starts no second agent.
func TestRestartJudgesFinishedOutput(t *testing.T) {
	e := newEnv(t, "auto")
	e.toCode()
	e.writeCode()
	e.out("code-t1", "SUMMARY: code written\nSTATUS: done\n")
	e.ag = newFakeAgents()
	e.co = &fakeCoord{}
	e.d = e.deps()
	e.tick()
	for _, n := range e.ag.nodesStarted() {
		if n == "code-t1" {
			t.Fatal("the new driver started code-t1 again")
		}
	}
	if got := e.node("code-t1").Status; got != store.NodeDone {
		t.Fatalf("code-t1 status = %s, want done", got)
	}
	if got := e.ag.nodesStarted(); len(got) == 0 || got[0] != "review" {
		t.Fatalf("new driver starts = %v, want review first", got)
	}
}

// TestCommitPRPathPerRepo checks that one commit node uses PR.md, and that several commit nodes give each repo its own file.
func TestCommitPRPathPerRepo(t *testing.T) {
	e := newEnv(t, "auto")
	e.run.Repos = append(e.run.Repos, store.Repo{Name: "web", Path: e.run.Main, Worktree: e.run.Main, Branch: "fix/TEST-1", Base: "main"})
	head := gitOut(t, e.run.Main, "rev-parse", "HEAD")
	base := map[string]string{"app": head, "web": head}
	commitApp := store.Node{ID: "commit-app", Kind: store.KindCommit, Repo: "app"}
	commitWeb := store.Node{ID: "commit-web", Kind: store.KindCommit, Repo: "web"}

	single := store.Round{N: 1, BaseCommits: base, Nodes: []store.Node{commitApp}}
	text, err := buildCommit(e.run, single, commitApp)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, e.run.PRPath(1)) {
		t.Fatalf("one commit node: task lacks %s:\n%s", e.run.PRPath(1), text)
	}

	multi := store.Round{N: 1, BaseCommits: base, Nodes: []store.Node{commitApp, commitWeb}}
	text, err = buildCommit(e.run, multi, commitApp)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(e.run.RoundDir(1), "PR-app.md")
	if !strings.Contains(text, want) {
		t.Fatalf("two commit nodes: task lacks %s:\n%s", want, text)
	}
	if strings.Contains(text, e.run.PRPath(1)) {
		t.Fatalf("two commit nodes: task still names PR.md:\n%s", text)
	}
}

// TestFollowupCommitTaskCoversTheWholeBranch checks the commit task of a follow-up round: it names the commit range
// of the pull request and the pull request text of the earlier round. Round 1 has no earlier text.
func TestFollowupCommitTaskCoversTheWholeBranch(t *testing.T) {
	e := newEnv(t, "auto")
	e.config("true")
	e.finishSimple()
	writeTo(t, e.run.PRPath(1), "# fix: add the row\n")
	node := store.Node{ID: "commit-app", Kind: store.KindCommit, Repo: "app"}
	rangeLine := "git log " + e.run.Repos[0].BaseCommit + "..HEAD"

	first, err := buildCommit(e.run, store.Round{N: 1, Nodes: []store.Node{node}}, node)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(first, rangeLine) || strings.Contains(first, "Pull request text of the earlier round") {
		t.Fatalf("round 1 task: want the range and no earlier text:\n%s", first)
	}
	second, err := buildCommit(e.run, store.Round{N: 2, Nodes: []store.Node{node}}, node)
	if err != nil {
		t.Fatal(err)
	}
	if want := "Pull request text of the earlier round, input for the new text: " + e.run.PRPath(1); !strings.Contains(second, rangeLine) || !strings.Contains(second, want) {
		t.Fatalf("round 2 task lacks the range or %q:\n%s", want, second)
	}
}

// TestProofTaskEndsWithOutputNote checks that the proof task ends with the note about result.md.
func TestProofTaskEndsWithOutputNote(t *testing.T) {
	e := newEnv(t, "auto")
	text, err := buildProof(e.run, store.Node{ID: "proof-draft-keeps-row", Kind: store.KindProof, Law: "draft-keeps-row"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(strings.TrimRight(text, "\n"), proofOutputNote) {
		t.Fatalf("proof task does not end with the output note:\n%s", text)
	}
	if strings.Contains(strings.ToLower(text), "time limit") {
		t.Fatalf("proof task names the time limit, which an agent then gives as its reason to stop:\n%s", text)
	}
}

func TestReportStepsForYouSection(t *testing.T) {
	e := newEnv(t, "auto")
	node := store.Node{ID: "code-1", Step: store.StepExecute, Kind: store.KindCode, Title: "Code", Status: store.NodeDone, Tries: 1}
	r := store.Round{N: 1, Start: store.StepExplore, Status: store.RoundDone, Nodes: []store.Node{node}}

	t.Run("none item leaves the section out", func(t *testing.T) {
		writeTo(t, e.run.OutPath(1, "code-1"), "## Steps for you\n- none\n")
		text := buildReport(e.run, r)
		if strings.Contains(text, "## Steps for you") {
			t.Errorf("report has the Steps for you heading, want it left out:\n%s", text)
		}
	})
	t.Run("None with a period leaves the section out", func(t *testing.T) {
		writeTo(t, e.run.OutPath(1, "code-1"), "## Steps for you\n- None.\n")
		text := buildReport(e.run, r)
		if strings.Contains(text, "## Steps for you") {
			t.Errorf("report has the Steps for you heading, want it left out:\n%s", text)
		}
	})
	t.Run("real step gives the heading and the step", func(t *testing.T) {
		writeTo(t, e.run.OutPath(1, "code-1"), "## Steps for you\n- Run the tests\n")
		text := buildReport(e.run, r)
		if !strings.Contains(text, "## Steps for you\n- Run the tests\n") {
			t.Errorf("report does not have the heading and the step:\n%s", text)
		}
	})
}

// lastStart returns the spec of the newest start of a node.
func (e *env) lastStart(node string) agent.Spec {
	e.t.Helper()
	for i := len(e.ag.starts) - 1; i >= 0; i-- {
		if e.ag.starts[i].Node == node {
			return e.ag.starts[i]
		}
	}
	e.t.Fatalf("node %s was never started", node)
	return agent.Spec{}
}

// TestReviewIgnoresForeignCommit checks that a commit from another session on the branch is not in the
// review task, while the round's own modified and untracked files are.
func TestReviewIgnoresForeignCommit(t *testing.T) {
	e := newEnv(t, "auto")
	e.config("true")
	e.toCodeWith(planText)
	e.writeCode()
	writeTo(t, filepath.Join(e.run.Worktree, "README.md"), "changed by the round\n")
	e.out("code-t1", "SUMMARY: code written\nSTATUS: done\n")
	writeTo(t, filepath.Join(e.run.Worktree, "other.txt"), "foreign\n")
	gitRun(t, e.run.Worktree, "add", "other.txt")
	gitRun(t, e.run.Worktree, "commit", "-q", "-m", "other session")
	e.tick()
	task := e.lastStart("review").Task
	if strings.Contains(task, "other.txt") {
		t.Fatalf("review task names the foreign commit file other.txt:\n%s", task)
	}
	if !strings.Contains(task, "  x.txt\n") || !strings.Contains(task, "  README.md\n") {
		t.Fatalf("review task lacks the round's own files x.txt and README.md:\n%s", task)
	}
	if !strings.Contains(task, "Review only these uncommitted changes.") || !strings.Contains(task, "`git diff HEAD`") {
		t.Fatalf("review task lacks the uncommitted-only rule:\n%s", task)
	}
}

// TestForeignCommitGivesNoCommitNode checks that a repo whose only change is a commit from another session gets no commit node.
func TestForeignCommitGivesNoCommitNode(t *testing.T) {
	e := newEnv(t, "auto")
	base := gitOut(t, e.run.Main, "rev-parse", "HEAD")
	writeTo(t, filepath.Join(e.run.Main, "other.txt"), "foreign\n")
	gitRun(t, e.run.Main, "add", "other.txt")
	gitRun(t, e.run.Main, "commit", "-q", "-m", "other session")
	r := store.Round{N: 1, BaseCommits: map[string]string{"app": base}, Nodes: []store.Node{{ID: "review", Kind: store.KindReview, Status: store.NodeDone}}}
	run := e.run
	if err := finishExecute(&run, e.d, &r); err != nil {
		t.Fatal(err)
	}
	if r.Node("commit-app") != nil {
		t.Fatal("a repo with only a foreign commit got a commit node")
	}
	if r.Node("report") == nil {
		t.Fatal("the round has no report node")
	}
}

// TestCommitWithNothingLeftIsDone checks a commit node whose changes are gone before a commit is made, as when a
// commit hook formats the files back to HEAD. The node is done with no commit, and the log names the files.
func TestCommitWithNothingLeftIsDone(t *testing.T) {
	reviewPass := "SKILLS: technical, code-review\n## Risks\n- none\nVERDICT: pass\nCOMPARE: match\nSTATUS: done\n"
	commitStarts := func(e *env) int {
		n := 0
		for _, id := range e.ag.nodesStarted() {
			if id == "commit-app" {
				n++
			}
		}
		return n
	}
	wantDone := func(t *testing.T, e *env) {
		t.Helper()
		if got := e.node("commit-app"); got.Status != store.NodeDone {
			t.Fatalf("commit-app = %s (%s), want done", got.Status, got.LastError)
		}
		if r := e.latest(); r.Status != store.RoundDone {
			t.Fatalf("round = %s, want done", r.Status)
		}
		var note string
		for _, l := range e.logLines("notice") {
			if l.Node == "commit-app" {
				note = l.Text
			}
		}
		if !strings.Contains(note, "nothing to commit") || !strings.Contains(note, "x.txt") {
			t.Fatalf("notice = %q, want nothing to commit with the file x.txt", note)
		}
	}
	t.Run("the agent reports done with no commit", func(t *testing.T) {
		e := newEnv(t, "auto")
		e.config("true")
		e.toReview()
		e.out("review", reviewPass)
		e.tick()
		if err := os.Remove(filepath.Join(e.run.Worktree, "x.txt")); err != nil {
			t.Fatal(err)
		}
		e.out("commit-app", "STATUS: done\n")
		e.tick()
		wantDone(t, e)
	})
	t.Run("a later try starts no agent", func(t *testing.T) {
		e := newEnv(t, "auto")
		e.config("true")
		e.toReview()
		e.out("review", reviewPass)
		e.tick()
		if err := os.Remove(filepath.Join(e.run.Worktree, "x.txt")); err != nil {
			t.Fatal(err)
		}
		e.out("commit-app", "STATUS: failed: the commit hook prevented an empty commit\n")
		e.tick()
		e.tick()
		wantDone(t, e)
		if got := commitStarts(e); got != 1 {
			t.Fatalf("commit-app agent starts = %d, want 1", got)
		}
	})
}

// TestSecondMismatchResumeRunsReviewAgain checks that a round stopped by the second mismatch runs the review
// again after Resume, and that a passing review with a match adds the commit node and finishes the round.
func TestSecondMismatchResumeRunsReviewAgain(t *testing.T) {
	e := newEnv(t, "auto")
	e.config("true")
	e.toReview()
	e.out("review", "SKILLS: technical, code-review\n## Risks\n- none\nVERDICT: pass\nCOMPARE: mismatch\n## Mismatch\nR9 is not covered by a law\nSTATUS: done\n")
	e.tick()
	e.modelDone()
	e.out("laws", "STATUS: done\n")
	e.tick()
	e.out("review", "SKILLS: technical, code-review\n## Risks\n- none\nVERDICT: pass\nCOMPARE: mismatch\n## Mismatch\nstill different\nSTATUS: done\n")
	e.tick()
	if r := e.latest(); r.Status != store.RoundStopped {
		t.Fatalf("round = %s, want stopped", r.Status)
	}
	if err := Resume(e.run); err != nil {
		t.Fatal(err)
	}
	e.tick()
	if got := e.latest().Status; got != store.RoundRunning {
		t.Fatalf("round status after resume = %s, want running", got)
	}
	if got := e.lastStart("review"); got.Node != "review" {
		t.Fatalf("review did not start again after resume")
	}
	e.out("review", "SKILLS: technical, code-review\n## Risks\n- none\nSUMMARY: review passed\nVERDICT: pass\nCOMPARE: match\nSTATUS: done\n")
	e.tick()
	e.commitAll()
	e.out("commit-app", "SUMMARY: committed\nSTATUS: done\n")
	e.tick()
	if got := e.latest().Status; got != store.RoundDone {
		t.Fatalf("round status = %s, want done", got)
	}
}

// toLawsFix runs round 1 to a proof case, and sends a note of the user for it. The model node runs again, and the
// laws node waits for it with the fix case. SPEC.md holds specText.
func (e *env) toLawsFix() {
	e.t.Helper()
	e.toProofCase()
	if err := ResumeWithNote(e.run, "change the law for this case"); err != nil {
		e.t.Fatal(err)
	}
	e.tick()
}

// TestLawsChangingUserDecisionStopsRound checks that a laws try which rewrites a (user) decision stops the round,
// and that SPEC.md gets the text it had before the laws try.
func TestLawsChangingUserDecisionStopsRound(t *testing.T) {
	e := newEnv(t, "auto")
	e.toLawsFix()
	changed := strings.Replace(specText, "D1: keep the row. (user)", "D1: drop the row. (user)", 1)
	e.modelDone()
	e.writeSpec(changed)
	e.out("laws", "SUMMARY: laws written\nSTATUS: done\n")
	e.tick()
	r := e.latest()
	want := "the proof needs a change of a decision of the user: user decision D1 changed"
	if r.Status != store.RoundStopped || r.StopReason != want {
		t.Fatalf("round = %s %q, want stopped with %q", r.Status, r.StopReason, want)
	}
	if got := readFile(t, e.run.SpecPath()); got != specText {
		t.Fatalf("SPEC.md was not restored:\n%s", got)
	}
}

// TestChangeTextClearedAfterDone checks that the change text of a review is used once: after the review
// is done, a later review run gets a task built from the round, not the change text.
func TestChangeTextClearedAfterDone(t *testing.T) {
	e := newEnv(t, "auto")
	e.config("true")
	e.toReview()
	e.co.decisions = []coord.Decision{{Kind: "change", Reason: "unclear", Task: "OLD OVERRIDE"}}
	e.out("review", "SKILLS: technical, code-review\n## Risks\n- none\nSTATUS: failed: x\n")
	e.tick()
	if got := e.ag.starts[len(e.ag.starts)-1]; got.Node != "review" || got.Task != "OLD OVERRIDE" {
		t.Fatalf("after the change, the review task = %q, want the change text", got.Task)
	}
	e.out("review", "SKILLS: technical, code-review\n## Risks\n- none\nVERDICT: fix\nCOMPARE: match\n## Must fix\n- x.txt: change it\nSTATUS: done\n")
	e.tick()
	override := filepath.Join(e.run.RoundDir(1), "tasks", "review-override.md")
	if _, err := os.Stat(override); !os.IsNotExist(err) {
		t.Fatalf("the change text of review is still on disk after the review is done: %v", err)
	}
	writeTo(e.t, filepath.Join(e.run.Worktree, "x.txt"), "row fixed\n")
	e.out("fix-review", "SUMMARY: fixed\nSTATUS: done\n")
	e.tick()
	last := e.ag.starts[len(e.ag.starts)-1]
	if last.Node != "review" {
		t.Fatalf("last start = %s, want review", last.Node)
	}
	if last.Task == "OLD OVERRIDE" || !strings.Contains(last.Task, "Changed files of the round") || !strings.Contains(last.Task, "  x.txt\n") {
		t.Fatalf("later review run did not get a fresh task:\n%s", last.Task)
	}
}

// TestOverrideClearedWhenLawsBumped checks that a stale change text of the laws node is removed when the note of
// the user on a proof case bumps the node, so the fix try gets the fix task with the use case.
func TestOverrideClearedWhenLawsBumped(t *testing.T) {
	e := newEnv(t, "auto")
	e.toLawsFix()
	// The model node runs first after the counterexample. Finish it, so the laws fix try runs.
	e.modelDone()
	// The laws fix try started with no change text on disk. This file stands for a stale one.
	override := filepath.Join(e.run.RoundDir(1), "tasks", "laws-override.md")
	writeTo(t, override, "OLD OVERRIDE")
	e.out("laws", "SUMMARY: laws written\nSTATUS: done\n")
	e.tick()
	e.writeProof("draft-keeps-row", "VERDICT: COUNTEREXAMPLE\nMUTATION: n/a\n## Use case\nA draft with two rows.\nSTATUS: done\n")
	e.tick()
	// The note of the user on the second case bumps the laws node, and the model node runs first again.
	if err := ResumeWithNote(e.run, "change the law for this case"); err != nil {
		t.Fatal(err)
	}
	e.tick()
	e.modelDone()
	last := e.ag.starts[len(e.ag.starts)-1]
	if last.Node != "laws" || last.Task == "OLD OVERRIDE" || !strings.Contains(last.Task, "Fix case") || !strings.Contains(last.Task, "A draft with two rows.") {
		t.Fatalf("laws fix try lacks the fix task:\n%s", last.Task)
	}
	if _, err := os.Stat(override); !os.IsNotExist(err) {
		t.Fatalf("the stale change text is still on disk after the bump: %v", err)
	}
}

// TestDoneNodeClearsHintAndLastError checks that a done node keeps no hint and no last error,
// and that the next run of the node, started by the flow, has no Earlier tries section.
// The tries and the decisions of the node are kept, and the report reads them.
func TestDoneNodeClearsHintAndLastError(t *testing.T) {
	e := newEnv(t, "auto")
	e.config("true")
	e.toReview()
	e.co.decisions = []coord.Decision{{Kind: "retry", Reason: "again", Hint: "H1"}}
	e.out("review", "SKILLS: technical, code-review\n## Risks\n- none\nSTATUS: failed: x\n")
	e.tick()
	if got := e.node("review"); got.LastError != "x" || got.Hint != "H1" {
		t.Fatalf("before done: lastError = %q, hint = %q", got.LastError, got.Hint)
	}
	e.out("review", "SKILLS: technical, code-review\n## Risks\n- none\nVERDICT: fix\nCOMPARE: match\n## Must fix\n- x.txt: change it\nSTATUS: done\n")
	e.tick()
	fix := e.node("fix-review")
	if fix.Status != store.NodeRunning && fix.Status != store.NodeWaiting {
		t.Fatalf("fix-review status = %s", fix.Status)
	}
	writeTo(e.t, filepath.Join(e.run.Worktree, "x.txt"), "row fixed\n")
	e.out("fix-review", "SUMMARY: fixed\nSTATUS: done\n")
	e.tick()
	got := e.node("review")
	if got.Hint != "" || got.LastError != "" {
		t.Fatalf("a done review run again keeps hint %q and last error %q", got.Hint, got.LastError)
	}
	last := e.ag.starts[len(e.ag.starts)-1]
	if last.Node != "review" || strings.Contains(last.Task, "## The last error\nx\n") || strings.Contains(last.Task, "## Hint for this try\nH1") {
		t.Fatalf("the later review run carries the old failure:\n%s", last.Task)
	}
	if strings.Contains(last.Task, "## Earlier tries") {
		t.Fatalf("the later review run has an Earlier tries section:\n%s", last.Task)
	}
}

// TestReminderWaitCountsFromIdleAgain checks that an agent that worked after its reminder gets the 2 minute
// wait from the moment it is idle again, and that it gets only one reminder in the try.
func TestReminderWaitCountsFromIdleAgain(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExplore()
	e.ag.nodeState["explore"] = hc.Idle
	e.tick()
	if len(e.ag.nudged) != 1 {
		t.Fatalf("reminders = %d, want 1", len(e.ag.nudged))
	}
	e.ag.nodeState["explore"] = hc.Working
	e.clock = e.clock.Add(time.Minute)
	e.tick()
	e.ag.nodeState["explore"] = hc.Idle
	e.clock = e.clock.Add(5 * time.Minute)
	e.tick()
	e.clock = e.clock.Add(2*time.Minute - time.Second)
	e.tick()
	if got := e.node("explore").LastError; got != "" {
		t.Fatalf("failed %s after the agent was idle again for less than 2 minutes", got)
	}
	e.clock = e.clock.Add(2 * time.Second)
	e.tick()
	if got := e.node("explore").LastError; got != "the agent ended its turn with no output file" {
		t.Fatalf("last error = %q, want the idle failure after 2 minutes", got)
	}
	if len(e.ag.nudged) != 1 {
		t.Fatalf("reminders = %d, want still 1", len(e.ag.nudged))
	}
}

// TestNewTryGetsOwnReminder checks that a new try of a node gets its own reminder.
func TestNewTryGetsOwnReminder(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExplore()
	e.ag.nodeState["explore"] = hc.Idle
	e.tick()
	e.clock = e.clock.Add(2*time.Minute + time.Second)
	e.tick()
	if got := len(e.ag.starts); got != 3 {
		t.Fatalf("starts = %d, want the retry to start at once (questions, explore, explore)", got)
	}
	e.tick()
	if got := len(e.ag.nudged); got != 2 {
		t.Fatalf("reminders = %d, want one for each try", got)
	}
}

// TestFailedLogAppendAfterStartKeepsRunning checks that a log write that fails right after a start
// does not leave the node waiting in round.json, so no second agent starts for the same try.
func TestFailedLogAppendAfterStartKeepsRunning(t *testing.T) {
	e := newEnv(t, "auto")
	e.tick()
	logPath := e.run.LogPath(1)
	if err := os.Remove(logPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(logPath, 0o755); err != nil {
		t.Fatal(err)
	}
	run, err := store.LoadRun(e.run.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Tick(run, e.d); err == nil {
		t.Fatal("the tick should fail on the log write")
	}
	if len(e.ag.starts) != 1 {
		t.Fatalf("starts = %d, want the one questions start", len(e.ag.starts))
	}
	if got := e.node("questions").Status; got != store.NodeRunning {
		t.Fatalf("questions status in round.json = %s, want running", got)
	}
}

// TestPlanTryWithoutNewPlanFails checks that a plan try which says done with no new plan file fails.
// The plan of the earlier try is moved aside when the next try starts.
func TestPlanTryWithoutNewPlanFails(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExplore()
	e.writeSpec(specText)
	e.out("explore", "STATUS: done\n")
	e.tick()
	e.writeLaws(noLawsText)
	e.out("laws", "STATUS: done\n")
	e.tick()
	writeTo(t, e.run.PlanPath(e.latest().N), planText)
	e.out("plan", "STATUS: failed: first\n")
	e.tick()
	n := e.latest().N
	if exists := fileExists(e.run.PlanPath(n)); exists {
		t.Fatal("the plan of the earlier try was not moved aside")
	}
	if !fileExists(filepath.Join(e.run.RoundDir(n), "plan.impl-t1.md")) {
		t.Fatal("plan.impl-t1.md is missing")
	}
	e.out("plan", "SUMMARY: plan written\nSTATUS: done\n")
	e.tick()
	got := e.node("plan").LastError
	if !strings.Contains(got, "the plan file is missing") {
		t.Fatalf("last error = %q, want the plan file is missing", got)
	}
}

// fileExists reports whether a path exists.
func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// TestReviewWithoutCompareFailsTry checks that a review with no COMPARE line is a failed try, not a match.
func TestReviewWithoutCompareFailsTry(t *testing.T) {
	e := newEnv(t, "auto")
	e.config("true")
	e.toReview()
	e.out("review", "SKILLS: technical, code-review\n## Risks\n- none\nVERDICT: pass\nSTATUS: done\n")
	e.tick()
	if got := e.node("review").LastError; got != "the review has no COMPARE line" {
		t.Fatalf("last error = %q, want the missing COMPARE line", got)
	}
	for _, n := range e.ag.nodesStarted() {
		if n == "commit-app" {
			t.Fatal("a commit started after a review with no COMPARE line")
		}
	}
}

// TestPlanCommandNotAllowedIsNotRun checks that a plan test command with a blocked word or a shell
// operator does not run, and that the report starts with the not-run section.
func TestPlanCommandNotAllowedIsNotRun(t *testing.T) {
	for _, cmd := range []string{"forge remove --run x", "node --test; curl x"} {
		t.Run(cmd, func(t *testing.T) {
			e := newEnv(t, "auto")
			e.testFile = "x_test.go"
			e.toReviewWith(planWithCommand(cmd))
			report := buildReport(e.run, e.latest())
			want := "## Tests not run\n- app: the test command was refused ("
			if !strings.HasPrefix(report, want) || !strings.Contains(report, "): "+cmd+"\n") {
				t.Fatalf("report does not start with the not-run section:\n%s", report)
			}
		})
	}
}

// TestPlanCommandAllowedRuns checks that a plan test command with no blocked word runs.
func TestPlanCommandAllowedRuns(t *testing.T) {
	for _, tc := range []struct{ name, args string }{{"node", "--test"}, {"pm", "test"}} {
		t.Run(tc.name+" "+tc.args, func(t *testing.T) {
			e := newEnv(t, "auto")
			e.testFile = "x_test.go"
			bin := t.TempDir()
			marker := filepath.Join(bin, "ran.txt")
			script := "#!/bin/sh\necho \"$0 $@\" >> " + marker + "\nexit 0\n"
			for _, name := range []string{"node", "pm"} {
				if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			e.d.AgentPath = bin + ":" + os.Getenv("PATH")
			cmd := tc.name + " " + tc.args
			e.toReviewWith(planWithCommand(cmd))
			if got := readFile(t, marker); !strings.Contains(got, filepath.Join(bin, tc.name)+" "+tc.args) {
				t.Fatalf("the command did not run; marker:\n%s", got)
			}
			recs, err := readTests(e.run, e.latest().N)
			if err != nil {
				t.Fatal(err)
			}
			if rec := recs["app"]; !rec.Ran || !rec.OK || rec.Command != cmd {
				t.Fatalf("test record = %+v, want the command run and passed", rec)
			}
		})
	}
}

// mismatchToSecond runs round 1 to the second review mismatch. The review node is done and the round is running.
func (e *env) mismatchToSecond() {
	e.config("true")
	e.toReview()
	e.out("review", "SKILLS: technical, code-review\n## Risks\n- none\nVERDICT: pass\nCOMPARE: mismatch\n## Mismatch\nR9 is not covered by a law\nSTATUS: done\n")
	e.tick()
	e.modelDone()
	e.out("laws", "STATUS: done\n")
	e.tick()
	e.out("review", "SKILLS: technical, code-review\n## Risks\n- none\nVERDICT: pass\nCOMPARE: mismatch\n## Mismatch\nstill different\nSTATUS: done\n")
}

// TestSecondMismatchRetryRunsReviewWithHint checks that a coordinator retry for the second mismatch runs the review
// again with its hint, and that the round keeps reproved set.
func TestSecondMismatchRetryRunsReviewWithHint(t *testing.T) {
	e := newEnv(t, "auto")
	e.mismatchToSecond()
	e.co.stops = []coord.StopDecision{{Kind: "retry", Reason: "a commit of another session", Hint: "ignore the commit of another session"}}
	e.tick()
	r := e.latest()
	if r.Status != store.RoundRunning {
		t.Fatalf("round = %s %q, want running after a retry", r.Status, r.StopReason)
	}
	if !r.Reproved {
		t.Fatal("reproved was cleared by the retry")
	}
	last := e.lastStart("review")
	if !strings.Contains(last.Task, "ignore the commit of another session") {
		t.Fatalf("review task lacks the hint:\n%s", last.Task)
	}
	if got := e.node("review"); got.Status != store.NodeRunning || got.Hint != "ignore the commit of another session" {
		t.Fatalf("review node = %s hint %q, want running with the hint", got.Status, got.Hint)
	}
	if len(e.co.stopInputs) != 1 || !strings.Contains(e.co.stopInputs[0].About, "still differ") {
		t.Fatalf("coordinator was asked %d times, want once about the stop", len(e.co.stopInputs))
	}
	if !strings.Contains(readFile(t, e.run.SpecPath()), "R9 is not covered by a law") {
		t.Fatal("SPEC.md lost the first mismatch note")
	}
	if last := e.node("review").Decisions; len(last) != 1 || last[0].Kind != store.DecisionRetry {
		t.Fatalf("review decisions = %+v, want one retry", last)
	}
}

// TestSecondMismatchCoordinatorStopUsesItsReason checks that a stop answer stops the round with the program's
// reason and the coordinator's reason, and keeps the prefix that a resume reads.
func TestSecondMismatchCoordinatorStopUsesItsReason(t *testing.T) {
	e := newEnv(t, "auto")
	e.mismatchToSecond()
	e.co.stops = []coord.StopDecision{{Kind: "stop", Reason: "the spec and the code conflict for R2"}}
	e.tick()
	r := e.latest()
	if r.Status != store.RoundStopped {
		t.Fatalf("round = %s, want stopped", r.Status)
	}
	if !strings.HasPrefix(r.StopReason, secondMismatchReason) || !strings.HasSuffix(r.StopReason, "the spec and the code conflict for R2") {
		t.Fatalf("stop reason = %q, want the program reason and the coordinator reason", r.StopReason)
	}
}

// TestUnreadableStopAnswerStopsWithProgramReason checks that an answer that cannot be used stops the round
// with the program's own reason, and never retries.
func TestUnreadableStopAnswerStopsWithProgramReason(t *testing.T) {
	e := newEnv(t, "auto")
	e.mismatchToSecond()
	e.co.stops = []coord.StopDecision{{Kind: "stop", Reason: "no DECISION line", Fallback: true}}
	e.tick()
	r := e.latest()
	want := secondMismatchReason + " after one proof round: still different"
	if r.Status != store.RoundStopped || r.StopReason != want {
		t.Fatalf("round = %s %q, want stopped with %q", r.Status, r.StopReason, want)
	}
}

// TestResultRetryLimitStopsOnThirdMismatch checks that two retries are used, and that the third time the round
// stops with the limit text and without asking the coordinator.
func TestResultRetryLimitStopsOnThirdMismatch(t *testing.T) {
	e := newEnv(t, "auto")
	e.mismatchToSecond()
	e.co.stops = []coord.StopDecision{
		{Kind: "retry", Hint: "hint one"},
		{Kind: "retry", Hint: "hint two"},
	}
	e.tick()
	e.out("review", "SKILLS: technical, code-review\n## Risks\n- none\nVERDICT: pass\nCOMPARE: mismatch\n## Mismatch\nstill different\nSTATUS: done\n")
	e.tick()
	e.out("review", "SKILLS: technical, code-review\n## Risks\n- none\nVERDICT: pass\nCOMPARE: mismatch\n## Mismatch\nstill different\nSTATUS: done\n")
	e.tick()
	if got := len(e.co.stopInputs); got != 2 {
		t.Fatalf("coordinator was asked %d times before the limit, want 2", got)
	}
	e.out("review", "SKILLS: technical, code-review\n## Risks\n- none\nVERDICT: pass\nCOMPARE: mismatch\n## Mismatch\nstill different\nSTATUS: done\n")
	e.tick()
	r := e.latest()
	if r.Status != store.RoundStopped || !strings.Contains(r.StopReason, "the coordinator already sent it back 2 times") {
		t.Fatalf("round = %s %q, want stopped with the limit text", r.Status, r.StopReason)
	}
	if got := len(e.co.stopInputs); got != 2 {
		t.Fatalf("coordinator was asked %d times in all, want 2: the third stop must not ask", got)
	}
}

// TestNeedsUserRetryRunsLawsAgain checks that a retry for a needs-the-user laws output runs the laws node again with the hint.
func TestNeedsUserRetryRunsLawsAgain(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExplore()
	e.writeSpec(specText)
	e.out("explore", "SUMMARY: spec written\nSTATUS: done\n")
	e.tick()
	e.modelDone()
	e.out("laws", "STATUS: failed: needs the user to pick the row rule\n")
	e.co.stops = []coord.StopDecision{{Kind: "retry", Hint: "R1 already answers this, read D1 again"}}
	e.tick()
	if r := e.latest(); r.Status != store.RoundRunning {
		t.Fatalf("round = %s %q, want running after a retry", r.Status, r.StopReason)
	}
	last := e.lastStart("laws")
	if !strings.Contains(last.Task, "R1 already answers this, read D1 again") {
		t.Fatalf("laws task lacks the hint:\n%s", last.Task)
	}
	if len(e.co.stopInputs) != 1 || !strings.Contains(e.co.stopInputs[0].About, "needs the user") {
		t.Fatalf("coordinator was not asked about the needs-the-user stop: %+v", e.co.stopInputs)
	}
}

// TestChangedUserDecisionStopsWithoutCoordinator checks that a laws try that changes a (user) decision stops the
// round with no coordinator call, even when the output says needs the user.
func TestChangedUserDecisionStopsWithoutCoordinator(t *testing.T) {
	e := newEnv(t, "auto")
	e.toLawsFix()
	e.modelDone()
	e.writeSpec(strings.Replace(specText, "D1: keep the row. (user)", "D1: drop the row. (user)", 1))
	e.out("laws", "STATUS: failed: needs the user to decide\n")
	e.tick()
	r := e.latest()
	want := "the proof needs a change of a decision of the user: user decision D1 changed"
	if r.Status != store.RoundStopped || r.StopReason != want {
		t.Fatalf("round = %s %q, want stopped with %q", r.Status, r.StopReason, want)
	}
	if len(e.co.stopInputs) != 0 {
		t.Fatalf("coordinator was asked %d times, want none", len(e.co.stopInputs))
	}
}

// TestWhatChangedSkipsForeignCommit checks that a commit from another session made before the commit node starts
// is not listed in What changed, and that the round's own commit is.
func TestWhatChangedSkipsForeignCommit(t *testing.T) {
	e := newEnv(t, "auto")
	base := gitOut(t, e.run.Main, "rev-parse", "HEAD")
	writeTo(t, filepath.Join(e.run.Worktree, "other.txt"), "foreign\n")
	gitRun(t, e.run.Worktree, "add", "other.txt")
	gitRun(t, e.run.Worktree, "commit", "-q", "-m", "other session")
	node := store.Node{ID: "commit-app", Kind: store.KindCommit, Repo: "app", Status: store.NodeRunning}
	r := store.Round{N: 1, BaseCommits: map[string]string{"app": base}, Nodes: []store.Node{node}}
	if err := snapshotStart(e.run, 1, node); err != nil {
		t.Fatal(err)
	}
	e.writeCode()
	e.commitAll()
	if err := recordHeadAfter(e.run, r, node); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(whatChanged(e.run, r), "\n")
	if strings.Contains(got, "other session") || strings.Contains(got, "other.txt") {
		t.Fatalf("What changed lists the foreign commit:\n%s", got)
	}
	if !strings.Contains(got, "fix: add the row") || !strings.Contains(got, "x.txt") {
		t.Fatalf("What changed lacks the round's own commit:\n%s", got)
	}
}

// TestZeroFactQuestionsExploreStartsAfterQuestions checks that a questions file with no fact question starts
// the explore node at once, and that no fact node exists.
func TestZeroFactQuestionsExploreStartsAfterQuestions(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExplore()
	want := []string{"questions", "explore"}
	if got := e.ag.nodesStarted(); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("agent starts = %v, want %v", got, want)
	}
	for _, n := range e.latest().Nodes {
		if n.Kind == store.KindFact {
			t.Fatalf("a fact node %s exists with no fact question", n.ID)
		}
	}
}

// TestMoreFactsRunsRoundTwoThenExploreLast checks that MORE: facts in fact round 1 adds the fact round 2 nodes,
// and that explore runs again after them with the text of the last fact round.
func TestMoreFactsRunsRoundTwoThenExploreLast(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExploreWith(questionsTwoFacts)
	e.factDone(1, 1)
	e.factDone(1, 2)
	e.tick()
	writeTo(t, e.run.QuestionsPath(2), "Q3 [fact]: which test covers the row?\n")
	e.out("explore", "SUMMARY: more facts needed\nMORE: facts\nSTATUS: done\n")
	e.tick()
	if got := e.node("explore").Status; got != store.NodeWaiting {
		t.Fatalf("explore status = %s, want waiting for fact round 2", got)
	}
	if got := e.node("fact-r2-q3").Status; got != store.NodeRunning {
		t.Fatalf("fact-r2-q3 status = %s, want running", got)
	}
	e.factDone(2, 3)
	e.tick()
	var first agent.Spec
	for _, sp := range e.ag.starts {
		if sp.Node == "explore" {
			first = sp
			break
		}
	}
	if !strings.Contains(first.Task, e.run.QuestionsPath(2)) {
		t.Fatalf("first explore task does not name the round 2 questions:\n%s", first.Task)
	}
	last := e.lastStart("explore")
	if !strings.Contains(last.Task, "This is the last fact round. Write the spec now.") {
		t.Fatalf("second explore task lacks the last-round text:\n%s", last.Task)
	}
	if got := e.node("explore").LastError; got != "" {
		t.Fatalf("explore failed a try: %q", got)
	}
	e.writeSpec(specText)
	e.out("explore", "SUMMARY: spec written\nSTATUS: done\n")
	e.tick()
	e.modelDone()
	e.node("laws")
}

// TestMoreFactsInRoundTwoFails checks that MORE: facts in fact round 2 is a failed try.
func TestMoreFactsInRoundTwoFails(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExploreWith(questionsTwoFacts)
	e.factDone(1, 1)
	e.factDone(1, 2)
	e.tick()
	writeTo(t, e.run.QuestionsPath(2), "Q3 [fact]: which test covers the row?\n")
	e.out("explore", "MORE: facts\nSTATUS: done\n")
	e.tick()
	e.factDone(2, 3)
	e.tick()
	e.out("explore", "MORE: facts\nSTATUS: done\n")
	e.tick()
	want := "MORE: facts is not accepted in fact round 2, the spec must be written now"
	if got := e.node("explore").LastError; got != want {
		t.Fatalf("explore last error = %q, want %q", got, want)
	}
}

// TestMoreFactsWithoutRoundTwoQuestionsFails checks that MORE: facts with no questions-r2.md is a failed try.
func TestMoreFactsWithoutRoundTwoQuestionsFails(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExploreWith(questionsTwoFacts)
	e.factDone(1, 1)
	e.factDone(1, 2)
	e.tick()
	e.out("explore", "MORE: facts\nSTATUS: done\n")
	e.tick()
	if got := e.node("explore").LastError; !strings.HasPrefix(got, "MORE: facts needs ") {
		t.Fatalf("explore last error = %q, want the MORE: facts needs text", got)
	}
}

// TestFactWithoutRefFailsOnlyThatFact checks that a facts file with no REF line fails that fact node,
// and that the other fact node is not failed and explore waits for both.
func TestFactWithoutRefFailsOnlyThatFact(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExploreWith(questionsTwoFacts)
	writeTo(t, e.run.FactPath(1, 1), "ANSWER: the draft file holds the row.\n")
	e.out("fact-r1-q1", "SUMMARY: found\nSTATUS: done\n")
	e.factDone(1, 2)
	e.tick()
	if got := e.node("fact-r1-q1").LastError; got != "the fact has no REF line" {
		t.Fatalf("fact-r1-q1 last error = %q, want the missing REF line", got)
	}
	if got := e.node("fact-r1-q2"); got.Status != store.NodeDone || got.Tries != 0 || got.LastError != "" {
		t.Fatalf("fact-r1-q2 = status %s, tries %d, error %q; want done with no failure", got.Status, got.Tries, got.LastError)
	}
	if got := e.node("explore").Status; got != store.NodeWaiting {
		t.Fatalf("explore status = %s, want waiting for fact-r1-q1", got)
	}
}

// TestIdleFactGetsReminderInModeMe checks that in mode me an idle fact node gets one reminder.
func TestIdleFactGetsReminderInModeMe(t *testing.T) {
	e := newEnv(t, "me")
	e.toExploreWith(questionsTwoFacts)
	e.ag.nodeState["fact-r1-q1"] = hc.Idle
	e.tick()
	if len(e.ag.nudged) != 1 {
		t.Fatalf("reminders = %d, want 1 for the idle fact node", len(e.ag.nudged))
	}
}

// TestFollowupAtExploreMovesQuestionsAside checks that a follow-up round at EXPLORE moves the questions and the
// facts of the earlier explore into explore/round-1, and that the round starts with the questions node.
func TestFollowupAtExploreMovesQuestionsAside(t *testing.T) {
	e := newEnv(t, "auto")
	e.config("true")
	e.finishSimple()
	writeTo(t, e.run.FactPath(1, 1), "ANSWER: x\nREF: y\n")
	if _, err := store.AppendFollowup(e.run, store.Followup{Text: "also do Y", Start: "explore"}); err != nil {
		t.Fatal(err)
	}
	e.tick()
	e.tick()
	if r := e.latest(); r.N != 2 || r.Start != store.StepExplore {
		t.Fatalf("round 2 = %d starting at %s, want explore", r.N, r.Start)
	}
	if got := e.lastStart("questions").Node; got != "questions" {
		t.Fatalf("round 2 did not start with questions")
	}
	if !fileExists(filepath.Join(e.run.ExploreDir(), "round-1", "questions-r1.md")) {
		t.Fatal("the earlier questions file is not moved to explore/round-1")
	}
	if !fileExists(filepath.Join(e.run.ExploreDir(), "round-1", "facts", "r1-q1.md")) {
		t.Fatal("the earlier fact file is not moved to explore/round-1/facts")
	}
	if fileExists(e.run.QuestionsPath(1)) {
		t.Fatal("the earlier questions file is still in explore/")
	}
}

// TestRestartInFactRoundTwoAddsNoFactNodes checks that a new driver in the middle of fact round 2 adds no fact
// node a second time, and starts no fact node that is already running.
func TestRestartInFactRoundTwoAddsNoFactNodes(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExploreWith(questionsTwoFacts)
	e.factDone(1, 1)
	e.factDone(1, 2)
	e.tick()
	writeTo(t, e.run.QuestionsPath(2), "Q3 [fact]: which test covers the row?\n")
	e.out("explore", "MORE: facts\nSTATUS: done\n")
	e.tick()
	e.ag = newFakeAgents()
	e.co = &fakeCoord{}
	e.d = e.deps()
	e.tick()
	count := 0
	for _, n := range e.latest().Nodes {
		if n.ID == "fact-r2-q3" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("fact-r2-q3 nodes = %d, want 1", count)
	}
	for _, n := range e.ag.nodesStarted() {
		if n == "fact-r2-q3" {
			t.Fatal("the new driver started fact-r2-q3 again")
		}
	}
}

// planParallel has T1 and T2 with no common file, and T3 that needs both.
const planParallel = `## Tasks
### T1: Add the first row
Repo: app
Files: a.txt
Steps:
1. Write a.txt
### T2: Add the second row
Repo: app
Files: b.txt
Steps:
1. Write b.txt
### T3: Join the rows
Repo: app
Files: c.txt
After: T1, T2
Steps:
1. Write c.txt
`

// planShared has T1 and T2 with a common file, so T2 waits for T1.
const planShared = `## Tasks
### T1: Add the row
Repo: app
Files: a.txt
Steps:
1. Write a.txt
### T2: Change the row
Repo: app
Files: ./a.txt
Steps:
1. Write a.txt again
`

// TestParallelTasksRunTogetherUntilAfter checks that T1 and T2 run at the same time, that T3 waits for both,
// and that the tests node waits for every code node.
func TestParallelTasksRunTogetherUntilAfter(t *testing.T) {
	e := newEnv(t, "auto")
	e.config("true")
	e.toCodeWith(planParallel)
	if e.node("code-t1").Status != store.NodeRunning || e.node("code-t2").Status != store.NodeRunning {
		t.Fatal("T1 and T2 do not run at the same time")
	}
	if got := e.node("code-t3").Status; got != store.NodeWaiting {
		t.Fatalf("T3 status = %s, want waiting", got)
	}
	if got := strings.Join(e.node("tests").Deps, ","); got != "code-t1,code-t2,code-t3" {
		t.Fatalf("tests deps = %s, want every code node", got)
	}
	e.out("code-t1", "SUMMARY: done\nSTATUS: done\n")
	e.tick()
	if got := e.node("code-t3").Status; got != store.NodeWaiting {
		t.Fatalf("T3 status after T1 only = %s, want waiting", got)
	}
	e.out("code-t2", "SUMMARY: done\nSTATUS: done\n")
	e.tick()
	if got := e.node("code-t3").Status; got != store.NodeRunning {
		t.Fatalf("T3 status after T1 and T2 = %s, want running", got)
	}
}

// TestSharedFileTaskWaitsForEarlier checks that T2 does not start while T1 runs, when both share a file.
func TestSharedFileTaskWaitsForEarlier(t *testing.T) {
	e := newEnv(t, "auto")
	e.config("true")
	e.toCodeWith(planShared)
	if got := e.node("code-t1").Status; got != store.NodeRunning {
		t.Fatalf("T1 status = %s, want running", got)
	}
	if got := e.node("code-t2").Status; got != store.NodeWaiting {
		t.Fatalf("T2 status = %s, want waiting for T1", got)
	}
}

// TestPlanAfterUnknownTaskFailsPlan checks that an After: line that names a task which the plan does not have
// is a failed try of the plan.
func TestPlanAfterUnknownTaskFailsPlan(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExplore()
	e.writeSpec(specText)
	e.out("explore", "STATUS: done\n")
	e.tick()
	e.writeLaws(noLawsText)
	e.out("laws", "STATUS: done\n")
	e.tick()
	writeTo(t, e.run.PlanPath(e.latest().N), strings.Replace(planText, "Files: x.txt\n", "Files: x.txt\nAfter: T9\n", 1))
	e.out("plan", "SUMMARY: plan written\nSTATUS: done\n")
	e.tick()
	if got := e.node("plan").LastError; !strings.Contains(got, "T9") {
		t.Fatalf("plan last error = %q, want the unknown task T9", got)
	}
}

// TestTestsOutFileWritten checks that the tests node writes out/tests.md with the command, the result, and the output.
func TestTestsOutFileWritten(t *testing.T) {
	e := newEnv(t, "auto")
	e.config("echo hello-from-tests")
	e.toReview()
	got := readFile(t, e.run.TestsOutPath(1))
	for _, want := range []string{"## app", "Command: echo hello-from-tests", "Result: passed", "hello-from-tests"} {
		if !strings.Contains(got, want) {
			t.Fatalf("tests.md lacks %q:\n%s", want, got)
		}
	}
}

// TestReviewWithoutSkillsFailsTry checks that a review with no SKILLS line is a failed try.
func TestReviewWithoutSkillsFailsTry(t *testing.T) {
	e := newEnv(t, "auto")
	e.config("true")
	e.toReview()
	e.out("review", "## Risks\n- none\nVERDICT: pass\nCOMPARE: match\nSTATUS: done\n")
	e.tick()
	if got := e.node("review").LastError; got != "the review has no SKILLS line" {
		t.Fatalf("review last error = %q, want the missing SKILLS line", got)
	}
}

// TestReviewSkillsWithoutCodeReviewFailsTry checks that a SKILLS line without code-review is a failed try.
func TestReviewSkillsWithoutCodeReviewFailsTry(t *testing.T) {
	e := newEnv(t, "auto")
	e.config("true")
	e.toReview()
	e.out("review", "SKILLS: technical\n## Risks\n- none\nVERDICT: pass\nCOMPARE: match\nSTATUS: done\n")
	e.tick()
	if got := e.node("review").LastError; got != "SKILLS must name code-review, got: technical" {
		t.Fatalf("review last error = %q, want the code-review rule", got)
	}
}

// TestTheConfigTestCommandIsReadByTheFolderOfTheRepo checks which entry of the config file a repo gets. The key is
// the folder of its main checkout, not the name of the repo entry: an entry of forge pr add is named
// <folder>-pr-<number>, and it must run the test command of its repo. Here the entry is named app, and its folder
// has another name.
func TestTheConfigTestCommandIsReadByTheFolderOfTheRepo(t *testing.T) {
	e := newEnv(t, "auto")
	folder := filepath.Base(e.run.Main)
	writeTo(t, filepath.Join(e.run.Main, ".forge", "config.json"), fmt.Sprintf(`{"test":{"command":"true"},"tests":{%q:"exit 1"}}`, folder))
	e.toReviewWith(planText)
	if last := e.ag.starts[len(e.ag.starts)-1]; last.Node != "fix-tests" {
		t.Fatalf("last start = %s, want fix-tests: the test command of the folder %s fails", last.Node, folder)
	}
}
