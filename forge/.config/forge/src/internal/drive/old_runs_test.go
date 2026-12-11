package drive

import (
	"os"
	"slices"
	"strings"
	"testing"

	"forge/internal/coord"
	"forge/internal/store"
)

// dropSetup makes a round look like a round from before the setup step: it has no setup node, and the code
// nodes that waited for the setup wait for the plan.
func dropSetup(t *testing.T, e *env, r *store.Round) {
	t.Helper()
	var nodes []store.Node
	for _, n := range r.Nodes {
		if n.ID == "setup" {
			continue
		}
		for i, dep := range n.Deps {
			if dep == "setup" {
				n.Deps[i] = "plan"
			}
		}
		nodes = append(nodes, n)
	}
	r.Nodes = nodes
	run := e.run
	if err := persist(&run, r); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(setupPath(e.run, r.N))
}

// TestOldRoundInExecuteRunsItsTests checks a round from before the setup step that is already in execute:
// it gets no setup node, the coordinator gets the old plan test line as a hint, and the tests run.
func TestOldRoundInExecuteRunsItsTests(t *testing.T) {
	t.Setenv("FORGE_SLOT_DIR", t.TempDir())
	e := newEnv(t, "auto")
	e.testFile = "x_test.go"
	e.toCodeWith(planWithCommand("true"))
	r := e.latest()
	dropSetup(t, e, &r)
	e.writeCode()
	e.out("code-t1", "SUMMARY: code written\nSTATUS: done\n")
	e.tick()
	latest := e.latest()
	if latest.Node("setup") != nil {
		t.Fatal("an old round got a setup node")
	}
	recs, err := readTests(e.run, latest.N)
	if err != nil || !recs["app"].Ran || recs["app"].Command != "true" {
		t.Fatalf("tests.json = %+v, %v, want app ran with the old plan line", recs, err)
	}
	var hints []string
	for _, in := range e.co.commandInputs {
		if in.Kind == "test" {
			hints = append(hints, in.Hint)
		}
	}
	if !slices.Equal(hints, []string{"true"}) {
		t.Errorf("test question hints = %q, want the old plan line", hints)
	}
}

// TestOldDoneRoundStaysAsItIs checks that a done round from before the setup step gets no new node,
// stays done, and still gives a report.
func TestOldDoneRoundStaysAsItIs(t *testing.T) {
	t.Setenv("FORGE_SLOT_DIR", t.TempDir())
	e := newEnv(t, "auto")
	e.config("true")
	e.finishSimple()
	r := e.latest()
	dropSetup(t, e, &r)
	before := len(e.latest().Nodes)
	e.tick()
	after := e.latest()
	if after.Node("setup") != nil || len(after.Nodes) != before {
		t.Fatalf("the old done round changed: %d nodes, want %d, setup node %v", len(after.Nodes), before, after.Node("setup") != nil)
	}
	if after.Status != store.RoundDone {
		t.Errorf("round status = %q, want done", after.Status)
	}
	if report := buildReport(e.run, after); !strings.Contains(report, "## What changed") {
		t.Errorf("report has no What changed section:\n%s", report)
	}
}

// TestFailedSetupMarksTheTestsNotRun checks that a setup that fails twice does not stop the round,
// and that the report then says the tests did not run because of the setup.
func TestFailedSetupMarksTheTestsNotRun(t *testing.T) {
	t.Setenv("FORGE_SLOT_DIR", t.TempDir())
	e := newEnv(t, "auto")
	e.co.commands = []coord.CommandAnswer{{Command: "false"}, {Command: "false"}}
	e.toReview()
	if got := e.node("setup").Summary; got != "the setup failed in app" {
		t.Errorf("setup summary = %q, want the failed repo", got)
	}
	report := buildReport(e.run, e.latest())
	if !strings.HasPrefix(report, "## Tests not run\n- app: setup failed: the setup command failed, see ") {
		t.Fatalf("report does not start with the setup reason:\n%s", report)
	}
}
