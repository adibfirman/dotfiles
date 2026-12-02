package drive

import (
	"fmt"
	"os"
	"strings"

	"forge/internal/store"
)

// answersStop is the start of the stop reason of a round whose explore node has choice questions for the user.
const answersStop = "the questions wait for your answers"

// WaitsForAnswers reports whether the round is stopped and waits for the answers of the user to the choice
// questions of its explore node.
func WaitsForAnswers(r store.Round) bool {
	return r.Status == store.RoundStopped && !r.Closed && strings.HasPrefix(r.StopReason, answersStop)
}

// askUser handles an explore output with the line MORE: answers. It is accepted in mode me only, and only when
// the asks file has text. Then the round stops and waits for the answers: the user reads the questions in the
// chat of the run, the chat writes the answers file, and forge answer runs the explore node again.
func askUser(run *store.Run, d *Deps, r *store.Round, id string) error {
	if exploreMode(*run, *r) != "me" {
		return failTry(run, d, r, id, "MORE: answers is not accepted in mode auto: decide each choice and write the spec")
	}
	text, err := readOptional(run.AsksPath())
	if err != nil {
		return err
	}
	if strings.TrimSpace(text) == "" {
		return failTry(run, d, r, id, "MORE: answers needs "+run.AsksPath()+" with the choice questions")
	}
	reason := fmt.Sprintf("%s: read %s. Answer in the chat of the run. The chat writes %s and runs forge answer", answersStop, run.AsksPath(), run.AnswersPath())
	return stopRound(run, d, r, reason)
}

// Answer makes a round that waits for answers run again: the explore node starts again and reads the answers
// file. The answers file must exist and be as new as the asks file, so that an old answer does not count for a
// new question. The run of explore again is not a failed try. It does not start a driver.
func Answer(run store.Run) error {
	r, ok, err := store.LatestRound(run)
	if err != nil {
		return err
	}
	if !ok || !WaitsForAnswers(r) {
		return fmt.Errorf("the run has no round that waits for answers")
	}
	asks, err := os.Stat(run.AsksPath())
	if err != nil {
		return fmt.Errorf("the questions file is missing: %s", run.AsksPath())
	}
	answers, err := os.Stat(run.AnswersPath())
	if err != nil {
		return fmt.Errorf("the answers file is missing: write the answers to %s first", run.AnswersPath())
	}
	if answers.ModTime().Before(asks.ModTime()) {
		return fmt.Errorf("the answers file is older than the questions: write the new answers to %s first", run.AnswersPath())
	}
	r.Status = store.RoundRunning
	r.StopReason = ""
	for i := range r.Nodes {
		n := &r.Nodes[i]
		if n.Status != store.NodeStopped {
			continue
		}
		n.Status = store.NodeWaiting
		if n.Kind == store.KindExplore {
			// The next run of explore is a new run, not a retry: it has no error and no hint, and its output gets
			// its own name.
			n.Tries++
			n.LastError = ""
			n.Hint = ""
			n.Nudged = false
		}
	}
	if err := store.AppendLog(run, r.N, store.LogLine{Kind: "notice", Text: "the user answered the questions, and the explore node runs again"}); err != nil {
		return err
	}
	return store.SaveRound(run, r)
}
