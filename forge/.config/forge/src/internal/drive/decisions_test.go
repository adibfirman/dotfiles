package drive

import (
	"reflect"
	"testing"

	"forge/internal/store"
)

// TestCannotFixLines checks that only the "Cannot fix:" items of the Notes section count.
func TestCannotFixLines(t *testing.T) {
	text := "## Changes\n- none\n\n## Notes\n- Cannot fix: the laws must change: params_then_exec has 12 unreachable rows.\n- Not run: the tests.\n\n## Assumptions\n- Cannot fix: this is not a note.\n\nSUMMARY: x\nSTATUS: done\n"
	want := []string{"Cannot fix: the laws must change: params_then_exec has 12 unreachable rows."}
	if got := cannotFixLines(text); !reflect.DeepEqual(got, want) {
		t.Errorf("cannotFixLines = %v, want %v", got, want)
	}
	if got := cannotFixLines("## Notes\nnone\n"); len(got) != 0 {
		t.Errorf("no Cannot fix line: got %v", got)
	}
}

// TestWaitsForDecisions checks the wait state of a round stopped for decisions.
func TestWaitsForDecisions(t *testing.T) {
	r := store.Round{Status: store.RoundStopped, StopReason: decisionsStop + ": 1 finding(s) of fix-review need your decision"}
	if !WaitsForDecisions(r) {
		t.Error("stopped for decisions: want true")
	}
	r.Closed = true
	if WaitsForDecisions(r) {
		t.Error("closed round: want false")
	}
}
