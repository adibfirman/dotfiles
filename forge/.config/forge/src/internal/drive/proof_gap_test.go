package drive

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"forge/internal/bendx"
	"forge/internal/store"
)

const unverifiedResult = "VERDICT: UNVERIFIED\nMUTATION: n/a\n## Blocked\nThe search is too big.\nSTATUS: done\n"

// proofToRunning makes draft-keeps-row run its proof, with the laws node done.
func proofToRunning(t *testing.T, e *env) {
	t.Helper()
	e.toExplore()
	e.writeSpec(specText)
	e.out("explore", "STATUS: done\n")
	e.tick()
	e.writeLaws(oneLawText, "draft-keeps-row")
	e.out("laws", "STATUS: done\n")
	e.tick()
	if e.node("proof-draft-keeps-row").Status != store.NodeRunning {
		t.Fatalf("the proof should run")
	}
}

// finishRoundWithProofGap runs round 1 to its end with the law draft-keeps-row as a proof gap: two unverified
// results, then the plan, the code, the review, and the commit.
func finishRoundWithProofGap(t *testing.T, e *env) {
	t.Helper()
	e.config("true")
	proofToRunning(t, e)
	e.writeProof("draft-keeps-row", unverifiedResult)
	e.tick()
	e.writeProof("draft-keeps-row", unverifiedResult)
	e.tick()
	writeTo(t, e.run.PlanPath(1), planText)
	e.out("plan", "SUMMARY: plan written\nSTATUS: done\n")
	e.tick()
	e.writeCode()
	e.out("code-t1", "SUMMARY: code written\nSTATUS: done\n")
	e.tick()
	e.out("review", "SKILLS: technical, code-review\nSUMMARY: review passed\nVERDICT: pass\nCOMPARE: match\n"+lawsInCode+"STATUS: done\n")
	e.tick()
	e.commitAll()
	e.out("commit-app", "SUMMARY: committed\nSTATUS: done\n")
	e.tick()
	if r := e.latest(); r.Status != store.RoundDone {
		t.Fatalf("round 1 = %s %q, want done", r.Status, r.StopReason)
	}
}

// toLawsOfRoundTwo sends a follow-up after round 1 and runs round 2 from explore to the done laws node. changeLaw
// runs before the laws node ends: it can change the law, as the laws agent does.
func toLawsOfRoundTwo(t *testing.T, e *env, changeLaw func()) {
	t.Helper()
	if _, err := store.AppendFollowup(e.run, store.Followup{Text: "also add the name", Start: "explore"}); err != nil {
		t.Fatal(err)
	}
	e.tick()
	e.tick()
	writeTo(t, e.run.QuestionsPath(1), questionsNoFacts)
	e.out("questions", "SUMMARY: questions listed\nSTATUS: done\n")
	e.tick()
	e.out("explore", "SUMMARY: spec read\nSTATUS: done\n")
	e.tick()
	e.modelDone()
	changeLaw()
	e.out("laws", "SUMMARY: laws written\nSTATUS: done\n")
	e.tick()
}

// TestAProofGapIsKeptInTheNextRound checks that a law that round 1 left as a proof gap gets no proof agent in round
// 2 when the model and the law are the same: its node is done and a gap, its summary has the reason and the round,
// and the plan starts and names the gap.
func TestAProofGapIsKeptInTheNextRound(t *testing.T) {
	e := newEnv(t, "auto")
	finishRoundWithProofGap(t, e)
	starts := e.proofStarts("proof-draft-keeps-row")
	toLawsOfRoundTwo(t, e, func() {})

	p := e.node("proof-draft-keeps-row")
	if p.Status != store.NodeDone || !p.Gap {
		t.Fatalf("the proof of round 2 = %s, gap = %v, want a done gap", p.Status, p.Gap)
	}
	if p.Summary != "proof gap: The search is too big. (PBT passed: 1000 runs) (kept from round 1: the model and the law did not change)" {
		t.Fatalf("summary = %q, want the reason of round 1 and the round", p.Summary)
	}
	if got := e.proofStarts("proof-draft-keeps-row"); got != starts {
		t.Fatalf("proof starts = %d, want %d: a kept gap starts no agent", got, starts)
	}
	plan := e.ag.starts[len(e.ag.starts)-1]
	if plan.Node != "plan" || !strings.Contains(plan.Task, "draft-keeps-row") {
		t.Fatalf("last start = %s, want the plan with the proof gap in its task:\n%s", plan.Node, plan.Task)
	}
}

// TestAProofGapWithAChangedLawGetsANewTry checks that the gap of round 1 is not kept when the law changed: round 2
// starts a proof agent for it.
func TestAProofGapWithAChangedLawGetsANewTry(t *testing.T) {
	e := newEnv(t, "auto")
	finishRoundWithProofGap(t, e)
	starts := e.proofStarts("proof-draft-keeps-row")
	toLawsOfRoundTwo(t, e, func() {
		writeTo(t, filepath.Join(e.run.LawDir("draft-keeps-row"), "LAWS.bend"), "run:\n  M.draft_keeps\n# the law says more now\n")
		e.approveLaws("draft-keeps-row")
	})

	p := e.node("proof-draft-keeps-row")
	if p.Status != store.NodeRunning || p.Gap {
		t.Fatalf("the proof of round 2 = %s, gap = %v, want a running proof for the changed law", p.Status, p.Gap)
	}
	if got := e.proofStarts("proof-draft-keeps-row"); got != starts+1 {
		t.Fatalf("proof starts = %d, want %d: a changed law gets a new try", got, starts+1)
	}
}

// TestUnverifiedFirstTryRunsAgainWithBlockedText checks that the first UNVERIFIED result runs the proof again, with
// the Blocked text in the task, and that no coordinator call and no failed line come from it.
func TestUnverifiedFirstTryRunsAgainWithBlockedText(t *testing.T) {
	e := newEnv(t, "auto")
	proofToRunning(t, e)
	e.writeProof("draft-keeps-row", unverifiedResult)
	e.tick()

	p := e.node("proof-draft-keeps-row")
	if p.Tries != 1 || p.Status != store.NodeRunning {
		t.Fatalf("proof tries = %d, status = %s, want 1 and running", p.Tries, p.Status)
	}
	if !strings.Contains(e.lastStart("proof-draft-keeps-row").Task, "The search is too big.") {
		t.Fatalf("the proof task lacks the Blocked text")
	}
	if len(e.co.inputs) != 0 {
		t.Fatalf("the coordinator was asked for an unverified proof")
	}
	for _, l := range e.logLines("failed") {
		t.Fatalf("an unverified proof gets a failed line: %s", l.Text)
	}
}

// TestSecondUnverifiedMakesProofGap checks that a second UNVERIFIED result makes the law a proof gap: the node is
// done, proved.json has no entry, the note and the summary say so, the log has the notice, and the plan starts.
func TestSecondUnverifiedMakesProofGap(t *testing.T) {
	e := newEnv(t, "auto")
	proofToRunning(t, e)
	e.writeProof("draft-keeps-row", unverifiedResult)
	e.tick()
	e.writeProof("draft-keeps-row", unverifiedResult)
	e.tick()

	p := e.node("proof-draft-keeps-row")
	if p.Status != store.NodeDone || !p.Gap {
		t.Fatalf("proof status = %s, gap = %v, want done and a gap", p.Status, p.Gap)
	}
	if p.Summary != "proof gap: The search is too big. (PBT passed: 1000 runs)" {
		t.Fatalf("proof summary = %q", p.Summary)
	}
	proved, err := store.LoadProved(e.run)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := proved["draft-keeps-row"]; ok {
		t.Fatalf("proved.json has an entry for a proof gap")
	}
	found := false
	for _, l := range e.logLines("notice") {
		if l.Text == "law draft-keeps-row is a proof gap: no proof and no counterexample after 2 tries" {
			found = true
		}
	}
	if !found {
		t.Fatalf("the proof gap notice is missing")
	}
	if e.node("plan").Status != store.NodeRunning {
		t.Fatalf("plan status = %s, want running: the proof is a gap, so PROVE is done", e.node("plan").Status)
	}
	if !strings.Contains(e.lastStart("plan").Task, "This law has no proof. Read the code that keeps it, line by line, and check it against the rule by hand.") {
		t.Fatalf("the plan task lacks the proof gap sentence")
	}
	if len(e.co.inputs) != 0 {
		t.Fatalf("the coordinator was asked for an unverified proof")
	}
}

// TestProofGapIsNotOpenedAgainInRound checks that a proof gap does not start again in the same round.
func TestProofGapIsNotOpenedAgainInRound(t *testing.T) {
	e := newEnv(t, "auto")
	proofToRunning(t, e)
	e.writeProof("draft-keeps-row", unverifiedResult)
	e.tick()
	e.writeProof("draft-keeps-row", unverifiedResult)
	e.tick()
	before := e.proofStarts("proof-draft-keeps-row")
	e.tick()
	e.tick()
	if got := e.proofStarts("proof-draft-keeps-row"); got != before {
		t.Fatalf("proof starts = %d after more ticks, want %d: a gap stays a gap in the round", got, before)
	}
}

// gapThenModelRuns makes draft-keeps-row a proof gap, and name-shown comes back with a counterexample. The round
// stops for that case, and a note of the user continues it: the model node runs again in the same round.
func gapThenModelRuns(t *testing.T, e *env) {
	t.Helper()
	e.toExplore()
	e.writeSpec(specText)
	e.out("explore", "STATUS: done\n")
	e.tick()
	e.writeLaws(twoLawsText, "draft-keeps-row", "name-shown")
	e.out("laws", "STATUS: done\n")
	e.tick()
	for range 2 {
		e.writeProof("draft-keeps-row", unverifiedResult)
		e.tick()
	}
	if p := e.node("proof-draft-keeps-row"); p.Status != store.NodeDone || !p.Gap {
		t.Fatalf("proof status = %s, gap = %v, want a done gap before the model changes", p.Status, p.Gap)
	}
	e.writeProof("name-shown", "VERDICT: COUNTEREXAMPLE\nMUTATION: n/a\n## Use case\nA name with no text.\nSTATUS: done\n")
	e.tick()
	if err := ResumeWithNote(e.run, "name-shown: change the law"); err != nil {
		t.Fatal(err)
	}
	e.tick()
}

// TestAProofGapRunsAgainWhenTheModelChangesInTheRound checks that a proof gap gets a new proof try in the same round
// when the model changed after it, and that its UNVERIFIED results count from zero: the first one is no gap yet.
func TestAProofGapRunsAgainWhenTheModelChangesInTheRound(t *testing.T) {
	e := newEnv(t, "auto")
	gapThenModelRuns(t, e)
	e.modelDoneWith(changedModel, changedModelMap)
	e.approveLaws("draft-keeps-row", "name-shown")
	e.out("laws", "STATUS: done\n")
	e.tick()

	p := e.node("proof-draft-keeps-row")
	if p.Status != store.NodeRunning || p.Gap || e.proofStarts("proof-draft-keeps-row") != 3 {
		t.Fatalf("proof status = %s, gap = %v, starts = %d, want a third start on the new model", p.Status, p.Gap, e.proofStarts("proof-draft-keeps-row"))
	}
	e.writeProof("draft-keeps-row", unverifiedResult)
	e.tick()
	if p := e.node("proof-draft-keeps-row"); p.Status != store.NodeRunning || p.Gap {
		t.Fatalf("after the first UNVERIFIED on the new model: status = %s, gap = %v, want one more try", p.Status, p.Gap)
	}
}

// TestAProofGapStaysWhenTheModelIsTheSame checks that a model node that runs again and changes nothing starts no new
// try of a proof gap in the round.
func TestAProofGapStaysWhenTheModelIsTheSame(t *testing.T) {
	e := newEnv(t, "auto")
	gapThenModelRuns(t, e)
	e.modelDone()
	e.out("laws", "STATUS: done\n")
	e.tick()

	p := e.node("proof-draft-keeps-row")
	if p.Status != store.NodeDone || !p.Gap || e.proofStarts("proof-draft-keeps-row") != 2 {
		t.Fatalf("proof status = %s, gap = %v, starts = %d, want the same gap and no new start", p.Status, p.Gap, e.proofStarts("proof-draft-keeps-row"))
	}
}

// TestBrokenTryStaysFailedTry checks that an UNVERIFIED result with PROOF.bend missing is a broken try: it is a
// failed try, and the coordinator is asked.
func TestBrokenTryStaysFailedTry(t *testing.T) {
	e := newEnv(t, "auto")
	proofToRunning(t, e)
	e.writeProof("draft-keeps-row", unverifiedResult)
	if err := os.Remove(filepath.Join(e.run.LawDir("draft-keeps-row"), "PROOF.bend")); err != nil {
		t.Fatal(err)
	}
	e.tick()

	failed := 0
	for _, l := range e.logLines("failed") {
		if l.Node == "proof-draft-keeps-row" {
			failed++
		}
	}
	if failed != 1 {
		t.Fatalf("failed lines = %d, want 1 for a broken try", failed)
	}
	if len(e.co.inputs) != 1 {
		t.Fatalf("the coordinator was asked %d times, want 1", len(e.co.inputs))
	}
}

// TestOldProofWithFiveTriesUnverifiedIsGap checks that a proof node written with 5 tries, in an old round, becomes a
// proof gap at its next UNVERIFIED result.
func TestOldProofWithFiveTriesUnverifiedIsGap(t *testing.T) {
	e := newEnv(t, "auto")
	proofToRunning(t, e)
	r := e.latest()
	r.Node("proof-draft-keeps-row").Tries = 5
	r.Node("proof-draft-keeps-row").LastError = bendx.UnverifiedDetail
	if err := store.SaveRound(e.run, r); err != nil {
		t.Fatal(err)
	}
	e.writeProof("draft-keeps-row", unverifiedResult)
	e.tick()

	p := e.node("proof-draft-keeps-row")
	if !p.Gap || p.Status != store.NodeDone {
		t.Fatalf("old proof node: gap = %v, status = %s, want a done gap", p.Gap, p.Status)
	}
	if len(e.co.inputs) != 0 {
		t.Fatalf("the coordinator was asked for an unverified proof")
	}
}

// TestProofGapInReport checks the ## Proof gaps section and the gap label in ## What the proofs cover.
func TestProofGapInReport(t *testing.T) {
	e := newEnv(t, "auto")
	proofToRunning(t, e)
	e.writeProof("draft-keeps-row", unverifiedResult)
	e.tick()
	e.writeProof("draft-keeps-row", unverifiedResult)
	e.tick()

	report := buildReport(e.run, e.latest())
	if !strings.HasPrefix(report, "## Proof gaps\n") {
		t.Fatalf("the report does not start with ## Proof gaps:\n%s", report)
	}
	if !strings.Contains(report, "draft-keeps-row, ") || !strings.Contains(report, ": The search is too big.") {
		t.Fatalf("the proof gap line lacks the slug, the title, or the reason:\n%s", report)
	}
	if !strings.Contains(report, "  - draft-keeps-row (STATE): proof gap, not named") {
		t.Fatalf("the cover line lacks the gap label:\n%s", report)
	}
}

// TestUnverifiedFailsTryWhenPBTTooSmall checks that UNVERIFIED fails the try when pbt.mjs ran fewer than 1000 times.
func TestUnverifiedFailsTryWhenPBTTooSmall(t *testing.T) {
	e := newEnv(t, "auto")
	proofToRunning(t, e)
	e.d.Bend.PBT = func(string, string) (bendx.PBTResult, error) {
		return bendx.PBTResult{Passed: true, NumRuns: 100, Runs: []bendx.PBTRun{{NumRuns: 100}}}, nil
	}
	e.writeProof("draft-keeps-row", unverifiedResult)
	e.tick()

	p := e.node("proof-draft-keeps-row")
	if p.Gap {
		t.Fatalf("proof became a gap despite only 100 PBT runs")
	}
	if len(e.co.inputs) == 0 || !strings.Contains(e.co.inputs[0].Error, "need at least 1000 passing runs") {
		t.Fatalf("expected coordinator failure for too few PBT runs, got %+v", e.co.inputs)
	}
}

// proofAfterLawsChanges makes the running proof of draft-keeps-row look like a proof that ran again 2 times
// because the laws changed. It has no unverified result yet.
func proofAfterLawsChanges(t *testing.T, e *env) {
	t.Helper()
	r := e.latest()
	r.Node("proof-draft-keeps-row").Tries = 2
	if err := store.SaveRound(e.run, r); err != nil {
		t.Fatal(err)
	}
}

// TestLawsChangedProofFirstUnverifiedRunsAgain checks that a proof with 2 tries from laws changes gets one more try
// on its first unverified result, and that the second unverified result makes the gap.
func TestLawsChangedProofFirstUnverifiedRunsAgain(t *testing.T) {
	e := newEnv(t, "auto")
	proofToRunning(t, e)
	proofAfterLawsChanges(t, e)
	e.writeProof("draft-keeps-row", unverifiedResult)
	e.tick()

	p := e.node("proof-draft-keeps-row")
	if p.Gap || p.Status != store.NodeRunning || p.Tries != 3 || p.Unverified != 1 {
		t.Fatalf("first unverified after laws changes: gap=%v status=%s tries=%d unverified=%d, want running, tries 3, count 1",
			p.Gap, p.Status, p.Tries, p.Unverified)
	}
	if !strings.Contains(e.lastStart("proof-draft-keeps-row").Task, "The search is too big.") {
		t.Fatalf("the proof task lacks the Blocked text")
	}

	e.writeProof("draft-keeps-row", unverifiedResult)
	e.tick()
	p = e.node("proof-draft-keeps-row")
	if !p.Gap || p.Status != store.NodeDone || p.Unverified != 2 {
		t.Fatalf("second unverified: gap=%v status=%s unverified=%d, want a done gap with count 2", p.Gap, p.Status, p.Unverified)
	}
	if len(e.co.inputs) != 0 {
		t.Fatalf("the coordinator was asked for an unverified proof")
	}
}
