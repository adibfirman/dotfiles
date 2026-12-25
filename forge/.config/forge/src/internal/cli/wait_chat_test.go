package cli

import (
	"io"
	"os"
	"slices"
	"strings"
	"testing"

	"forge/internal/hc"
	"forge/internal/store"
)

// waitingRound saves a stopped round 1 that waits for answers, with the asks file.
func waitingRound(t *testing.T, run store.Run) {
	t.Helper()
	writeFile(t, run.AsksPath(), "Q1: keep the row or drop it?\n")
	r := store.Round{
		N: 1, Status: store.RoundStopped, Step: store.StepExplore,
		StopReason: "the questions wait for your answers: read " + run.AsksPath(),
		Nodes:      []store.Node{{ID: "explore", Kind: store.KindExplore, Status: store.NodeStopped}},
	}
	if err := store.SaveRound(run, r); err != nil {
		t.Fatal(err)
	}
}

// TestWaitStartsChatWhenNoneRuns checks that a round that waits for the user starts the chat of the run in the
// background, with the wait as its first prompt, and does not show it.
func TestWaitStartsChatWhenNoneRuns(t *testing.T) {
	e, h, run := chatSetup(t)
	waitingRound(t, run)
	e.tellChatAboutWait(run, io.Discard)
	if len(h.runs) != 1 {
		t.Fatalf("chat starts = %d, want 1", len(h.runs))
	}
	sent := slices.ContainsFunc(h.Calls, func(c string) bool {
		return strings.HasPrefix(c, "Send "+chatName(run)+" ") && strings.Contains(c, run.AsksPath())
	})
	if !sent {
		t.Fatalf("no Send to %s naming %s: %v", chatName(run), run.AsksPath(), h.Calls)
	}
	if slices.ContainsFunc(h.Calls, func(c string) bool { return strings.HasPrefix(c, "Focus") }) {
		t.Fatalf("the chat was shown: %v", h.Calls)
	}
}

// TestWaitTellsLiveChat checks that a live chat gets the wait as one message, and that no second chat starts.
func TestWaitTellsLiveChat(t *testing.T) {
	e, h, run := chatSetup(t)
	waitingRound(t, run)
	if err := writeChatFile(run.Dir, chatFile{Terminal: "t-chat", Session: "s"}); err != nil {
		t.Fatal(err)
	}
	h.Infos["t-chat"] = hc.Info{State: "live", Turn: 1, Status: "idle"}
	e.tellChatAboutWait(run, io.Discard)
	if len(h.runs) != 0 {
		t.Fatalf("a second chat started: %v", h.runs)
	}
	sent := slices.ContainsFunc(h.Calls, func(c string) bool {
		return strings.HasPrefix(c, "Send t-chat ") && strings.Contains(c, run.AsksPath())
	})
	if !sent {
		t.Fatalf("the live chat got no message that names the asks file: %v", h.Calls)
	}
}

// TestAnswerCommand checks forge answer: it refuses a round with no answers file, and with the file it makes the
// round run again.
func TestAnswerCommand(t *testing.T) {
	e, _, run := chatSetup(t)
	waitingRound(t, run)
	if code, _, errOut := runCmd(e, "answer", "--run", run.Dir); code == 0 || !strings.Contains(errOut, "answers file is missing") {
		t.Fatalf("answer with no answers file: exit %d, %q", code, errOut)
	}
	if err := os.WriteFile(run.AnswersPath(), []byte("A1: keep it\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := runCmd(e, "answer", "--run", run.Dir); code != 0 {
		t.Fatalf("answer: exit %d, %q", code, errOut)
	}
	r, _, err := store.LatestRound(run)
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != store.RoundRunning || r.Node("explore").Status != store.NodeWaiting {
		t.Fatalf("round = %s, explore = %s; want a running round with a waiting explore node", r.Status, r.Node("explore").Status)
	}
}
