package view

import (
	"reflect"
	"testing"

	"forge/internal/store"
)

// TestStatusCountsTheLoopsOfTheRound checks the count of each loop of a round, and that SetLimits fills the limit of
// a loop from its key and leaves a loop with no key at 0.
func TestStatusCountsTheLoopsOfTheRound(t *testing.T) {
	audit := mkNode("audit", store.StepProve, store.KindAudit, store.NodeDone, 2)
	audit.Passes = 2
	first := mkNode("proof-a", store.StepProve, store.KindProof, store.NodeDone, 1)
	first.Law, first.Unverified, first.Returns = "a", 1, 1
	second := mkNode("proof-b", store.StepProve, store.KindProof, store.NodeDone, 1)
	second.Law, second.Unverified, second.Returns = "b", 2, 2
	weak := mkNode("pbt-a", store.StepProve, store.KindPBT, store.NodeDone, 1)
	weak.Law, weak.Weak = "a", 2
	broken := mkNode("pbt-b", store.StepProve, store.KindPBT, store.NodeDone, 1)
	broken.Law, broken.Weak, broken.Returns = "b", 1, 1
	repair := mkNode("fix-conformance", store.StepExecute, store.KindFix, store.NodeDone, 1)
	repair.Repairs = 1
	tests := mkNode("fix-tests", store.StepExecute, store.KindFix, store.NodeDone, 1)
	tests.Repairs = 1
	checks := mkNode("fix-checks", store.StepExecute, store.KindFix, store.NodeDone, 1)
	checks.Repairs = 2
	round := store.Round{N: 1, Start: store.StepExplore, Step: store.StepProve, Status: store.RoundRunning, PlanReturns: 1, Reproved: true, Nodes: []store.Node{
		mkNode("fact-r1-q1", store.StepExplore, store.KindFact, store.NodeDone, 1),
		mkNode("fact-r2-q3", store.StepExplore, store.KindFact, store.NodeDone, 1),
		audit, weak, broken, first, second, repair, tests, checks,
	}}
	st := Build(store.Run{ID: "x", Dir: t.TempDir()}, []store.Round{round}, 0, "")
	st.SetLimits(map[string]int{"explore.factRounds": 3, "audit.rounds": 2, "pbt.repairs": 2, "proof.unverifiedTries": 4, "plan.proveReturns": 1, "conformance.repairs": 2, "fix.tries": 2, "review.proveReturns": 3, "parallel": 9})
	want := []LoopInfo{
		{Name: "explore.factRounds", From: "explore", To: "fact", Count: 2, Limit: 3},
		{Name: "audit.rounds", From: "audit", To: "model", Count: 2, Limit: 2},
		{Name: "pbt.repairs", From: "pbt", To: "pbt", Count: 2, Limit: 2},
		{Name: "pbt.returns", From: "pbt", To: "model", Count: 1, Limit: 0},
		{Name: "proof.unverifiedTries", From: "proof", To: "proof", Count: 2, Limit: 4},
		{Name: "proof.returns", From: "proof", To: "model", Count: 3, Limit: 0},
		{Name: "plan.proveReturns", From: "plan", To: "model", Count: 1, Limit: 1},
		{Name: "conformance.repairs", From: "tests", To: "tests", Count: 1, Limit: 2},
		// The 2 failures each have their own count: the highest one shows.
		{Name: "fix.tries", From: "checks", To: "code", Count: 2, Limit: 2},
		// A round from before the count has only the mark reproved: it counts as one return.
		{Name: "review.proveReturns", From: "review", To: "model", Count: 1, Limit: 3},
	}
	if !reflect.DeepEqual(st.Loops, want) {
		t.Fatalf("loops = %+v\nwant   %+v", st.Loops, want)
	}
}

// TestStatusWithNoRoundHasAnEmptyLoopList checks that the loops of a run with no round are an empty list and not
// null, so that a window can read the list with no check.
func TestStatusWithNoRoundHasAnEmptyLoopList(t *testing.T) {
	st := Build(store.Run{ID: "x", Dir: t.TempDir()}, nil, 0, "")
	if st.Loops == nil || len(st.Loops) != 0 {
		t.Fatalf("loops = %#v, want an empty list that is not nil", st.Loops)
	}
}
