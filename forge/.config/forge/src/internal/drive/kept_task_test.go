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
	e.config("true")
	e.finishSimple()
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
