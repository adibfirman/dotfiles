package drive

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"forge/internal/coord"
	"forge/internal/judge"
	"forge/internal/store"
)

// resultRetryTooMany ends the stop reason of a cause that the coordinator already sent back the limit of times.
// The limit is coordinator.sendBacks of the loops file.
func resultRetryTooMany(limit int) string {
	if limit == 1 {
		return "the coordinator already sent it back 1 time"
	}
	return fmt.Sprintf("the coordinator already sent it back %d times", limit)
}

// Causes of a stop that comes from a result. Each cause has its own retry count in a round.
const (
	causeMismatch  = "mismatch"
	causeNeedsUser = "needs-user"
	causeFixLoop   = "fix-loop"
)

// resultCause is the retry count and the earlier coordinator answers of one cause in a round.
type resultCause struct {
	Retries int      `json:"retries"`
	Earlier []string `json:"earlier"`
}

// resultRetriesPath is the file that holds the result-cause counts of a round.
func resultRetriesPath(run store.Run, n int) string {
	return filepath.Join(run.RoundDir(n), "result-retries.json")
}

// loadResultRetries reads the result-cause counts of a round. A round without the file has none.
func loadResultRetries(run store.Run, n int) (map[string]resultCause, error) {
	out := map[string]resultCause{}
	text, err := readOptional(resultRetriesPath(run, n))
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(text) == "" {
		return out, nil
	}
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		return nil, fmt.Errorf("read result-retries.json: %w", err)
	}
	return out, nil
}

// saveResultRetries writes the result-cause counts of a round. It writes a temporary file first, then renames it,
// so a restart never reads half a file.
func saveResultRetries(run store.Run, n int, counts map[string]resultCause) error {
	path := resultRetriesPath(run, n)
	data, err := json.MarshalIndent(counts, "", "  ")
	if err != nil {
		return fmt.Errorf("encode result-retries.json: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create folder for result-retries.json: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("rename %s: %w", tmp, err)
	}
	return nil
}

// stopFromResult handles a stop that a result of node id causes. The program does not stop at once:
// it asks the coordinator first. A retry sends the node back with the hint. A stop, or an answer that cannot
// be used, stops the round with the program's reason, and the coordinator's reason after it when it gave one.
// A cause that the coordinator already sent back the limit of times stops the round without a question.
func stopFromResult(run *store.Run, d *Deps, r *store.Round, id, cause, reason string) error {
	return stopFromResultWith(run, d, r, id, cause, reason, func(hint string) error {
		return sendBackWithHint(run, d, r, id, reason, hint)
	})
}

// stopFromResultWith is stopFromResult with the action of a retry given by the caller. A retry calls retry with the hint.
func stopFromResultWith(run *store.Run, d *Deps, r *store.Round, id, cause, reason string, retry func(hint string) error) error {
	counts, err := loadResultRetries(*run, r.N)
	if err != nil {
		return err
	}
	entry := counts[cause]
	if limit := d.loops().Coordinator.SendBacks; entry.Retries >= limit {
		return stopRound(run, d, r, reason+": "+resultRetryTooMany(limit))
	}
	node := r.Node(id)
	outText, err := readOptional(outputOf(*run, r.N, *node))
	if err != nil {
		return err
	}
	dec := d.Coord.AskStop(context.Background(), coord.StopInput{
		RunDir:     run.Dir,
		Node:       id,
		Title:      node.Title,
		About:      "stop the round, because: " + reason,
		OutputTail: judge.Tail(outText, tailLines),
		Earlier:    entry.Earlier,
		SpecPath:   run.SpecPath(),
	})
	try := node.Tries + 1
	node.Decisions = append(node.Decisions, store.Decision{
		At:     d.stamp(),
		Try:    try,
		Kind:   store.DecisionKind(dec.Kind),
		Reason: dec.Reason,
		Hint:   dec.Hint,
	})
	title := node.Title
	if err := logLine(run, d, r.N, id, "decision", fmt.Sprintf("%s, try %d: %s: %s", title, try, dec.Kind, dec.Reason)); err != nil {
		return err
	}
	if dec.Kind == "retry" {
		entry.Retries++
		entry.Earlier = append(entry.Earlier, "retry: "+dec.Hint)
		counts[cause] = entry
		if err := saveResultRetries(*run, r.N, counts); err != nil {
			return err
		}
		return retry(dec.Hint)
	}
	entry.Earlier = append(entry.Earlier, "stop: "+dec.Reason)
	counts[cause] = entry
	if err := saveResultRetries(*run, r.N, counts); err != nil {
		return err
	}
	stopReason := reason
	if !dec.Fallback && dec.Reason != "" {
		stopReason += ": " + dec.Reason
	}
	return stopRound(run, d, r, stopReason)
}

// sendBackWithHint closes the terminal of a running node, sets the hint and the error, then runs the node again
// through bump, the same way the flow runs a node again.
func sendBackWithHint(run *store.Run, d *Deps, r *store.Round, id, errText, hint string) error {
	node := r.Node(id)
	if node.Status == store.NodeRunning {
		if err := d.Agent.Close(*run, r.N, id, node.Tries+1, node.Terminal); err != nil {
			return fmt.Errorf("close %s before a retry: %w", id, err)
		}
		node.Terminal = ""
	}
	node.Ended = d.stamp()
	node.LastError = errText
	node.Hint = hint
	return bump(run, d, r, id)
}
