package drive

import (
	"os"
	"strings"
	"testing"
	"time"

	"forge/internal/store"
)

// asksOut is the output of an explore node of mode me that has choice questions for the user.
const asksOut = "MORE: answers\nSUMMARY: 1 choice question\nSTATUS: done\n"

// TestModeMeQuestionsStopTheRound checks the path of the choice questions of mode me: the explore node writes the
// asks file, the round stops and waits for the answers, and Answer runs the explore node again as a new run.
func TestModeMeQuestionsStopTheRound(t *testing.T) {
	e := newEnv(t, "me")
	e.toExplore()
	writeTo(t, e.run.AsksPath(), "Q1: keep the row or drop it?\n")
	e.out("explore", asksOut)
	e.tick()
	r := e.latest()
	if !WaitsForAnswers(r) {
		t.Fatalf("round = %s, reason %q; want a round that waits for answers", r.Status, r.StopReason)
	}
	if !strings.Contains(r.StopReason, e.run.AsksPath()) {
		t.Fatalf("stop reason %q does not name the asks file", r.StopReason)
	}
	if err := Resume(e.run); err == nil || !strings.Contains(err.Error(), "forge answer") {
		t.Fatalf("Resume = %v, want a refusal that names forge answer", err)
	}
	if err := Answer(e.run); err == nil || !strings.Contains(err.Error(), "answers file is missing") {
		t.Fatalf("Answer with no answers file = %v, want the missing file error", err)
	}
	writeTo(t, e.run.AnswersPath(), "Q1: keep the row or drop it?\nA1: keep it\n")
	if err := Answer(e.run); err != nil {
		t.Fatal(err)
	}
	e.tick()
	n := e.node("explore")
	if n.Status != store.NodeRunning || n.LastError != "" {
		t.Fatalf("explore = %s with error %q, want a running node with no error", n.Status, n.LastError)
	}
	task := e.lastStart("explore").Task
	for _, want := range []string{e.run.AnswersPath(), e.run.AsksPath()} {
		if !strings.Contains(task, want) {
			t.Fatalf("the explore task lacks %s:\n%s", want, task)
		}
	}
	if strings.Contains(task, "## Retry") {
		t.Fatalf("the run after the answers has a retry section:\n%s", task)
	}
}

// TestAnswerNeedsNewAnswers checks that answers older than the questions do not count: a second question round
// needs the answers file to be written again.
func TestAnswerNeedsNewAnswers(t *testing.T) {
	e := newEnv(t, "me")
	e.toExplore()
	writeTo(t, e.run.AnswersPath(), "A1: keep it\n")
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(e.run.AnswersPath(), old, old); err != nil {
		t.Fatal(err)
	}
	writeTo(t, e.run.AsksPath(), "Q2: one more choice?\n")
	e.out("explore", asksOut)
	e.tick()
	if err := Answer(e.run); err == nil || !strings.Contains(err.Error(), "older than the questions") {
		t.Fatalf("Answer = %v, want the older answers error", err)
	}
}

// TestMoreAnswersRefused checks the two cases where MORE: answers is a failed try: mode auto, and no asks file.
func TestMoreAnswersRefused(t *testing.T) {
	t.Run("mode auto", func(t *testing.T) {
		e := newEnv(t, "auto")
		e.toExplore()
		writeTo(t, e.run.AsksPath(), "Q1: keep the row?\n")
		e.out("explore", asksOut)
		e.tick()
		if got := e.node("explore").LastError; !strings.Contains(got, "not accepted in mode auto") {
			t.Fatalf("last error = %q", got)
		}
	})
	t.Run("no asks file", func(t *testing.T) {
		e := newEnv(t, "me")
		e.toExplore()
		e.out("explore", asksOut)
		e.tick()
		if got := e.node("explore").LastError; !strings.Contains(got, "questions-for-you.md") {
			t.Fatalf("last error = %q", got)
		}
	})
}

// TestFollowupRoundIsAutoUnlessItAsksForMe checks the mode of a follow-up round of a run that started in mode me.
func TestFollowupRoundIsAutoUnlessItAsksForMe(t *testing.T) {
	run := store.Run{Explore: "me"}
	cases := []struct {
		name  string
		round store.Round
		want  string
	}{
		{"round 1 has the mode of the run", store.Round{N: 1}, "me"},
		{"a follow-up with no mode is auto", store.Round{N: 2, Followup: &store.Followup{Text: "x"}}, "auto"},
		{"a follow-up that asks for me is me", store.Round{N: 2, Followup: &store.Followup{Text: "x", Explore: "me"}}, "me"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := exploreMode(run, c.round); got != c.want {
				t.Fatalf("mode = %q, want %q", got, c.want)
			}
		})
	}
}
