package drive

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"forge/internal/gitx"
	"forge/internal/judge"
	"forge/internal/store"
	"forge/internal/tasks"
)

// risksStop is the start of the stop reason of a round whose review found risks that the user did not accept.
const risksStop = "risks of the review wait for you"

// WaitsForRisks reports whether the round is stopped and waits for the decision of the user on the risks of the review.
func WaitsForRisks(r store.Round) bool {
	return r.Status == store.RoundStopped && !r.Closed && strings.HasPrefix(r.StopReason, risksStop)
}

// FindingsPath returns findings.md of round n: the risks of the review, for the user.
func FindingsPath(run store.Run, n int) string {
	return filepath.Join(run.RoundDir(n), "findings.md")
}

// openRisk is one risk of the last review of a round. ID is N1, N2, and so on, in the order of the review.
type openRisk struct {
	ID string `json:"id"`
	judge.ReviewRisk
	// Fix is true when the user wants the risk fixed. Fixed is true when the fix node for it is done.
	Fix   bool `json:"fix,omitempty"`
	Fixed bool `json:"fixed,omitempty"`
}

// risksPath returns the file with the risks of the last review of round n.
func risksPath(run store.Run, n int) string {
	return filepath.Join(run.RoundDir(n), "risks.json")
}

// loadRisks reads the risks of the last review of round n. A round with no such file has none.
func loadRisks(run store.Run, n int) ([]openRisk, error) {
	text, err := readOptional(risksPath(run, n))
	if err != nil || text == "" {
		return nil, err
	}
	var out []openRisk
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		return nil, fmt.Errorf("parse risks.json of round %d: %w", n, err)
	}
	return out, nil
}

// saveRisks writes the risks of a review, in place of the risks of the review before it.
func saveRisks(run store.Run, n int, risks []judge.ReviewRisk) error {
	list := make([]openRisk, 0, len(risks))
	for i, risk := range risks {
		list = append(list, openRisk{ID: fmt.Sprintf("N%d", i+1), ReviewRisk: risk})
	}
	return writeJSON(risksPath(run, n), list)
}

// lastRisks returns the risks of the last review of the round for the task of the next review.
func lastRisks(run store.Run, n int) ([]string, error) {
	risks, err := loadRisks(run, n)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, risk := range risks {
		line := fmt.Sprintf("%s: %s | Question: %d | Steps: %s", risk.Path, risk.What, risk.Question, risk.Steps)
		if risk.Fix {
			line += " (the user wanted this risk fixed)"
		}
		out = append(out, line)
	}
	return out, nil
}

// risksToFix returns the risks that the user wants fixed and that had no fix node yet.
func risksToFix(run store.Run, n int) ([]tasks.RiskFix, error) {
	risks, err := loadRisks(run, n)
	if err != nil {
		return nil, err
	}
	var out []tasks.RiskFix
	for _, risk := range risks {
		if risk.Fix && !risk.Fixed {
			out = append(out, tasks.RiskFix{Path: risk.Path, What: risk.What, Steps: risk.Steps})
		}
	}
	return out, nil
}

// markRisksFixed records that the fix node for the risks is done. The next review looks at each one again.
func markRisksFixed(run store.Run, n int) error {
	risks, err := loadRisks(run, n)
	if err != nil || len(risks) == 0 {
		return err
	}
	for i := range risks {
		risks[i].Fixed = risks[i].Fix
	}
	return writeJSON(risksPath(run, n), risks)
}

// knownRiskProblems returns a problem for each accepted risk of a review that the user did not accept. The user accepts
// a risk with a decision that has the mark (user), or with a line of "## Accepted risks" of the spec. A decision of an
// agent accepts nothing.
func knownRiskProblems(run store.Run, known []judge.KnownRisk) ([]string, error) {
	if len(known) == 0 {
		return nil, nil
	}
	text, err := readOptional(run.SpecPath())
	if err != nil {
		return nil, err
	}
	accepted, decided := map[string]bool{}, map[string]bool{}
	for _, it := range slices.Concat(judge.AcceptedRisks(text), judge.ReviewRisksOf(text)) {
		accepted[it.ID] = true
	}
	for _, it := range judge.ParseSpec(text).Decisions {
		decided[it.ID] = true
		accepted[it.ID] = judge.HasUserMark(it)
	}
	var problems []string
	for _, k := range known {
		switch {
		case accepted[k.ID]:
		case decided[k.ID]:
			problems = append(problems, fmt.Sprintf("## Accepted risks names %s, and that decision has no (user) mark of its own, so the user did not accept the risk: write it under ## Risks with its steps", k.ID))
		default:
			problems = append(problems, fmt.Sprintf("## Accepted risks names %s, and SPEC.md has no such decision and no such accepted risk", k.ID))
		}
	}
	return problems, nil
}

// knownRiskLines returns the risks that the last review of the round found and that the spec accepts, with their place
// in the code.
func knownRiskLines(run store.Run, n int) ([]string, error) {
	text, err := readOptional(run.OutPath(n, "review"))
	if err != nil {
		return nil, err
	}
	_, known, _ := judge.ParseReviewRisks(text)
	var out []string
	for _, k := range known {
		out = append(out, fmt.Sprintf("%s: %s: %s", k.ID, k.Path, k.What))
	}
	return out, nil
}

// acceptedRiskLines returns the risks that the user accepted, from SPEC.md. A spec that cannot be read gives none.
func acceptedRiskLines(run store.Run) []string {
	spec, err := readOptional(run.SpecPath())
	if err != nil {
		return nil
	}
	return judge.AcceptedRiskLines(spec)
}

// stopForRisks writes findings.md and stops the round: the code keeps the spec, and the review found risks that the
// user did not accept. Only the user can accept a risk, or ask for a new rule.
func stopForRisks(run *store.Run, d *Deps, r *store.Round) error {
	risks, err := loadRisks(*run, r.N)
	if err != nil {
		return err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Risks for you, round %d\n\nThe code keeps the rules of the spec. The review found risks that no rule and no accepted risk of the spec covers. Each one needs your decision.\n", r.N)
	ids := make([]string, 0, len(risks))
	for _, risk := range risks {
		ids = append(ids, risk.ID)
		fmt.Fprintf(&b, "\n## %s: %s\n\n- Where: %s\n- Kind: %s\n- Steps: %s\n", risk.ID, risk.What, risk.Path, judge.RiskQuestions[risk.Question], risk.Steps)
	}
	b.WriteString("\n## Your answer\n\nEach risk needs one of the two:\n\n")
	b.WriteString("- Accept: the code stays as it is. The risk goes into SPEC.md and into the pull request text.\n")
	b.WriteString("- Fix: the risk becomes a new rule in SPEC.md. The model and the laws run again, you approve the laws, and then the code changes.\n")
	fmt.Fprintf(&b, "\nRun: forge resume --accept <ids> --fix <ids>, for example forge resume --accept %s\n", strings.Join(ids, ","))
	path := FindingsPath(*run, r.N)
	if err := writeText(path, b.String()); err != nil {
		return err
	}
	return stopRound(run, d, r, fmt.Sprintf("%s: the review found %d risk(s) that you did not accept yet. Read %s. Then run forge resume --accept <ids> --fix <ids>", risksStop, len(risks), path))
}

// DecideRisks takes the decision of the user on each risk of the review. The accepted risks go into SPEC.md. With no
// risk to fix, the round goes on to the commit. Each risk to fix goes into SPEC.md as a follow-up, and the model and the
// laws run again, so that it becomes a rule. note can be empty. It does not start a driver.
func DecideRisks(run store.Run, accept, fix []string, note string) error {
	r, ok, err := store.LatestRound(run)
	if err != nil {
		return err
	}
	if !ok || !WaitsForRisks(r) {
		return fmt.Errorf("the run has no round that waits for a decision on the risks of its review")
	}
	risks, err := loadRisks(run, r.N)
	if err != nil {
		return err
	}
	if err := checkRiskIDs(risks, accept, fix); err != nil {
		return err
	}
	if note != "" && len(fix) == 0 {
		return fmt.Errorf("a note is for the risks to fix, and there is none")
	}
	spec, err := readOptional(run.SpecPath())
	if err != nil {
		return err
	}
	// A resume has no driver Deps. The zero Deps uses the real clock, which is what a log line needs.
	var d Deps
	var accepted []judge.ReviewRisk
	var notes []string
	for i, risk := range risks {
		if slices.Contains(accept, risk.ID) {
			accepted = append(accepted, risk.ReviewRisk)
			continue
		}
		risks[i].Fix = true
		text := fmt.Sprintf("%s: %s Steps: %s", risk.Path, risk.What, risk.Steps)
		notes = append(notes, "- "+text)
		spec = judge.AddFollowupNote(spec, d.now().Format("2006-01-02"), "the user wants this risk of the review fixed: "+text)
	}
	if err := writeText(run.SpecPath(), judge.AcceptReviewRisks(spec, accepted)); err != nil {
		return err
	}
	if err := writeJSON(risksPath(run, r.N), risks); err != nil {
		return err
	}
	r.Status = store.RoundRunning
	r.StopReason = ""
	text := fmt.Sprintf("the user accepted %d risks of the review and wants %d fixed, and the round continues", len(accepted), len(notes))
	if err := store.AppendLog(run, r.N, store.LogLine{Kind: "notice", Text: text}); err != nil {
		return err
	}
	if len(notes) > 0 {
		r.Note = riskNote(notes, note)
		if err := proveAgain(&run, &d, &r); err != nil {
			return err
		}
		return store.SaveRound(run, r)
	}
	same, err := reviewedAsItIs(run, r)
	if err != nil {
		return err
	}
	if same {
		err = finishExecute(&run, &d, &r)
	} else {
		waitForChecks(&r, "")
		err = bump(&run, &d, &r, "review")
	}
	if err != nil {
		return err
	}
	return store.SaveRound(run, r)
}

// checkRiskIDs checks that the user decided each risk, and each one in one way.
func checkRiskIDs(risks []openRisk, accept, fix []string) error {
	known := map[string]bool{}
	for _, risk := range risks {
		known[risk.ID] = true
	}
	seen := map[string]bool{}
	for _, id := range slices.Concat(accept, fix) {
		if !known[id] {
			return fmt.Errorf("the review has no risk %s", id)
		}
		if seen[id] {
			return fmt.Errorf("risk %s is there twice", id)
		}
		seen[id] = true
	}
	var open []string
	for _, risk := range risks {
		if !seen[risk.ID] {
			open = append(open, risk.ID)
		}
	}
	if len(open) > 0 {
		return fmt.Errorf("no decision for %s: name each risk under --accept or under --fix", strings.Join(open, ", "))
	}
	return nil
}

// riskNote is the note for the model node and the laws node: the risks that the user wants fixed, and the words of the
// user.
func riskNote(risks []string, note string) string {
	text := "The review found these risks in the code, and the user wants them fixed. Each risk becomes a new rule.\n" +
		"- The model agent: when the model cannot show a risk, change it so that it can, for example with a step that can fail.\n" +
		"- The laws agent: add a rule to SPEC.md for each risk, with a decision line that has the mark (user) and the reason. The rule says what must be true, not how the code does it. Give each new rule a law or a test line. The code does not keep the new rules yet: a fix node changes it after the laws.\n" +
		"The risks:\n" + strings.Join(risks, "\n")
	if note != "" {
		text += "\nThe words of the user: " + note
	}
	return text
}

// reviewedAsItIs reports whether each repo is as the last review read it. The user can change the code while the round
// is stopped, and then the tests, the checks, and the review must see it.
func reviewedAsItIs(run store.Run, r store.Round) (bool, error) {
	text, err := readOptional(reviewPrintsPath(run, r.N))
	if err != nil {
		return false, err
	}
	prints := map[string]string{}
	if text != "" {
		if err := json.Unmarshal([]byte(text), &prints); err != nil {
			return false, fmt.Errorf("parse review-prints.json of round %d: %w", r.N, err)
		}
	}
	names, err := changedNames(run, r)
	if err != nil {
		return false, err
	}
	for _, name := range names {
		fp, _ := gitx.Fingerprint(repoByName(run, name).Worktree)
		if fp == "" || prints[name] != fp {
			return false, nil
		}
	}
	return len(names) == len(prints), nil
}
