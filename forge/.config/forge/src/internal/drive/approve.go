package drive

import (
	"fmt"
	"path/filepath"
	"strings"

	"forge/internal/bendx"
	"forge/internal/judge"
	"forge/internal/store"
)

// approvalStop is the start of the stop reason of a round that waits for the approval of its laws.
const approvalStop = "the laws wait for your approval"

// WaitsForApproval reports whether the round is stopped and waits for the approval of its laws.
func WaitsForApproval(r store.Round) bool {
	return r.Status == store.RoundStopped && !r.Closed && strings.HasPrefix(r.StopReason, approvalStop)
}

// ProposalPath returns the path of the proposal that the user reads before the approval.
func ProposalPath(run store.Run) string {
	return filepath.Join(run.LawsDir(), "proposal.md")
}

// lawNotePath returns the path of the NOTE.md of a law: its intent and its reason, in plain words.
func lawNotePath(run store.Run, slug string) string {
	return filepath.Join(run.LawDir(slug), "NOTE.md")
}

// lawStates returns the state of each law for the approval: "approved" when approved.json has the hashes that the
// model and the law file have now, "changed" when its LAWS.bend hash differs, "model-changed" when only
// MODEL.bend changed, and "new" when approved.json has no entry.
func lawStates(run store.Run, slugs []string) (map[string]string, error) {
	approved, err := store.LoadApproved(run)
	if err != nil {
		return nil, err
	}
	states := map[string]string{}
	for _, slug := range slugs {
		h, err := bendx.Hashes(run.LawsDir(), slug)
		if err != nil {
			return nil, err
		}
		a, ok := approved[slug]
		switch {
		case !ok:
			states[slug] = "new"
		case a.Laws != h.Laws:
			states[slug] = "changed"
		case a.Model != h.Model:
			states[slug] = "model-changed"
		default:
			states[slug] = "approved"
		}
	}
	return states, nil
}

// lawNoteProblems checks that each law has a NOTE.md with an Intent line and a Why line, which the user reads in the
// proposal, and a Defs line that names defs of the model.
func lawNoteProblems(run store.Run, slugs []string) ([]string, error) {
	model, err := readOptional(filepath.Join(run.LawsDir(), "MODEL.bend"))
	if err != nil {
		return nil, err
	}
	var problems []string
	for _, slug := range slugs {
		text, err := readOptional(lawNotePath(run, slug))
		if err != nil {
			return nil, err
		}
		note, missing := judge.ParseLawNote(text)
		if problem := lawDefsProblem(model, note.Defs); problem != "" && len(note.Defs) > 0 {
			missing = append(missing, problem)
		}
		if len(missing) > 0 {
			problems = append(problems, fmt.Sprintf("laws/%s/NOTE.md has %s", slug, strings.Join(missing, " and ")))
		}
	}
	return problems, nil
}

// writeProposal writes laws/proposal.md from the laws, their notes, the map of the model, the results of the random
// tests, the labels of the facts, the risks that the user did not accept yet, and the open findings of the audit.
func writeProposal(run store.Run, laws []judge.Law, tests []judge.TestLine, states map[string]string, pbt []judge.ProposalPBT, risks []judge.Item) error {
	var list []judge.ProposalLaw
	for _, l := range laws {
		note, err := readOptional(lawNotePath(run, l.Slug))
		if err != nil {
			return err
		}
		parsed, _ := judge.ParseLawNote(note)
		list = append(list, judge.ProposalLaw{Law: l, Note: parsed, State: states[l.Slug]})
	}
	mapText, err := readOptional(modelMapPath(run))
	if err != nil {
		return err
	}
	mm, _ := judge.ParseModelMap(mapText)
	audit, err := loadAudit(run)
	if err != nil {
		return err
	}
	labels, _, err := loadFactLabels(run)
	if err != nil {
		return err
	}
	facts := make([]judge.ProposalFact, 0, len(labels))
	for _, id := range factIDs(labels) {
		facts = append(facts, judge.ProposalFact{ID: id, Label: labels[id].Label, Raised: labels[id].Raised})
	}
	return writeText(ProposalPath(run), judge.Proposal(list, tests, mm)+judge.PBTSection(pbt)+judge.FactsSection(facts, risks)+judge.AuditSection(audit.Findings))
}

// waitForApproval stops the round when a law is new or changed since the last approval of the user, when a random test
// found a counterexample or is weak, or when laws.md has a risk that the user did not accept. It writes the proposal
// first. It returns true when the round stopped. A round with no law and no open risk never waits.
func waitForApproval(run *store.Run, d *Deps, r *store.Round) (bool, error) {
	laws, tests, problems, err := lawsAndTests(*run)
	if err != nil {
		return false, err
	}
	if len(problems) > 0 {
		return false, nil
	}
	risks, err := lawRisks(*run)
	if err != nil {
		return false, err
	}
	spec, err := readOptional(run.SpecPath())
	if err != nil {
		return false, err
	}
	open := judge.OpenRisks(spec, risks)
	states, err := lawStates(*run, slugsOf(laws))
	if err != nil {
		return false, err
	}
	pending := 0
	for _, s := range states {
		if s != "approved" {
			pending++
		}
	}
	pbt, err := pbtResults(*run, laws)
	if err != nil {
		return false, err
	}
	weak := 0
	for _, t := range pbt {
		if t.Result == bendx.PBTWeak && !t.Accepted {
			weak++
		}
	}
	cases := openFixes(*r.Node("laws"))
	if pending == 0 && len(open) == 0 && weak == 0 && len(cases) == 0 {
		// Every risk is accepted. A risk that left laws.md leaves the spec too.
		return false, writeAcceptedRisks(*run, risks)
	}
	if err := writeProposal(*run, laws, tests, states, pbt, open); err != nil {
		return false, err
	}
	what := fmt.Sprintf("%d of %d laws are new or changed", pending, len(laws))
	if len(open) > 0 {
		what += fmt.Sprintf(", and %d risks are not accepted yet", len(open))
	}
	if weak > 0 {
		what += fmt.Sprintf(", and %d laws have a weak random test", weak)
	}
	if len(cases) > 0 {
		reason := fmt.Sprintf("%s: %s, and %d laws are false for an input. Read %s. Then run forge resume --note \"<your choice for each of these laws>\"", approvalStop, what, len(cases), ProposalPath(*run))
		return true, stopRound(run, d, r, reason)
	}
	reason := fmt.Sprintf("%s: %s. Read %s. Then run forge approve, or forge resume --note \"<what must change>\"", approvalStop, what, ProposalPath(*run))
	return true, stopRound(run, d, r, reason)
}

// Approve stores the hashes of every law as approved by the user, with a mark for a weak random test, writes the risks
// of laws.md into the spec as accepted, and makes the round run again. It works only on a round that waits for the
// approval, and it refuses a law with an open counterexample. It returns the count of the laws. It does not start a
// driver.
func Approve(run store.Run) (int, error) {
	r, ok, err := store.LatestRound(run)
	if err != nil {
		return 0, err
	}
	if !ok || !WaitsForApproval(r) {
		return 0, fmt.Errorf("the run has no round that waits for the approval of its laws")
	}
	if n := r.Node("laws"); n != nil && len(openFixes(*n)) > 0 {
		return 0, fmt.Errorf("these laws are false for an input: %s. Choose a fix for each one with forge resume --note", strings.Join(openFixes(*n), ", "))
	}
	laws, _, _, err := lawsAndTests(run)
	if err != nil {
		return 0, err
	}
	approved := map[string]store.Approved{}
	for _, l := range laws {
		h, err := bendx.Hashes(run.LawsDir(), l.Slug)
		if err != nil {
			return 0, err
		}
		rec, err := currentPBT(run, l.Slug)
		if err != nil {
			return 0, err
		}
		approved[l.Slug] = store.Approved{Model: h.Model, Laws: h.Laws, WeakPBT: rec.Result == bendx.PBTWeak}
	}
	if err := store.SaveApproved(run, approved); err != nil {
		return 0, err
	}
	risks, err := lawRisks(run)
	if err != nil {
		return 0, err
	}
	if err := writeAcceptedRisks(run, risks); err != nil {
		return 0, err
	}
	r.Status = store.RoundRunning
	r.StopReason = ""
	r.Note = ""
	text := fmt.Sprintf("the user approved %d laws and accepted %d risks, and the round continues", len(approved), len(risks))
	if err := store.AppendLog(run, r.N, store.LogLine{Kind: "notice", Text: text}); err != nil {
		return 0, err
	}
	return len(approved), store.SaveRound(run, r)
}

// ResumeWithNote continues a stopped round with a note of the user for the model node and the laws node. Both
// nodes run again, the model first, and the laws are proposed again after that. It does not start a driver.
func ResumeWithNote(run store.Run, note string) error {
	r, ok, err := store.LatestRound(run)
	if err != nil {
		return err
	}
	if !ok || r.Status != store.RoundStopped {
		return fmt.Errorf("the run has no stopped round to resume")
	}
	if r.Closed {
		return fmt.Errorf("a closed round cannot resume: send a follow-up")
	}
	if WaitsForRisks(r) {
		return fmt.Errorf("the round waits for your decision on the risks of the review: read %s, then run forge resume --accept <ids> --fix <ids>, with --note for the risks to fix", FindingsPath(run, r.N))
	}
	if r.Node("laws") == nil {
		return fmt.Errorf("a note needs a round that has a laws node, and this round has none")
	}
	r.Status = store.RoundRunning
	r.StopReason = ""
	r.Note = note
	for i := range r.Nodes {
		if r.Nodes[i].Status == store.NodeStopped {
			r.Nodes[i].Status = store.NodeWaiting
		}
	}
	// A resume has no driver Deps. The zero Deps uses the real clock, which is what a log line needs.
	var d Deps
	// The laws run again. The list of the laws now is what that run must not break: the user can ask to make a law
	// a test line, and a law with no proof can then leave the list.
	if err := writeLawsBefore(run, r.N); err != nil {
		return err
	}
	if err := queueModelAndLaws(&run, &d, &r); err != nil {
		return err
	}
	if err := store.AppendLog(run, r.N, store.LogLine{Kind: "notice", Text: "the round resumes with a note of the user: the model node and the laws node run again"}); err != nil {
		return err
	}
	return store.SaveRound(run, r)
}
