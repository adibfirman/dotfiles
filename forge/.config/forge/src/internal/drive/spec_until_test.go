package drive

import (
	"os"
	"testing"

	"forge/internal/store"
)

func TestExploreSkipUsesSingleSpecNodeAndUntilExploreFinishesDone(t *testing.T) {
	e := newEnv(t, "skip")
	e.run.Until = store.StepExplore
	if err := store.SaveRun(e.run); err != nil {
		t.Fatal(err)
	}

	// Tick 1 opens round 1 with node "spec" (not "questions").
	e.tick()
	r := e.latest()
	if len(r.Nodes) != 1 || r.Nodes[0].ID != "spec" || r.Nodes[0].Kind != store.KindSpec {
		t.Fatalf("round 1 nodes = %+v, want single spec node", r.Nodes)
	}
	// Tick 2 starts the spec agent.
	e.tick()
	if len(e.ag.starts) != 1 || e.ag.starts[0].Role != "spec" {
		t.Fatalf("starts = %+v, want role spec", e.ag.starts)
	}
	// Spec agent writes SPEC.md and output.
	e.writeSpec(specText)
	e.out("spec", "SUMMARY: spec written\nSTATUS: done\n")
	// Tick 3 finishes spec, adds report (not model), runs report, marks RoundDone.
	e.tick()
	r = e.latest()
	if r.Status != store.RoundDone || r.Until != store.StepExplore {
		t.Fatalf("round 1 = status %s until %s, want done/explore", r.Status, r.Until)
	}
	if r.Node("model") != nil {
		t.Fatalf("round 1 should not add model when until=explore")
	}
	if r.Node("report") == nil || r.Node("report").Status != store.NodeDone {
		t.Fatalf("round 1 report = %+v, want done", r.Node("report"))
	}

	// ResumeUntil opens round 2 at StepProve.
	continued, err := ResumeUntil(e.run, store.StepProve)
	if err != nil || !continued {
		t.Fatalf("ResumeUntil(prove) = (%v, %v), want (true, nil)", continued, err)
	}
	r2 := e.latest()
	if r2.N != 2 || r2.Start != store.StepProve || r2.Until != store.StepProve || r2.Node("model") == nil {
		t.Fatalf("round 2 = %+v, want n=2 start=prove until=prove with model node", r2)
	}
}

func TestExploreSkipWithPreformattedSpecStartsAtProveAndUntilPlanResumesToExecute(t *testing.T) {
	e := newEnv(t, "skip")
	e.run.Until = store.StepPlan
	if err := store.SaveRun(e.run); err != nil {
		t.Fatal(err)
	}
	e.writeSpec(specText)

	// Tick 1 skips explore completely and opens round 1 at StepProve with model node.
	e.tick()
	r := e.latest()
	if r.Start != store.StepProve || r.Node("model") == nil || r.Node("spec") != nil || r.Node("questions") != nil {
		t.Fatalf("round 1 = start %s nodes %+v, want start=prove with model", r.Start, r.Nodes)
	}

	// Walk model -> audit -> laws (no laws) -> plan.
	e.tick() // starts model
	e.modelDone()
	e.writeLaws(noLawsText)
	e.out("laws", "SUMMARY: no laws\nSTATUS: done\n")
	e.tick() // finishes laws, starts plan
	writeTo(t, e.run.PlanPath(1), planText)
	e.out("plan", "SUMMARY: plan done\nSTATUS: done\n")
	e.tick() // finishes plan, adds and runs report -> RoundDone (no setup/code!)

	r = e.latest()
	if r.Status != store.RoundDone || r.Until != store.StepPlan {
		t.Fatalf("round 1 = status %s until %s, want done/plan", r.Status, r.Until)
	}
	if r.Node("setup") != nil || r.Node("code-t1") != nil {
		t.Fatalf("round 1 should stop before execute; nodes = %+v", r.Nodes)
	}

	// Execute later via ResumeUntil (default target execute).
	continued, err := ResumeUntil(e.run, "")
	if err != nil || !continued {
		t.Fatalf("ResumeUntil('') = (%v, %v), want (true, nil)", continued, err)
	}
	r2 := e.latest()
	if r2.N != 2 || r2.Start != store.StepExecute || r2.Until != store.StepExecute || r2.Node("setup") == nil {
		t.Fatalf("round 2 = %+v, want n=2 start=execute until=execute with setup", r2)
	}
	// Next tick adds code-t1 from Round 1's plan.impl.md (newestPlan), runs setup, starts code-t1.
	e.tick()
	r2 = e.latest()
	if r2.Node("code-t1") == nil || r2.Node("code-t1").Status != store.NodeRunning {
		t.Fatalf("round 2 code-t1 = %+v, want running", r2.Node("code-t1"))
	}
	if _, err := os.Stat(e.run.PlanPath(1)); err != nil {
		t.Fatalf("round 1 plan missing: %v", err)
	}
}

func TestFollowupExploreSkipUntilExploreRunsSpecNode(t *testing.T) {
	e := newEnv(t, "skip")
	e.run.Until = store.StepExplore
	if err := store.SaveRun(e.run); err != nil {
		t.Fatal(err)
	}
	e.writeSpec(specText)

	// Round 1 with preformatted SPEC.md and until=explore finishes directly via report.
	e.tick()
	e.tick()
	r1 := e.latest()
	if r1.Status != store.RoundDone || r1.Node("spec") != nil {
		t.Fatalf("round 1 = status %s nodes %+v, want done without spec", r1.Status, r1.Nodes)
	}

	// Follow-up with --explore skip --until explore must run KindSpec even though SPEC.md exists.
	if _, err := store.AppendFollowup(e.run, store.Followup{
		Text:    "Add rule R2",
		Explore: "skip",
		Until:   store.StepExplore,
	}); err != nil {
		t.Fatal(err)
	}
	e.tick()
	r2 := e.latest()
	if r2.N != 2 || len(r2.Nodes) != 1 || r2.Nodes[0].Kind != store.KindSpec {
		t.Fatalf("round 2 nodes = %+v, want single KindSpec node", r2.Nodes)
	}
	e.tick()
	if len(e.ag.starts) != 1 || e.ag.starts[0].Role != "spec" {
		t.Fatalf("starts = %+v, want single spec agent start", e.ag.starts)
	}
	e.writeSpec(specText + "\nR2: Follow-up rule.\n")
	e.out("spec", "SUMMARY: spec updated\nSTATUS: done\n")
	e.tick()
	r2 = e.latest()
	if r2.Status != store.RoundDone || r2.Node("model") != nil || r2.Node("report") == nil || r2.Node("report").Status != store.NodeDone {
		t.Fatalf("round 2 = status %s nodes %+v, want done with report and no model", r2.Status, r2.Nodes)
	}
}
