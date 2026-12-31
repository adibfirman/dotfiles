package drive

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"forge/internal/coord"
	"forge/internal/store"
)

// TestSetupRunsBeforeTheCode checks that a new round gets a setup node after the plan, that the setup asks the
// coordinator for the repo of the plan and runs its command, and that the code node waits for the setup.
func TestSetupRunsBeforeTheCode(t *testing.T) {
	t.Setenv("FORGE_SLOT_DIR", t.TempDir())
	e := newEnv(t, "auto")
	e.co.commands = []coord.CommandAnswer{{Command: "mkdir -p .forge/setup-test && touch .forge/setup-test/ready", Reason: "test setup"}}
	e.toCode()
	if got := e.node("setup"); got.Status != store.NodeDone {
		t.Fatalf("setup node = %+v, want done", got)
	}
	if got := e.node("code-t1").Deps; !slices.Equal(got, []string{"setup"}) {
		t.Errorf("code-t1 deps = %q, want [setup]", got)
	}
	if _, err := os.Stat(filepath.Join(e.run.Worktree, ".forge", "setup-test", "ready")); err != nil {
		t.Errorf("the setup command did not run: %v", err)
	}
	var kinds []string
	for _, in := range e.co.commandInputs {
		kinds = append(kinds, in.Kind+" "+in.Repo)
	}
	if want := []string{"setup app", "lint app", "typecheck app"}; !slices.Equal(kinds, want) {
		t.Errorf("command questions = %q, want %q: the setup, then the checks before the code", kinds, want)
	}
	if !slices.Contains(e.ag.nodesStarted(), "code-t1") {
		t.Errorf("code-t1 did not start after the setup: %q", e.ag.nodesStarted())
	}
}

// TestSetupThatChangesAFileInTheMainCheckoutIsReported checks a setup that adds a file outside .gitignore when
// the worktree is the main checkout (--here): the program removes nothing, asks the coordinator again with the
// reason, and a second answer of none keeps the setup failed.
func TestSetupThatChangesAFileInTheMainCheckoutIsReported(t *testing.T) {
	t.Setenv("FORGE_SLOT_DIR", t.TempDir())
	e := newEnv(t, "auto")
	e.co.commands = []coord.CommandAnswer{{Command: "touch new-file.txt"}, {Reason: "nothing to set up"}}
	e.toCode()
	if _, err := os.Stat(filepath.Join(e.run.Worktree, "new-file.txt")); err != nil {
		t.Errorf("new-file.txt was removed from the main checkout: %v", err)
	}
	if len(e.co.commandInputs) != 2 || !strings.Contains(e.co.commandInputs[1].Refused, "new-file.txt") || !strings.Contains(e.co.commandInputs[1].Refused, "main checkout") {
		t.Errorf("command questions = %+v, want a second ask with the changed file and the main checkout note", e.co.commandInputs)
	}
	if why := setupFailure(e.run, 1, "app"); !strings.Contains(why, "new-file.txt") {
		t.Errorf("setupFailure = %q, want the changed file", why)
	}
}
