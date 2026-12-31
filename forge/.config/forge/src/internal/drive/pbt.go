package drive

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"forge/internal/bendx"
	"forge/internal/judge"
	"forge/internal/store"
	"forge/internal/tasks"
)

// pbtRecord is laws/<slug>/pbt.json: the result of the random test (PBT) of a law, with the hashes of the files that
// the program tested. The program writes it. No agent does.
type pbtRecord struct {
	Model  string   `json:"model"`
	Laws   string   `json:"laws"`
	Script string   `json:"script"`
	Defs   []string `json:"defs"`
	Round  int      `json:"round"`
	// UseCase is the story of a counterexample, in plain words.
	UseCase string `json:"useCase,omitempty"`
	bendx.PBTVerdict
}

// sameFiles reports whether both records are about the same model, law, script, and defs.
func (p pbtRecord) sameFiles(q pbtRecord) bool {
	return p.Model == q.Model && p.Laws == q.Laws && p.Script == q.Script && slices.Equal(p.Defs, q.Defs)
}

// pbtPath returns the path of the record of the random test of a law.
func pbtPath(run store.Run, slug string) string {
	return filepath.Join(run.LawDir(slug), "pbt.json")
}

// loadPBT reads the record of a law. A law with no record gives an empty one.
func loadPBT(run store.Run, slug string) (pbtRecord, error) {
	var rec pbtRecord
	text, err := readOptional(pbtPath(run, slug))
	if err != nil || text == "" {
		return rec, err
	}
	if err := json.Unmarshal([]byte(text), &rec); err != nil {
		return rec, fmt.Errorf("parse %s: %w", pbtPath(run, slug), err)
	}
	return rec, nil
}

// pbtNow returns a record with no result: the hashes and the defs of a law as they are now.
func pbtNow(run store.Run, slug string) (pbtRecord, error) {
	h, err := bendx.Hashes(run.LawsDir(), slug)
	if err != nil {
		return pbtRecord{}, err
	}
	script, err := bendx.ScriptHash(run.LawsDir(), slug)
	if err != nil {
		return pbtRecord{}, err
	}
	note, err := readOptional(lawNotePath(run, slug))
	if err != nil {
		return pbtRecord{}, err
	}
	parsed, _ := judge.ParseLawNote(note)
	return pbtRecord{Model: h.Model, Laws: h.Laws, Script: script, Defs: parsed.Defs}, nil
}

// currentPBT returns the record of a law. It is empty when the model, the law, the script, or the defs changed after
// the test.
func currentPBT(run store.Run, slug string) (pbtRecord, error) {
	rec, err := loadPBT(run, slug)
	if err != nil || rec.Result == "" {
		return pbtRecord{}, err
	}
	now, err := pbtNow(run, slug)
	if err != nil || !rec.sameFiles(now) {
		return pbtRecord{}, err
	}
	return rec, nil
}

// pbtChecker returns the checker with the limits of the loops file.
func pbtChecker(d *Deps) bendx.Checker {
	c, limits := d.Bend, d.loops().PBT
	c.PBTRuns, c.PBTMinHits = limits.Runs, limits.MinHits
	return c
}

// weakAccepted reports whether a weak test of a law needs no decision of the user: the user approved this law on this
// model with a weak test, or the law has a proof that holds.
func weakAccepted(run store.Run, slug string, rec pbtRecord, approved map[string]store.Approved) (bool, error) {
	if a := approved[slug]; a.WeakPBT && a.Model == rec.Model && a.Laws == rec.Laws {
		return true, nil
	}
	return proofHolds(run, slug)
}

// proofHolds reports whether the law has a proof for the model and the law as they are now.
func proofHolds(run store.Run, slug string) (bool, error) {
	proved, err := store.LoadProved(run)
	if err != nil {
		return false, err
	}
	p, ok := proved[slug]
	if !ok {
		return false, nil
	}
	hash := map[string]bendx.Hash{slug: {Model: p.Model, Laws: p.Laws, Proof: p.Proof}}
	return len(bendx.NeedsProof(run.LawsDir(), []string{slug}, hash)) == 0, nil
}

// queuePBT gives each law a PBT node after a laws run. A law with a strong test, or with a weak test that the user
// accepted, keeps its result while nothing changed: its node is done with no run. Every other law gets a run.
func queuePBT(run *store.Run, d *Deps, r *store.Round) error {
	laws, _, err := lawsList(*run)
	if err != nil {
		return err
	}
	approved, err := store.LoadApproved(*run)
	if err != nil {
		return err
	}
	closeNodesOfRemovedLaws(r, store.KindPBT, slugsOf(laws))
	for _, l := range laws {
		rec, err := currentPBT(*run, l.Slug)
		if err != nil {
			return err
		}
		keep := rec.Result == bendx.PBTStrong
		if rec.Result == bendx.PBTWeak {
			if keep, err = weakAccepted(*run, l.Slug, rec, approved); err != nil {
				return err
			}
		}
		id := "pbt-" + l.Slug
		if r.Node(id) == nil {
			n := newNode(id, store.StepProve, store.KindPBT, []string{"laws"})
			n.Law = l.Slug
			n.Title = tasks.Title("pbt", l.Slug, l.Title, "", "", "")
			r.Upsert(n)
		}
		n := r.Node(id)
		if keep {
			n.Status = store.NodeDone
			n.Gap = rec.Result == bendx.PBTWeak
			n.Summary = pbtSummary(rec) + " (nothing changed since the last test)"
			continue
		}
		n.Weak, n.Gap, n.Summary = 0, false, ""
		if n.Status == store.NodeDone {
			if err := bump(run, d, r, id); err != nil {
				return err
			}
		}
	}
	return nil
}

// openPBT reports whether a PBT node waits or runs.
func openPBT(r store.Round) bool {
	return slices.ContainsFunc(r.Nodes, func(n store.Node) bool {
		return n.Kind == store.KindPBT && (n.Status == store.NodeWaiting || n.Status == store.NodeRunning)
	})
}

// pbtSummary returns the result of a test in one line.
func pbtSummary(rec pbtRecord) string {
	if rec.Result == bendx.PBTWeak {
		return "weak: " + rec.Reason
	}
	return fmt.Sprintf("%s: %d inputs, %d reach the condition of the law", rec.Result, rec.Runs, rec.Hits)
}

// pbtAgain runs a strong script again with no agent, when its law is the same and the model or the defs changed. It
// returns true when the script is still strong: the node is then done. Every other result, and a check that cannot
// run, goes to an agent.
func pbtAgain(run *store.Run, d *Deps, r *store.Round, id string) (bool, error) {
	node := r.Node(id)
	if node.LastError != "" || node.Hint != "" {
		return false, nil
	}
	rec, err := loadPBT(*run, node.Law)
	if err != nil {
		return false, err
	}
	now, err := pbtNow(*run, node.Law)
	if err != nil {
		return false, err
	}
	if rec.Result != bendx.PBTStrong || rec.Laws != now.Laws {
		return false, nil
	}
	now.PBTVerdict, err = pbtChecker(d).JudgePBT(run.LawsDir(), node.Law, now.Defs)
	if err != nil || now.Result != bendx.PBTStrong {
		return false, nil
	}
	return true, endPBT(run, d, r, id, "", now)
}

// judgePBT judges the script of a PBT node. A strong script ends the node. A weak one goes back to the agent, up to
// the limit of the loops file, and then it ends the node with a mark for the user. A counterexample that Bend
// confirms is a case for the user.
func judgePBT(run *store.Run, d *Deps, r *store.Round, id, text string) error {
	node := r.Node(id)
	law := node.Law
	hashes, err := readLawsHashes(*run, r.N)
	if err != nil {
		return err
	}
	now, err := pbtNow(*run, law)
	if err != nil {
		return failTry(run, d, r, id, "cannot hash the files: "+err.Error())
	}
	if at := hashes[law]; now.Model != at.Model || now.Laws != at.Laws {
		return failTry(run, d, r, id, "MODEL.bend or LAWS.bend changed after the laws node: both are fixed")
	}
	checker := pbtChecker(d)
	now.PBTVerdict, err = checker.JudgePBT(run.LawsDir(), law, now.Defs)
	if err != nil {
		return failTry(run, d, r, id, "the program cannot run the test: "+err.Error())
	}
	if now.Result == bendx.PBTCounterexample {
		proved, err := proofHolds(*run, law)
		if err != nil {
			return err
		}
		res := checker.JudgeCounterexample(run.LawsDir(), law, text)
		switch {
		case proved:
			now.Reason = "the law has a proof that holds, so the script tests something else than the law. It fails for " + now.Counterexample
		case res.Kind == "counterexample":
			now.UseCase = res.UseCase
			if err := savePBT(*run, r.N, law, now); err != nil {
				return err
			}
			return keepProofCase(run, d, r, id, law, res.Kind)
		default:
			now.Reason = fmt.Sprintf("the script fails for %s, and cex/ does not confirm it (%s). When the law is right there, correct the script. When it is false there, write the counterexample", now.Counterexample, res.Detail)
		}
		now.Result = bendx.PBTWeak
	}
	if now.Result == bendx.PBTWeak && node.Weak < d.loops().PBT.Repairs {
		node.Weak++
		return sendBackWithHint(run, d, r, id, "the test is weak: "+now.Reason, "")
	}
	return endPBT(run, d, r, id, text, now)
}

// endPBT saves the result of a test and ends its node.
func endPBT(run *store.Run, d *Deps, r *store.Round, id, text string, rec pbtRecord) error {
	node := r.Node(id)
	if err := savePBT(*run, r.N, node.Law, rec); err != nil {
		return err
	}
	if err := completeNode(run, d, r, id, text); err != nil {
		return err
	}
	node.Gap = rec.Result == bendx.PBTWeak
	node.Summary = pbtSummary(rec)
	return nil
}

// savePBT writes the record of a law.
func savePBT(run store.Run, n int, slug string, rec pbtRecord) error {
	rec.Round = n
	return writeJSON(pbtPath(run, slug), rec)
}

// pbtResults returns the random tests of the laws for the proposal. A law with no result for its files as they are now
// is left out: a round from before the PBT nodes has none.
func pbtResults(run store.Run, laws []judge.Law) ([]judge.ProposalPBT, error) {
	approved, err := store.LoadApproved(run)
	if err != nil {
		return nil, err
	}
	var out []judge.ProposalPBT
	for _, l := range laws {
		rec, err := currentPBT(run, l.Slug)
		if err != nil {
			return nil, err
		}
		if rec.Result == "" {
			continue
		}
		accepted, err := weakAccepted(run, l.Slug, rec, approved)
		if err != nil {
			return nil, err
		}
		out = append(out, judge.ProposalPBT{
			Law: l, Result: rec.Result, Reason: rec.Reason, UseCase: rec.UseCase, Runs: rec.Runs, Hits: rec.Hits, Accepted: accepted,
		})
	}
	return out, nil
}

// pbtGapNote returns what the random test of a law says, for the reason of a proof gap. It returns "" with no test.
func pbtGapNote(run store.Run, slug string) (string, error) {
	rec, err := currentPBT(run, slug)
	switch {
	case err != nil || rec.Result == "":
		return "", err
	case rec.Result == bendx.PBTStrong:
		return fmt.Sprintf(" (PBT strong: %d runs)", rec.Runs), nil
	}
	return fmt.Sprintf(" (PBT %s)", rec.Result), nil
}

// buildPBT builds the task of the PBT node of one law.
func buildPBT(run store.Run, d *Deps, r store.Round, node store.Node) (string, error) {
	laws, _, err := lawsList(run)
	if err != nil {
		return "", err
	}
	now, err := pbtNow(run, node.Law)
	if err != nil {
		return "", err
	}
	limits := d.loops().PBT
	return tasks.PBT(tasks.PBTInput{
		Slug:       node.Law,
		LawTitle:   lawTitle(laws, node.Law),
		LawDir:     run.LawDir(node.Law),
		ModelPath:  filepath.Join(run.LawsDir(), "MODEL.bend"),
		SpecPath:   run.SpecPath(),
		OutputPath: run.OutPath(r.N, node.ID),
		Defs:       now.Defs,
		Runs:       limits.Runs,
		MinHits:    limits.MinHits,
		Note:       r.Note,
	}), nil
}

// lawDefsProblem checks the defs that a note names: each one is in the model, and the program can break at least one
// of them. It returns the problem text, or "".
func lawDefsProblem(model string, defs []string) string {
	known := bendx.DefNames(model)
	var missing []string
	for _, name := range defs {
		if !slices.Contains(known, name) {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		return "a Defs line with a def that is not in MODEL.bend: " + strings.Join(missing, ", ")
	}
	if len(bendx.Breakages(model, defs)) == 0 {
		return "a Defs line with no def that decides something: name the def with the condition or the change that keeps the law"
	}
	return ""
}
