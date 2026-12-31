package drive

import (
	"strings"
	"testing"

	"forge/internal/store"
)

// planFollowup is the text of the follow-up of the tests that names the start step plan.
const planFollowup = "also write the name file"

// planTextTwo is the plan of a round 2 that starts at plan: the task of round 1 with the same text, and one new task.
const planTextTwo = planText + `### T2: Add the name
Repo: app
Files: y.txt
Steps:
1. Write y.txt
Tests: R2
`

// modelChangeOut is the output of a plan node that writes no plan, because the follow-up needs a change of the model.
const modelChangeOut = "## Model change\nThe operation add_name is not in the model.\n\nSUMMARY: the model must change\nMODEL: change\nSTATUS: done\n"

// planFollowupNow adds the follow-up that names the start step plan. It runs two ticks: the first opens the round,
// and the second starts its first node.
func (e *env) planFollowupNow() store.Round {
	e.t.Helper()
	if _, err := store.AppendFollowup(e.run, store.Followup{Text: planFollowup, Start: "plan"}); err != nil {
		e.t.Fatal(err)
	}
	e.tick()
	e.tick()
	return e.latest()
}

// roundReason returns the reason of the round log line of the newest round.
func (e *env) roundReason() string {
	e.t.Helper()
	lines := e.logLines("round")
	if len(lines) == 0 {
		e.t.Fatal("the newest round has no round line in its log")
	}
	return lines[len(lines)-1].Text
}

// TestAFollowupThatNamesPlanStartsAtPlan follows a round that starts at plan after a done round: it has no explore,
// model, laws, or proof node, the plan task has the follow-up and the last plan, and the round runs to its end with
// an agent only for the new task.
func TestAFollowupThatNamesPlanStartsAtPlan(t *testing.T) {
	e := newEnv(t, "auto")
	e.config("true")
	e.finishSimple()
	r := e.planFollowupNow()

	if r.N != 2 || r.Start != store.StepPlan {
		t.Fatalf("round %d starts at %s, want round 2 at plan", r.N, r.Start)
	}
	if !strings.Contains(e.roundReason(), "the follow-up names the start step plan, and the spec and the laws are whole") {
		t.Fatalf("round log = %q, want the plan reason", e.roundReason())
	}
	plan := e.ag.starts[len(e.ag.starts)-1]
	if plan.Node != "plan" {
		t.Fatalf("last start = %s, want plan as the first node of the round", plan.Node)
	}
	for _, want := range []string{planFollowup, "Last plan: " + e.run.PlanPath(1)} {
		if !strings.Contains(plan.Task, want) {
			t.Fatalf("the plan task must have %q:\n%s", want, plan.Task)
		}
	}
	if got := readFile(t, e.run.SpecPath()); !strings.Contains(got, planFollowup) {
		t.Fatalf("SPEC.md has no note of the follow-up:\n%s", got)
	}

	writeTo(t, e.run.PlanPath(2), planTextTwo)
	e.out("plan", "SUMMARY: plan written\nSTATUS: done\n")
	e.tick()
	if kept := e.node("code-t1"); kept.Status != store.NodeDone || !strings.Contains(kept.Summary, "kept from round 1") {
		t.Fatalf("code-t1 = %s %q, want a kept task with no agent", kept.Status, kept.Summary)
	}
	writeTo(t, e.run.Worktree+"/y.txt", "name\n")
	e.out("code-t2", "SUMMARY: code written\nSTATUS: done\n")
	e.tick()
	e.out("review", reviewPass)
	e.tick()
	e.commitAll()
	e.out("commit-app", "SUMMARY: committed\nSTATUS: done\n")
	e.tick()

	r = e.latest()
	if r.Status != store.RoundDone {
		t.Fatalf("round 2 = %s %q, want done", r.Status, r.StopReason)
	}
	for _, n := range r.Nodes {
		if n.Step == store.StepExplore || n.Step == store.StepProve {
			t.Fatalf("round 2 has the node %s of the step %s, and a round that starts at plan runs neither explore nor prove", n.ID, n.Step)
		}
	}
}

// TestAPlanStartNeedsAWholeRun checks when a follow-up that names plan still starts at explore, and that the round
// log says why: a law with no approval, and a round that stopped before the execute step. A round that stopped in
// the execute step allows the start at plan.
func TestAPlanStartNeedsAWholeRun(t *testing.T) {
	t.Run("a law that waits for the approval starts at explore", func(t *testing.T) {
		e := newEnv(t, "auto")
		e.config("true")
		e.finishSimple()
		e.noApprove = true
		e.writeLaws(oneLawText, "draft-keeps-row")
		r := e.planFollowupNow()
		if r.Start != store.StepExplore || !strings.Contains(e.roundReason(), "the law draft-keeps-row waits for the approval of the user") {
			t.Fatalf("round 2 starts at %s with %q, want explore because a law has no approval", r.Start, e.roundReason())
		}
	})
	t.Run("a round that stopped before execute starts at explore", func(t *testing.T) {
		e := newEnv(t, "auto")
		e.toExplore()
		e.writeSpec(specText)
		e.out("explore", "SUMMARY: spec written\nSTATUS: done\n")
		e.tick()
		e.writeLaws(noLawsText)
		e.out("laws", "SUMMARY: laws written\nSTATUS: done\n")
		e.tick()
		if err := Stop(e.run, e.deps(), "stopped by the test"); err != nil {
			t.Fatal(err)
		}
		r := e.planFollowupNow()
		if r.N != 2 || r.Start != store.StepExplore || !strings.Contains(e.roundReason(), "round 1 stopped in the step plan, before execute") {
			t.Fatalf("round %d starts at %s with %q, want round 2 at explore because round 1 stopped in plan", r.N, r.Start, e.roundReason())
		}
	})
	t.Run("a round that stopped in execute starts at plan", func(t *testing.T) {
		e := newEnv(t, "auto")
		e.toCode()
		if err := Stop(e.run, e.deps(), "stopped by the test"); err != nil {
			t.Fatal(err)
		}
		r := e.planFollowupNow()
		if r.N != 2 || r.Start != store.StepPlan || r.Node("plan") == nil {
			t.Fatalf("round %d starts at %s, want round 2 at plan after a stop in execute", r.N, r.Start)
		}
	})
}

// TestThePlanSendsARoundThatStartedAtPlanBackToProveOneTime follows MODEL: change. The first time, the note goes to
// SPEC.md, the model, the audit, and the laws run with the follow-up, and the plan runs again after them. The second
// time, the round stops and tells the user to send the follow-up from explore.
func TestThePlanSendsARoundThatStartedAtPlanBackToProveOneTime(t *testing.T) {
	e := newEnv(t, "auto")
	e.config("true")
	e.finishSimple()
	e.planFollowupNow()
	e.out("plan", modelChangeOut)
	e.tick()

	r := e.latest()
	if r.Status != store.RoundRunning || r.PlanReturns != 1 {
		t.Fatalf("round = %s %q, returns = %d, want a running round that went back to prove one time", r.Status, r.StopReason, r.PlanReturns)
	}
	model := e.ag.starts[len(e.ag.starts)-1]
	if model.Node != "model" || !strings.Contains(model.Task, planFollowup) {
		t.Fatalf("last start = %s, want the model node with the follow-up in its task:\n%s", model.Node, model.Task)
	}
	if got := readFile(t, e.run.SpecPath()); !strings.Contains(got, "The plan of round 2 needs this change of the model or the laws: The operation add_name is not in the model.") {
		t.Fatalf("SPEC.md has no note of the plan:\n%s", got)
	}
	if plan := e.node("plan"); plan.Status != store.NodeWaiting || plan.Tries != 1 {
		t.Fatalf("plan = %s with %d tries, want waiting with 1 try while the model runs", plan.Status, plan.Tries)
	}

	e.modelDone()
	e.writeLaws(noLawsText)
	e.out("laws", "SUMMARY: laws written\nSTATUS: done\n")
	e.tick()
	if last := e.ag.starts[len(e.ag.starts)-1]; last.Node != "plan" {
		t.Fatalf("last start = %s, want plan after the model and the laws", last.Node)
	}

	e.out("plan", modelChangeOut)
	e.tick()
	r = e.latest()
	if r.Status != store.RoundStopped || !strings.Contains(r.StopReason, "went back to prove 1 time, which is the limit plan.proveReturns") || !strings.Contains(r.StopReason, "send it again with no --start plan") {
		t.Fatalf("round = %s %q, want a stop that names the limit and explore after the second ask", r.Status, r.StopReason)
	}
}

// TestThePlanReturnLimitComesFromTheLoopsFile checks plan.proveReturns: with a limit of 2, the second MODEL: change
// of a round sends it back to the model again, and no stop comes.
func TestThePlanReturnLimitComesFromTheLoopsFile(t *testing.T) {
	e := newEnv(t, "auto")
	e.setLoops(`{"plan":{"proveReturns":2}}`)
	e.config("true")
	e.finishSimple()
	e.planFollowupNow()
	for want := 1; want <= 2; want++ {
		e.out("plan", modelChangeOut)
		e.tick()
		r := e.latest()
		if r.Status != store.RoundRunning || r.PlanReturns != want {
			t.Fatalf("after ask %d: round = %s %q, returns = %d, want running with %d returns", want, r.Status, r.StopReason, r.PlanReturns, want)
		}
		e.modelDone()
		e.writeLaws(noLawsText)
		e.out("laws", "SUMMARY: laws written\nSTATUS: done\n")
		e.tick()
		if last := e.ag.starts[len(e.ag.starts)-1]; last.Node != "plan" {
			t.Fatalf("after ask %d: last start = %s, want plan after the model and the laws", want, last.Node)
		}
	}
}

// TestModelChangeIsOnlyForARoundThatStartedAtPlan checks the two faults of MODEL: change, which are failed tries: a
// round that started at explore, and an output with no section that says what must change.
func TestModelChangeIsOnlyForARoundThatStartedAtPlan(t *testing.T) {
	t.Run("a round that started at explore", func(t *testing.T) {
		e := newEnv(t, "auto")
		e.toExplore()
		e.writeSpec(specText)
		e.out("explore", "SUMMARY: spec written\nSTATUS: done\n")
		e.tick()
		e.writeLaws(noLawsText)
		e.out("laws", "SUMMARY: laws written\nSTATUS: done\n")
		e.tick()
		e.out("plan", modelChangeOut)
		e.tick()
		if plan := e.node("plan"); plan.Tries != 1 || !strings.Contains(plan.LastError, "only for a round that starts at plan") {
			t.Fatalf("plan tries = %d, last error = %q, want one failed try", plan.Tries, plan.LastError)
		}
		if e.node("model").Tries != 0 {
			t.Fatalf("the model ran again, and the round started at explore")
		}
	})
	t.Run("no section that says what must change", func(t *testing.T) {
		e := newEnv(t, "auto")
		e.config("true")
		e.finishSimple()
		e.planFollowupNow()
		e.out("plan", "SUMMARY: the model must change\nMODEL: change\nSTATUS: done\n")
		e.tick()
		r := e.latest()
		if plan := r.Node("plan"); plan.Tries != 1 || !strings.Contains(plan.LastError, "needs the section ## Model change") {
			t.Fatalf("plan tries = %d, last error = %q, want one failed try", plan.Tries, plan.LastError)
		}
		if r.PlanReturns != 0 || r.Node("model") != nil {
			t.Fatalf("the round went back to prove with no section that says what must change")
		}
	})
}

// TestARoundThatStartedAtPlanNamesTheLawsWithNoProof checks the proof gaps of a round with no proof node: a law that
// round 1 left as a proof gap is a gap in the plan task of round 2, and in its report with the reason of round 1.
func TestARoundThatStartedAtPlanNamesTheLawsWithNoProof(t *testing.T) {
	e := newEnv(t, "auto")
	finishRoundWithProofGap(t, e)

	r := e.planFollowupNow()
	if r.Start != store.StepPlan {
		t.Fatalf("round 2 starts at %s with %q, want plan", r.Start, e.roundReason())
	}
	if task := e.lastStart("plan").Task; !strings.Contains(task, "draft-keeps-row") {
		t.Fatalf("the plan task of round 2 does not name the proof gap draft-keeps-row:\n%s", task)
	}
	if report := buildReport(e.run, r); !strings.Contains(report, "## Proof gaps\n- draft-keeps-row: The search is too big. (PBT strong: 20000 runs) (a proof gap from round 1, and this round ran no proof)") {
		t.Fatalf("the report of round 2 does not list the proof gap with its reason:\n%s", report)
	}
}
