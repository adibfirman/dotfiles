package cli

import (
	"errors"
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

// TestWaitMessageRisks checks that a round stopped for the risks of its review sends the chat to findings.md, with the
// 2 choices of the user.
func TestWaitMessageRisks(t *testing.T) {
	run := store.Run{Dir: t.TempDir()}
	r := store.Round{N: 3, Status: store.RoundStopped, StopReason: "risks of the review wait for you: the review found 1 risk(s) that you did not accept yet"}
	got := waitMessage(run, r)
	for _, want := range []string{drive.FindingsPath(run, 3), "accept, or fix"} {
		if !strings.Contains(got, want) {
			t.Errorf("waitMessage = %q, want %q", got, want)
		}
	}
}

// TestChatNews checks which ends of a driver reach the chat of the run, and what the message names.
func TestChatNews(t *testing.T) {
	const wait = "the questions wait for your answers: read asks.md"
	stopped := func(reason string) store.Round {
		return store.Round{N: 1, Status: store.RoundStopped, Step: store.StepProve, StopReason: reason}
	}
	closed := stopped("the homelab is down")
	closed.Closed = true
	cases := []struct {
		name     string
		round    store.Round
		driveErr error
		want     []string
	}{
		{"a node that failed", stopped("Write the code failed 4 times\nwith the same error"), nil,
			[]string{"Round 1", "stopped at prove", "Write the code failed 4 times with the same error", "report.md", "log.jsonl", "ask me before"}},
		{"a driver that failed", stopped(wait), errors.New("loops.json has a fault"),
			[]string{"driver", "loops.json has a fault", "ask me before"}},
		{"a wait for the user", stopped(wait), nil, []string{"choice questions"}},
		{"the user stopped it", stopped(drive.UserStop), nil, nil},
		{"a follow-up closed it", closed, nil, nil},
		{"a round that is done", store.Round{N: 1, Status: store.RoundDone, Step: store.StepExecute}, nil, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			run := store.Run{Dir: t.TempDir()}
			if err := store.SaveRound(run, c.round); err != nil {
				t.Fatal(err)
			}
			got := chatNews(run, c.driveErr)
			if c.want == nil && got != "" {
				t.Fatalf("chatNews = %q, want no message", got)
			}
			for _, part := range c.want {
				if !strings.Contains(got, part) {
					t.Errorf("chatNews = %q, want %q", got, part)
				}
			}
			if strings.Contains(got, "\n") {
				t.Errorf("chatNews = %q, want one line", got)
			}
		})
	}
}
