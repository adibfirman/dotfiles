package drive

import (
	"fmt"
	"strings"

	"forge/internal/bendx"
	"forge/internal/judge"
	"forge/internal/store"
)

// modelChangeLabel is the label of the line that the plan agent ends with when the follow-up needs a change of the
// model or the laws: `MODEL: change`. roles/plan.md defines the line and the section below.
const modelChangeLabel = "MODEL"

// modelChangeSection is the section of the plan output that says what must change in the model or the laws.
const modelChangeSection = "Model change"

// followupStart picks the start step of a follow-up round, and the reason that the round log gives. closed is the
// stopped round that the follow-up closed, or nil when the last round is done. A follow-up starts at explore. It
// starts at plan only when it names plan, and the spec, the model, and the laws of the run are whole. A check that
// cannot read the run is a reason for explore too: the round must always open.
func followupStart(run store.Run, f store.Followup, closed *store.Round) (store.Step, string) {
	if f.Start != string(store.StepPlan) {
		if closed != nil {
			return store.StepExplore, fmt.Sprintf("round %d was stopped and is closed, so the round starts at explore", closed.N)
		}
		return store.StepExplore, "a follow-up starts at explore"
	}
	why, err := planStartProblem(run, closed)
	if err != nil {
		why = "the program cannot check the laws (" + err.Error() + ")"
	}
	if why != "" {
		return store.StepExplore, fmt.Sprintf("the follow-up names the start step plan, but %s, so the round starts at explore", why)
	}
	return store.StepPlan, "the follow-up names the start step plan, and the spec and the laws are whole"
}

// planStartProblem says why a follow-up round cannot start at plan, or "" when it can. A round that starts at plan
// runs no explore, no model, and no laws, so the run must have a spec and a laws list with no problem, each law
// must have the approval of the user, and a stopped round must have stopped in the execute step: an earlier stop
// can leave the spec, the model, or the laws in a half state.
func planStartProblem(run store.Run, closed *store.Round) (string, error) {
	if !exists(run.SpecPath()) {
		return "the run has no spec", nil
	}
	if !exists(lawsMdPath(run)) {
		return "the run has no laws list", nil
	}
	laws, problems, err := lawsList(run)
	if err != nil {
		return "", err
	}
	if len(problems) > 0 {
		return "the laws list has a problem: " + problems[0], nil
	}
	states, err := lawStates(run, slugsOf(laws))
	if err != nil {
		return "", err
	}
	for _, l := range laws {
		if states[l.Slug] != "approved" {
			return fmt.Sprintf("the law %s waits for the approval of the user", l.Slug), nil
		}
	}
	if closed != nil && closed.Step != store.StepExecute {
		return fmt.Sprintf("round %d stopped in the step %s, before execute", closed.N, closed.Step), nil
	}
	return "", nil
}

// countTimes writes a count for a stop reason: "1 time", or "<n> times".
func countTimes(n int) string {
	if n == 1 {
		return "1 time"
	}
	return fmt.Sprintf("%d times", n)
}

// wantsModelChange reports whether the output of the plan node ends with the line MODEL: change.
func wantsModelChange(text string) bool {
	return strings.EqualFold(lastValue(text, modelChangeLabel), "change")
}

// planNeedsModel handles a plan node of a round that started at plan, when its follow-up needs a change of the
// model or the laws. The round goes back to the model and the laws: the need goes to SPEC.md as a note, the model,
// the audit, and the laws run again, and the plan node runs again after them. A round does this at most
// plan.proveReturns times (the loops file, 1 when it names no number). The next ask stops the round: then the
// follow-up needs a new rule, and only explore writes a rule.
func planNeedsModel(run *store.Run, d *Deps, r *store.Round, id, text string) error {
	if r.Start != store.StepPlan {
		return failTry(run, d, r, id, "MODEL: change is only for a round that starts at plan. In this round the model and the laws already ran with the follow-up, so write the plan")
	}
	what, _ := judge.Section(text, modelChangeSection)
	what = strings.TrimSpace(what)
	if what == "" {
		return failTry(run, d, r, id, "MODEL: change needs the section ## "+modelChangeSection+" that says what must change in the model or the laws")
	}
	if limit := d.loops().Plan.ProveReturns; r.PlanReturns >= limit {
		return stopRound(run, d, r, fmt.Sprintf("the plan asks again for a change of the model or the laws, and the round already went back to prove %s, which is the limit plan.proveReturns. The follow-up needs explore: send it again with no --start plan. The plan says: %s", countTimes(r.PlanReturns), firstLine(what)))
	}
	r.PlanReturns++
	spec, err := readOptional(run.SpecPath())
	if err != nil {
		return err
	}
	date := d.now().Format("2006-01-02")
	note := fmt.Sprintf("The plan of round %d needs this change of the model or the laws: %s", r.N, what)
	if err := writeText(run.SpecPath(), judge.AddFollowupNote(spec, date, note)); err != nil {
		return err
	}
	if err := logLine(run, d, r.N, id, "notice", "the plan needs a change of the model or the laws: its note went to SPEC.md, and the model and the laws run again"); err != nil {
		return err
	}
	if err := writeLawsBefore(*run, r.N); err != nil {
		return err
	}
	if err := queueModelAndLaws(run, d, r); err != nil {
		return err
	}
	// The plan node waits again. It starts after the model, the audit, the laws, and the proofs: nextStartable holds
	// every other node back while one of them is open.
	node := r.Node(id)
	if err := d.Agent.Close(*run, r.N, id, node.Tries+1, node.Terminal); err != nil {
		if err := logLine(run, d, r.N, id, "notice", "the terminal did not close before the model runs again: "+err.Error()); err != nil {
			return err
		}
	}
	node.Terminal = ""
	node.LastError = ""
	node.Hint = ""
	node.Status = store.NodeWaiting
	node.Tries++
	node.Nudged = false
	if err := clearOverride(*run, r.N, id); err != nil {
		return err
	}
	return logLine(run, d, r.N, id, "notice", node.Title+" runs again")
}

// ranNoProofs reports whether the round ran no prove step: it started at plan, and its plan did not send it back to
// the model and the laws. Such a round has no proof node, so its proof gaps come from the proofs of the run.
func ranNoProofs(r store.Round) bool {
	return r.Start == store.StepPlan && r.Node("laws") == nil
}

// proofGapSlugs returns the laws that are a proof gap for the plan, the review, and the report of a round: each
// law whose proof node of the round is a gap. In a round that ran no prove step, it is each law with no proof that
// holds for the model and the law as they are now.
func proofGapSlugs(run store.Run, r store.Round) ([]string, error) {
	var out []string
	inRound := map[string]bool{}
	for _, n := range r.Nodes {
		if n.Kind != store.KindProof {
			continue
		}
		inRound[n.Law] = true
		if n.Gap {
			out = append(out, n.Law)
		}
	}
	if !ranNoProofs(r) {
		return out, nil
	}
	laws, problems, err := lawsList(run)
	if err != nil || len(problems) > 0 {
		return out, err
	}
	proved, err := store.LoadProved(run)
	if err != nil {
		return nil, err
	}
	hashes := map[string]bendx.Hash{}
	for slug, p := range proved {
		hashes[slug] = bendx.Hash{Model: p.Model, Laws: p.Laws, Proof: p.Proof}
	}
	for _, slug := range bendx.NeedsProof(run.LawsDir(), slugsOf(laws), hashes) {
		if !inRound[slug] {
			out = append(out, slug)
		}
	}
	return out, nil
}
