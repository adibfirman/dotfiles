package drive

import (
	"fmt"
	"path/filepath"
	"strings"

	"forge/internal/judge"
	"forge/internal/store"
	"forge/internal/tasks"
)

// proofCaseStop is the start of the stop reason of a round whose proofs found a problem with a law.
const proofCaseStop = "the proofs found a problem with a law"

// WaitsForProofCases reports whether the round is stopped and waits for the choice of the user on its proof cases.
func WaitsForProofCases(r store.Round) bool {
	return r.Status == store.RoundStopped && !r.Closed && strings.HasPrefix(r.StopReason, proofCaseStop)
}

// CasesPath returns the path of the file that lists the proof cases for the user.
func CasesPath(run store.Run) string {
	return filepath.Join(run.LawsDir(), "cases.md")
}

// casesText writes the text of laws/cases.md: each law whose proof found a problem, with the result and the use
// case, and the choices that the user has.
func casesText(fixes []tasks.LawFix, laws []judge.Law) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Proof cases that need your choice: %d\n\n", len(fixes))
	b.WriteString("A proof found a problem with each law below. No agent changed a law. Say your choice for each case in the chat of the run. The chat sends it with `forge resume --note`.\n\n")
	b.WriteString("Your choices for each case:\n\n")
	b.WriteString("- Change the rule in the spec, when the rule is wrong.\n")
	b.WriteString("- Change the law, when the law says more or less than the rule.\n")
	b.WriteString("- Change the model, when the model differs from the code.\n")
	b.WriteString("- Make the law a test line, when it cannot be a law.\n")
	for i, f := range fixes {
		fmt.Fprintf(&b, "\n## %d. %s\n\n", i+1, lawTitle(laws, f.Slug))
		fmt.Fprintf(&b, "- Slug: `%s`\n", f.Slug)
		if f.Kind == "untestable" {
			b.WriteString("- Result: untestable. The proof passes, but no wrong model makes it fail, so the law tests nothing.\n")
		} else {
			b.WriteString("- Result: counterexample. The law is false for the case below.\n")
		}
		fmt.Fprintf(&b, "- Use case:\n\n%s\n", strings.TrimSpace(f.UseCase))
	}
	return b.String()
}

// stopForProofCases stops the round when a proof stopped with a counterexample or an untestable result, and no
// other proof waits or runs. It writes the cases to laws/cases.md first. It returns true when the round stopped.
func stopForProofCases(run *store.Run, d *Deps, r *store.Round) (bool, error) {
	lawsNode := r.Node("laws")
	if lawsNode == nil {
		return false, nil
	}
	open := openFixes(*lawsNode)
	cases := 0
	for _, n := range r.Nodes {
		if n.Kind != store.KindProof {
			continue
		}
		if n.Status == store.NodeWaiting || n.Status == store.NodeRunning {
			return false, nil
		}
		if n.Status == store.NodeStopped && contains(open, n.Law) {
			cases++
		}
	}
	if cases == 0 {
		return false, nil
	}
	fixes, err := lawFixes(*run, *lawsNode)
	if err != nil {
		return false, err
	}
	laws, _, _, err := lawsAndTests(*run)
	if err != nil {
		return false, err
	}
	if err := writeText(CasesPath(*run), casesText(fixes, laws)); err != nil {
		return false, err
	}
	reason := fmt.Sprintf("%s. Open cases: %d. Read %s. Then run forge resume --note \"<your choice for each case>\"", proofCaseStop, cases, CasesPath(*run))
	return true, stopRound(run, d, r, reason)
}
