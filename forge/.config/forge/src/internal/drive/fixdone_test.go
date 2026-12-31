package drive

import (
	"os"
	"strings"
	"testing"

	"forge/internal/store"
)

// TestCannotFixStopsTheRound checks that a "Cannot fix:" note of a fix node stops the round with decisions.md.
func TestCannotFixStopsTheRound(t *testing.T) {
	e := newEnv(t, "auto")
	e.config("true")
	e.toReview()
	e.out("review", "SKILLS: technical, code-review\n## Risks\n- none\nVERDICT: fix\nCOMPARE: match\n## Must fix\n- x.txt: change it\nSTATUS: done\n")
	e.tick()
	e.out("fix-review", "## Changes\n- none\n\n## Notes\n- Cannot fix: the laws must change: the model has rows the code never reaches.\n\nSUMMARY: cannot fix\nSTATUS: done\n")
	e.tick()
	r := e.latest()
	if r.Status != store.RoundStopped || !strings.HasPrefix(r.StopReason, decisionsStop) {
		t.Fatalf("status %q, reason %q", r.Status, r.StopReason)
	}
	data, err := os.ReadFile(DecisionsPath(e.run, r.N))
	if err != nil || !strings.Contains(string(data), "Cannot fix: the laws must change") {
		t.Fatalf("decisions.md = %q, %v", data, err)
	}
}

// TestReviewFixWithNoChangeSkipsTestsAndReview checks that a review fix that changed no file does not start the
// review again before the coordinator decides.
func TestReviewFixWithNoChangeSkipsTestsAndReview(t *testing.T) {
	e := newEnv(t, "auto")
	e.config("true")
	e.toReview()
	e.out("review", "SKILLS: technical, code-review\n## Risks\n- none\nVERDICT: fix\nCOMPARE: match\n## Must fix\n- x.txt: change it\nSTATUS: done\n")
	e.tick()
	e.out("fix-review", "## Changes\n- none\n\n## Notes\nnone\n\nSUMMARY: nothing changed\nSTATUS: done\n")
	e.tick()
	reviews := 0
	for _, n := range e.ag.nodesStarted() {
		if n == "review" {
			reviews++
		}
	}
	if reviews != 1 {
		t.Fatalf("review starts = %d, want 1: the review must not run again on the same code", reviews)
	}
}
