package drive

import (
	"fmt"
	"path/filepath"
	"strings"

	"forge/internal/judge"
	"forge/internal/store"
)

// decisionsStop is the start of the stop reason of a round whose fix node found work that only the user can decide.
const decisionsStop = "decisions wait for you"

// WaitsForDecisions reports whether the round is stopped and waits for the decisions of a fix node.
func WaitsForDecisions(r store.Round) bool {
	return r.Status == store.RoundStopped && !r.Closed && strings.HasPrefix(r.StopReason, decisionsStop)
}

// DecisionsPath returns decisions.md of round n.
func DecisionsPath(run store.Run, n int) string {
	return filepath.Join(run.RoundDir(n), "decisions.md")
}

// cannotFixLines returns the "Cannot fix:" items of the ## Notes section of a fix output, without the list mark.
// roles/code.md defines these lines: a finding that the spec forbids, a plan that must change, a model that
// differs from the code, and a conformance test whose own code is wrong.
func cannotFixLines(text string) []string {
	notes, _ := judge.Section(text, "Notes")
	var out []string
	for _, line := range strings.Split(notes, "\n") {
		s := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), "-*+"))
		if strings.HasPrefix(s, "Cannot fix:") {
			out = append(out, s)
		}
	}
	return out
}

// stopForDecisions writes decisions.md and stops the round when the output of a fix node has "Cannot fix:" lines.
// It returns false when the output has none.
func stopForDecisions(run *store.Run, d *Deps, r *store.Round, id, text string) (bool, error) {
	lines := cannotFixLines(text)
	if len(lines) == 0 {
		return false, nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Decisions for you, round %d\n\nThe fix node %s cannot fix these findings. Each one needs your decision.\n\n", r.N, id)
	for _, l := range lines {
		fmt.Fprintf(&b, "- %s\n", l)
	}
	b.WriteString("\nAnswer with forge resume --note \"<your decision>\" for a change of the model or the laws, or with forge followup \"<text>\" for a change of the plan. A plain forge resume runs the tests, the checks, and the review of the other fixes. When the tests or the checks fail in the same way again, their fix node runs one more time.\n")
	path := DecisionsPath(*run, r.N)
	if err := writeText(path, b.String()); err != nil {
		return true, err
	}
	return true, stopRound(run, d, r, fmt.Sprintf("%s: %d finding(s) of %s need your decision. Read %s", decisionsStop, len(lines), id, path))
}
