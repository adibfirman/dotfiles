package drive

import (
	"path/filepath"
	"strings"
	"testing"

	"forge/internal/store"
)

// TestADownVaultStopsTheRound checks that a round starts no agent while the vault does not answer, because the agents
// read their skills there, and that forge resume continues the round when it answers again.
func TestADownVaultStopsTheRound(t *testing.T) {
	e := newEnv(t, "auto")
	rec := vaultOn(e, true)
	rec.down = true
	e.tick()
	if res := e.tick(); !res.Finished {
		t.Error("the driver does not end")
	}
	r := e.latest()
	if r.Status != store.RoundStopped || !strings.Contains(r.StopReason, "the homelab is down") {
		t.Fatalf("round = %s, reason %q; want a stop that names the homelab", r.Status, r.StopReason)
	}
	if len(e.ag.starts) != 0 {
		t.Fatalf("%d agents started with the vault down", len(e.ag.starts))
	}
	rec.down = false
	if err := Resume(e.run); err != nil {
		t.Fatal(err)
	}
	e.tick()
	if got := e.latest().Status; got != store.RoundRunning || len(e.ag.starts) != 1 {
		t.Fatalf("after resume: round = %s, agents = %d; want a running round with 1 agent", got, len(e.ag.starts))
	}
}

// TestTheTasksHaveTheLessons checks that each task has the lessons of the workspace of the run.
func TestTheTasksHaveTheLessons(t *testing.T) {
	e := newEnv(t, "auto")
	rec := vaultOn(e, true)
	rec.workspace, rec.lessons = filepath.Base(e.run.Main), "- Run the unit tests first.\n"
	e.toExplore()
	for _, node := range []string{"questions", "explore"} {
		if task := e.lastStart(node).Task; !strings.Contains(task, "## Lessons of this workspace\n") || !strings.Contains(task, "- Run the unit tests first.\n") {
			t.Errorf("the %s task has no lessons:\n%s", node, task)
		}
	}
}
