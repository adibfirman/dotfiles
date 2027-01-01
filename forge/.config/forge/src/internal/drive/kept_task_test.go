package drive

import (
	"strings"
	"testing"

	"forge/internal/store"
)

// secondTask is a task T2 that a follow-up adds to the plan of the tests.
const secondTask = "### T2: Add the name\nRepo: app\nFiles: y.txt\nSteps:\n1. Write y.txt\nTests: R2\n"

// toPlanOfRoundTwo finishes round 1 with planText, sends a follow-up, and runs round 2 from explore to the done
// plan node, with the given plan text.
func (e *env) toPlanOfRoundTwo(plan string) {
	e.t.Helper()
	e.toPlanOfRoundTwoWith(store.Followup{Text: "also add the name", Start: "explore"}, plan)
}

// toPlanOfRoundTwoWith is toPlanOfRoundTwo with the given follow-up.
func (e *env) toPlanOfRoundTwoWith(f store.Followup, plan string) {
	e.t.Helper()
	e.config("true")
	e.finishSimple()
	if _, err := store.AppendFollowup(e.run, f); err != nil {
		e.t.Fatal(err)
	}
	e.tick()
	e.tick()
	writeTo(e.t, e.run.QuestionsPath(1), questionsNoFacts)
	e.out("questions", "SUMMARY: questions listed\nSTATUS: done\n")
	e.tick()
	e.out("explore", "SUMMARY: spec read\nSTATUS: done\n")
	e.tick()
	e.writeLaws(noLawsText)
	e.out("laws", "SUMMARY: laws written\nSTATUS: done\n")
	e.tick()
	if r := e.latest(); r.N != 2 || r.Node("plan") == nil {
		e.t.Fatalf("round %d has no plan node yet: status %s %q", r.N, r.Status, r.StopReason)
	}
	writeTo(e.t, e.run.PlanPath(2), plan)
	e.out("plan", "SUMMARY: plan written\nSTATUS: done\n")
	e.tick()
}

// TestATaskThatDidNotChangeGetsNoAgent checks that a task with the same text as in the last plan, whose code node
// is done there, gets a done node with a note and no agent, and that a new task gets its agent.
func TestATaskThatDidNotChangeGetsNoAgent(t *testing.T) {
	e := newEnv(t, "auto")
	e.toPlanOfRoundTwo(planText + secondTask)
	kept := e.node("code-t1")
	if kept.Status != store.NodeDone || !strings.Contains(kept.Summary, "kept from round 1") {
		t.Fatalf("code-t1 = %s %q, want done and kept from round 1", kept.Status, kept.Summary)
	}
	if got := e.proofStarts("code-t1"); got != 1 {
		t.Fatalf("code-t1 starts = %d, want 1: only round 1 ran an agent for it", got)
	}
	if got := e.node("code-t2").Status; got != store.NodeRunning {
		t.Fatalf("code-t2 status = %s, want running: the new task gets an agent", got)
	}
	found := false
	for _, l := range e.logLines("notice") {
		if l.Node == "code-t1" && strings.Contains(l.Text, "kept from round 1: the task did not change") {
			found = true
		}
	}
	if !found {
		t.Fatalf("the notice that code-t1 is kept is missing")
	}
}

// TestATaskWithANewTextGetsAnAgentAgain checks that a task whose text changed since the last plan runs again.
func TestATaskWithANewTextGetsAnAgentAgain(t *testing.T) {
	e := newEnv(t, "auto")
	e.toPlanOfRoundTwo(strings.Replace(planText, "1. Write x.txt", "1. Write x.txt with two rows", 1))
	if got := e.node("code-t1"); got.Status != store.NodeRunning || got.Summary != "" {
		t.Fatalf("code-t1 = %s %q, want running with no note: its text changed", got.Status, got.Summary)
	}
	if got := e.proofStarts("code-t1"); got != 2 {
		t.Fatalf("code-t1 starts = %d, want 2: round 2 runs the changed task again", got)
	}
}

// TestAFollowUpWithTargetsChangesOnlyItsTargets checks the targets of a follow-up. The user named the repos that
// the follow-up may change. A new task in another repo fails the plan try. A task that the last plan had, with the
// same text, is not new work, so it passes. The plan task shows the targets to the agent.
func TestAFollowUpWithTargetsChangesOnlyItsTargets(t *testing.T) {
	f := store.Followup{Text: "also add the name", Start: "explore", Targets: []string{"web"}}
	t.Run("a new task in a repo that is no target", func(t *testing.T) {
		e := newEnv(t, "auto")
		e.toPlanOfRoundTwoWith(f, planText+secondTask)
		want := "task T2 changes repo app, which is not a target of the follow-up (targets: web)"
		if got := e.node("plan").LastError; !strings.Contains(got, want) {
			t.Fatalf("plan last error = %q, want %q", got, want)
		}
		if task := e.lastStart("plan").Task; !strings.Contains(task, "Targets: web\n") {
			t.Fatalf("the plan task does not show the targets:\n%s", task)
		}
	})
	t.Run("only the task of the last plan", func(t *testing.T) {
		e := newEnv(t, "auto")
		e.toPlanOfRoundTwoWith(f, planText)
		if got := e.node("plan"); got.Status != store.NodeDone {
			t.Fatalf("plan = %s %q, want done: T1 did not change, so it can name a repo that is no target", got.Status, got.LastError)
		}
	})
	t.Run("a new task in a target", func(t *testing.T) {
		e := newEnv(t, "auto")
		f := f
		f.Targets = []string{"app"}
		e.toPlanOfRoundTwoWith(f, planText+secondTask)
		if got := e.node("plan"); got.Status != store.NodeDone {
			t.Fatalf("plan = %s %q, want done: T2 is in the target app", got.Status, got.LastError)
		}
	})
}

// TestTheTaskTextNamesTheBranchAndThePullRequestOfARepo checks that an agent can tell two entries of one repo
// apart: the task text names the branch of each repo entry, and the pull request when the entry has a number.
func TestTheTaskTextNamesTheBranchAndThePullRequestOfARepo(t *testing.T) {
	e := newEnv(t, "auto")
	e.run.Repos[0].PR = 7
	if err := store.SaveRun(e.run); err != nil {
		t.Fatal(err)
	}
	e.toCode()
	for _, node := range []string{"explore", "plan", "code-t1"} {
		if task := e.lastStart(node).Task; !strings.Contains(task, ", branch fix/TEST-1, pull request #7\n") {
			t.Fatalf("the task of %s does not name the branch and the pull request:\n%s", node, task)
		}
	}
}
