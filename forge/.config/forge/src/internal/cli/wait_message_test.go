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

// TestWaitMessageApproval checks that an approval wait asks chat for compact user stories without Bend code.
func TestWaitMessageApproval(t *testing.T) {
	run := store.Run{Dir: t.TempDir()}
	r := store.Round{N: 1, Status: store.RoundStopped, StopReason: "the laws wait for your approval: 1 of 1 laws are new or changed"}
	got := waitMessage(run, r)
	for _, want := range []string{drive.ProposalPath(run), "user story", "do not paste Bend code"} {
		if !strings.Contains(got, want) {
			t.Errorf("waitMessage = %q, want %q", got, want)
		}
	}
	if strings.Contains(got, "and its Bend text") {
		t.Errorf("waitMessage = %q, must not ask chat for Bend text", got)
	}
}
