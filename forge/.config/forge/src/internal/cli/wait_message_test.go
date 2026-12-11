package cli

import (
	"strings"
	"testing"

	"forge/internal/drive"
	"forge/internal/store"
)

// TestWaitMessageDecisions checks that a round stopped for decisions gives the chat a message with decisions.md.
func TestWaitMessageDecisions(t *testing.T) {
	run := store.Run{Dir: t.TempDir()}
	r := store.Round{N: 2, Status: store.RoundStopped, StopReason: "decisions wait for you: 1 finding(s) of fix-review need your decision"}
	got := waitMessage(run, r)
	if !strings.Contains(got, drive.DecisionsPath(run, 2)) {
		t.Errorf("waitMessage = %q, want the path of decisions.md", got)
	}
}
