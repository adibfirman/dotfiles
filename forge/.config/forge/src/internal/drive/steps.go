package drive

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"forge/internal/agent"
	"forge/internal/bendx"
	"forge/internal/gitx"
	"forge/internal/hc"
	"forge/internal/judge"
	"forge/internal/rules"
	"forge/internal/store"
	"forge/internal/tasks"
)

// secondMismatchReason starts the stop reason of a round that stopped on a second mismatch.
const secondMismatchReason = "the code and the spec still differ"

// outputOf returns the file that holds the output of a node. A proof node writes its result in its law folder.
func outputOf(run store.Run, n int, node store.Node) string {
	if node.Kind == store.KindProof {
		return filepath.Join(run.LawDir(node.Law), "result.md")
	}
	return run.OutPath(n, node.ID)
}

// checkNode looks at one running agent node. It judges the node when its output is ready.
// Otherwise it starts a failed try when the agent is gone or silent, or it waits.
func checkNode(run *store.Run, d *Deps, r *store.Round, id string) (bool, error) {
	node := r.Node(id)
	out := outputOf(*run, r.N, *node)
	text, err := readOptional(out)
	if err != nil {
		return false, err
	}
	done, reason, hasStatus := judge.Status(text)
	ready := hasStatus
	// A proof result without a STATUS line is ready once the agent stops writing.
	if !ready && node.Kind == store.KindProof && hasVerdict(text) && d.Agent.State(node.Terminal) != hc.Working {
		ready, done = true, true
	}
	if !ready {
		return silentNode(run, d, r, id, out)
	}
	// A laws try may not change a (user) decision of SPEC.md, whether it says done or failed.
	if node.Kind == store.KindLaws {
		problem, err := lawsDecisionProblem(*run, r.N)
		if err != nil {
			return true, err
		}
		if problem != "" {
			return true, stopRound(run, d, r, "the proof needs a change of a decision of the user: "+problem)
		}
		if err := restoreAcceptedRisks(*run, r.N); err != nil {
			return true, err
		}
	}
	if !done {
		if strings.HasPrefix(reason, "needs the user") {
			return true, stopFromResult(run, d, r, id, causeNeedsUser, reason)
		}
		return true, failTry(run, d, r, id, reason)
	}
	return true, judgeDone(run, d, r, id, text)
}

// silentNode handles an agent that has written no output yet. A gone terminal fails the try.
// An idle agent gets one reminder, and fails the try when it stays silent for 2 minutes after it.
func silentNode(run *store.Run, d *Deps, r *store.Round, id, out string) (bool, error) {
	node := r.Node(id)
	state := d.Agent.State(node.Terminal)
	if state == hc.Gone {
		return true, failTry(run, d, r, id, "the terminal closed with no output")
	}
	// An agent at a usage-limit screen goes on by itself after the reset. It gets no reminder and no failed try, and
	// no new agent starts while it waits.
	limitKey := limitPrefix + node.Terminal
	if state == hc.Limited {
		if d.idle == nil {
			d.idle = map[string]time.Time{}
		}
		since, seen := d.idle[limitKey]
		if !seen {
			d.idle[limitKey] = d.now()
			return true, logLine(run, d, r.N, id, "notice", "the agent waits for a usage limit to reset; no new agent starts until it goes on")
		}
		if d.now().Sub(since) < limitWait {
			return false, nil
		}
		// The limit screen stayed longer than a usage limit lasts: the agent is idle, and the reminder applies.
		state = hc.Idle
	} else {
		delete(d.idle, limitKey)
	}
	key := fmt.Sprintf("%s|%d|%s|%d", run.Dir, r.N, id, node.Tries)
	if state != hc.Idle {
		// The agent works: the next idle state starts a new wait.
		delete(d.idle, key)
		return false, nil
	}
	if d.idle == nil {
		d.idle = map[string]time.Time{}
	}
	if !node.Nudged {
		if err := d.Agent.Nudge(node.Terminal, out, node.Kind == store.KindProof); err != nil {
			return false, fmt.Errorf("remind %s: %w", id, err)
		}
		d.idle[key] = d.now()
		node.Nudged = true
		return true, logLine(run, d, r.N, id, "notice", "the idle agent got one reminder")
	}
	// One reminder per try. The wait counts from the reminder, or from the first idle state after the agent worked again.
	since, waiting := d.idle[key]
	if !waiting {
		since = d.now()
		d.idle[key] = since
	}
	if d.now().Sub(since) < nudgeWait {
		return false, nil
	}
	return true, failTry(run, d, r, id, "the agent ended its turn with no output file")
}

// limitPrefix starts the keys of d.idle that mark a terminal at a usage-limit screen.
const limitPrefix = "limit|"

// limitWait is the longest wait at a usage-limit screen. A Claude usage limit resets within 5 hours; a screen that
// stays longer is not a limit that goes on by itself.
const limitWait = 5 * time.Hour

// agentsLimited reports whether a terminal that was at a usage-limit screen still is. A terminal that went on is
// forgotten.
func agentsLimited(d *Deps) bool {
	for key, since := range d.idle {
		term, ok := strings.CutPrefix(key, limitPrefix)
		if !ok || d.now().Sub(since) >= limitWait {
			continue
		}
		if d.Agent.State(term) == hc.Limited {
			return true
		}
		delete(d.idle, key)
	}
	return false
}

// judgeDone runs the check of a node whose STATUS is done. A problem is a failed try.
func judgeDone(run *store.Run, d *Deps, r *store.Round, id, text string) error {
	node := r.Node(id)
	if node.Kind == store.KindProof {
		return judgeProof(run, d, r, id, text)
	}
	if node.Kind == store.KindPBT {
		return judgePBT(run, d, r, id, text)
	}
	if node.Kind == store.KindExplore && judge.WantsAnswers(text) {
		return askUser(run, d, r, id)
	}
	if node.Kind == store.KindExplore && judge.WantsMoreFacts(text) {
		// While the fact nodes of the newest fact round are not all done, the re-run of explore is already planned: do nothing.
		if factRound(*r) > 1 && !factRoundDone(*r) {
			return nil
		}
		return moreFacts(run, d, r, id)
	}
	if node.Kind == store.KindPlan && wantsModelChange(text) {
		return planNeedsModel(run, d, r, id, text)
	}
	problem, err := checkKind(run, d, r, *node, text)
	if err != nil {
		return err
	}
	if problem != "" {
		return failTry(run, d, r, id, problem)
	}
	return completeNode(run, d, r, id, text)
}

// checkKind runs the check of one node kind. It returns the problem text, or "" when the check passes.
func checkKind(run *store.Run, d *Deps, r *store.Round, node store.Node, text string) (string, error) {
	switch node.Kind {
	case store.KindQuestions:
		return checkQuestions(*run)
	case store.KindFact:
		return checkFact(*run, node.ID)
	case store.KindExplore, store.KindSpec:
		return checkExplore(*run, *r)
	case store.KindModel:
		return checkModel(*run, d, *r)
	case store.KindAudit:
		return checkAudit(*run, text)
	case store.KindLaws:
		return checkLaws(*run, d, *r)
	case store.KindPlan:
		return checkPlan(run, d, r)
	case store.KindCode:
		return checkCode(*run, *r, node)
	case store.KindFix:
		if node.ID == conformRepairID {
			return checkConformRepair(*run, node)
		}
	case store.KindReview:
		laws, _, err := lawsList(*run)
		if err != nil {
			return "", err
		}
		slugs := slugsOf(laws)
		rv, problems := judge.ParseReview(text)
		problems = append(problems, judge.CheckLawLines(rv, slugs)...)
		problems = append(problems, judge.SkillProblems(text)...)
		problems = append(problems, lawSiteProblems(*run, rv, slugs)...)
		keep, err := keptByProblems(*run, rv, slugs)
		if err != nil {
			return "", err
		}
		problems = append(problems, keep...)
		_, known, riskProblems := judge.ParseReviewRisks(text)
		problems = append(problems, riskProblems...)
		knownProblems, err := knownRiskProblems(*run, known)
		if err != nil {
			return "", err
		}
		problems = append(problems, knownProblems...)
		return strings.Join(problems, "; "), nil
	case store.KindCommit:
		return checkCommit(*run, *r, node)
	}
	return "", nil
}

// modelMapPath returns the path of the map of the model.
func modelMapPath(run store.Run) string {
	return filepath.Join(run.LawsDir(), "model.md")
}

// modelCopyPath returns the copy of MODEL.bend that the model check saved in the round folder.
func modelCopyPath(run store.Run, n int) string {
	return filepath.Join(run.RoundDir(n), "model-checked.bend")
}

// checkModel checks the model and its map. The program refuses a model with @unsafe or a float, a def or a state
// that the map does not name, a source that does not exist, and a model that Bend rejects. Then it saves a copy of
// the model, so that the laws check can see a change.
func checkModel(run store.Run, d *Deps, r store.Round) (string, error) {
	model, err := readOptional(filepath.Join(run.LawsDir(), "MODEL.bend"))
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(model) == "" {
		return "laws/MODEL.bend is missing", nil
	}
	mapText, err := readOptional(modelMapPath(run))
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(mapText) == "" {
		return "laws/model.md is missing", nil
	}
	spec, err := readOptional(run.SpecPath())
	if err != nil {
		return "", err
	}
	problems := bendx.ModelProblems(model)
	mm, mapProblems := judge.ParseModelMap(mapText)
	problems = append(problems, mapProblems...)
	problems = append(problems, judge.MapCoverProblems(mm, bendx.DefNames(model), bendx.Constructors(model))...)
	problems = append(problems, mapSourceProblems(run, mm, spec)...)
	if len(problems) > 0 {
		return strings.Join(problems, "; "), nil
	}
	if ok, tail := d.Bend.ModelAccepted(run.LawsDir()); !ok {
		return "Bend rejects laws/MODEL.bend: " + tail, nil
	}
	return "", writeText(modelCopyPath(run, r.N), model)
}

// mapSourceProblems checks each source of the map. A file must be in a worktree of a repo of the run, and the line
// must be in the file. A rule id must be a rule of SPEC.md.
func mapSourceProblems(run store.Run, mm judge.ModelMap, spec string) []string {
	rules := map[string]bool{}
	for _, it := range judge.ParseSpec(spec).Rules {
		rules[it.ID] = true
	}
	var problems []string
	lines := append(append(append([]judge.MapLine{}, mm.Defs...), mm.States...), mm.LeftOut...)
	for _, l := range lines {
		kind, file, line := judge.MapSource(l.Source)
		switch kind {
		case "rule":
			if !rules[l.Source] {
				problems = append(problems, fmt.Sprintf("model.md: %s names %s, and SPEC.md has no such rule", l.Name, l.Source))
			}
		case "code":
			path, problem := lawFilePath(run, file)
			if problem != "" {
				problems = append(problems, fmt.Sprintf("model.md: %s names %s, and %s", l.Name, file, problem))
				continue
			}
			data, err := os.ReadFile(path)
			if err != nil {
				problems = append(problems, fmt.Sprintf("model.md: %s names %s:%d, and that file is not there", l.Name, file, line))
				continue
			}
			if n := lineCount(data); line > n {
				problems = append(problems, fmt.Sprintf("model.md: %s names %s:%d, and that file has only %d lines", l.Name, file, line, n))
			}
		}
	}
	return problems
}

// modelChangedByLaws puts the checked model back when a laws try changed MODEL.bend, and returns the problem. Only
// the model node writes the model. A round with no checked copy, from before the model node, is not checked.
func modelChangedByLaws(run store.Run, n int) (string, error) {
	checked, err := readOptional(modelCopyPath(run, n))
	if err != nil || checked == "" {
		return "", err
	}
	path := filepath.Join(run.LawsDir(), "MODEL.bend")
	now, err := readOptional(path)
	if err != nil || now == checked {
		return "", err
	}
	if err := writeText(path, checked); err != nil {
		return "", err
	}
	return "the laws node changed MODEL.bend, and the program put the checked model back: only the model node writes the model", nil
}

// lawSiteProblems checks each file and line of ## Laws in the code. The file must be in a worktree of a
// repo of the run, the line must be in the file, and the path must not leave the worktree.
func lawSiteProblems(run store.Run, rv judge.Review, slugs []string) []string {
	var problems []string
	for _, slug := range slugs {
		site, ok := rv.Laws[slug]
		if !ok || site.None {
			continue
		}
		path, problem := lawFilePath(run, site.File)
		if problem != "" {
			problems = append(problems, fmt.Sprintf("laws in the code: %s names %s, and %s", slug, site.File, problem))
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			problems = append(problems, fmt.Sprintf("laws in the code: %s names %s:%d, and that file is not there", slug, site.File, site.Line))
			continue
		}
		if n := lineCount(data); site.Line > n {
			problems = append(problems, fmt.Sprintf("laws in the code: %s names %s:%d, and that file has only %d lines", slug, site.File, site.Line, n))
		}
	}
	return problems
}

// keptByProblems checks each decision id that a law line names with "kept by". Each id must be a decision
// line of SPEC.md. The program does not check that the decision really keeps the law.
func keptByProblems(run store.Run, rv judge.Review, slugs []string) ([]string, error) {
	spec, err := readOptional(run.SpecPath())
	if err != nil {
		return nil, err
	}
	decisions := map[string]bool{}
	for _, d := range judge.ParseSpec(spec).Decisions {
		decisions[d.ID] = true
	}
	var problems []string
	for _, slug := range slugs {
		for _, id := range rv.Laws[slug].KeptBy {
			if !decisions[id] {
				problems = append(problems, fmt.Sprintf("laws in the code: %s names %s, and SPEC.md has no such decision", slug, id))
			}
		}
	}
	return problems, nil
}

// lawRoot is a worktree that a law file can be in: a repo of the run. A run with no repo list has one root,
// its own worktree, with an empty name.
type lawRoot struct {
	name     string
	worktree string
}

// lawRoots returns the worktrees of the run.
func lawRoots(run store.Run) []lawRoot {
	if len(run.Repos) == 0 {
		return []lawRoot{{worktree: run.Worktree}}
	}
	var out []lawRoot
	for _, rp := range run.Repos {
		out = append(out, lawRoot{name: rp.Name, worktree: rp.Worktree})
	}
	return out
}

// lawFilePath returns the path of the file of a law line, and a problem text when the path is not allowed.
// The roots are the worktrees of the repos of the run. A path with .. is never allowed.
// With one root, the path is from its worktree. When the file is not there and the path starts with the
// repo name and a slash, the path without that prefix is tried too.
// With more than one root, the path starts with the name of a repo of the run. When it does not, the file
// is accepted only when exactly one repo has that relative file.
func lawFilePath(run store.Run, file string) (string, string) {
	roots := lawRoots(run)
	if filepath.IsAbs(file) {
		for _, root := range roots {
			if within(root.worktree, file) {
				return checkedLawPath(root, file)
			}
		}
		return "", "that path leaves the worktree"
	}
	clean := filepath.Clean(file)
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", "that path leaves the worktree"
	}
	first, rest, hasRest := strings.Cut(clean, string(filepath.Separator))
	if len(roots) == 1 {
		root := roots[0]
		if isLawFile(filepath.Join(root.worktree, clean)) || root.name == "" || !hasRest || first != root.name {
			return checkedLawPath(root, clean)
		}
		return checkedLawPath(root, rest)
	}
	for _, root := range roots {
		if root.name != "" && root.name == first && hasRest {
			return checkedLawPath(root, rest)
		}
	}
	var found []lawRoot
	for _, root := range roots {
		if isLawFile(filepath.Join(root.worktree, clean)) {
			found = append(found, root)
		}
	}
	if len(found) == 1 {
		return checkedLawPath(found[0], clean)
	}
	return "", "the path does not start with the name of a repo of the run"
}

// checkedLawPath returns the real path of rel under the root, with its symbolic links resolved. A path that
// leads outside the worktree is a problem. A file that is not there is returned as it is, so the caller reports it.
func checkedLawPath(root lawRoot, rel string) (string, string) {
	full := rel
	if !filepath.IsAbs(rel) {
		full = filepath.Join(root.worktree, rel)
	}
	resolved, err := filepath.EvalSymlinks(full)
	if err != nil {
		return full, ""
	}
	wt, err := filepath.EvalSymlinks(root.worktree)
	if err != nil {
		return "", "the worktree cannot be read"
	}
	if !within(wt, resolved) {
		return "", "that path leaves the worktree"
	}
	return resolved, ""
}

// isLawFile reports whether the path is a file, not a folder.
func isLawFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// within reports whether the path p is the root or a path under it.
func within(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// lineCount returns the number of lines of a file. A last line without a line break counts as a line.
func lineCount(data []byte) int {
	n := strings.Count(string(data), "\n")
	if len(data) > 0 && data[len(data)-1] != '\n' {
		n++
	}
	return n
}

// checkExplore compares the new spec with the spec from the start of the node, and gives each fact its label. A fact
// with a source that the program cannot read or find refuses the spec.
func checkExplore(run store.Run, r store.Round) (string, error) {
	if !exists(run.SpecPath()) {
		return "the spec file is missing: " + run.SpecPath(), nil
	}
	spec, err := readOptional(run.SpecPath())
	if err != nil {
		return "", err
	}
	before, err := readOptional(specBeforePath(run, r.N))
	if err != nil {
		return "", err
	}
	problems := judge.CheckSpec(before, spec)
	labels, bad, err := labelFacts(run, spec)
	if err != nil {
		return "", err
	}
	if len(bad) > 0 {
		problems = append(problems, factProblemText(bad))
	}
	if len(problems) > 0 {
		return strings.Join(problems, "; "), nil
	}
	if err := keepAcceptedRisks(run, before, labels); err != nil {
		return "", err
	}
	return "", saveFactLabels(run, labels)
}

// checkLaws checks the laws file, the Bend files, and the laws that must stay. It saves the hashes of the laws.
func checkLaws(run store.Run, d *Deps, r store.Round) (string, error) {
	if !exists(lawsMdPath(run)) {
		return "laws/laws.md is missing", nil
	}
	if problem, err := modelChangedByLaws(run, r.N); err != nil || problem != "" {
		return problem, err
	}
	laws, tests, problems, err := lawsAndTests(run)
	if err != nil {
		return "", err
	}
	if len(problems) > 0 {
		return strings.Join(problems, "; "), nil
	}
	slugs := slugsOf(laws)
	before, err := readLawsBefore(run, r.N)
	if err != nil {
		return "", err
	}
	limits, known, err := readLawsRecord(run, r.N)
	if err != nil {
		return "", err
	}
	if !known {
		// A round with no record cannot be checked against its earlier laws. A missing record never fails a try.
		if err := logLine(&run, d, r.N, "laws", "notice", "the rules of a deleted law are not checked: this round has no record of the laws before this run"); err != nil {
			return "", err
		}
	}
	proved, err := store.LoadProved(run)
	if err != nil {
		return "", err
	}
	issues, err := factPlaceProblems(run, laws, tests)
	if err != nil {
		return "", err
	}
	for _, s := range before {
		if contains(slugs, s) {
			continue
		}
		// An unproved law may leave the list when all its rules are now test lines. With no record, it may leave.
		_, isProved := proved[s]
		if !isProved && (!known || rulesMoved(limits.Rules[s], tests)) {
			continue
		}
		issues = append(issues, "law "+s+" was deleted")
	}
	for _, s := range sortedKeys(proved) {
		if !contains(slugs, s) {
			issues = append(issues, "law "+s+" was proved and is now deleted")
		}
	}
	for _, l := range laws {
		if l.Class != "" {
			continue
		}
		// Existing laws from earlier rounds (in lawsBefore or proved.json) keep working without a 4th-field class tag.
		if _, isProved := proved[l.Slug]; isProved || contains(before, l.Slug) {
			continue
		}
		issues = append(issues, "law "+l.Slug+" has no class tag: add SEC, RACE, SYNC, STATE, or USER as the 4th field")
	}
	for _, p := range d.Bend.CheckLaws(run.LawsDir(), slugs) {
		issues = append(issues, p.Slug+": "+p.Text)
	}
	notes, err := lawNoteProblems(run, slugs)
	if err != nil {
		return "", err
	}
	issues = append(issues, notes...)
	if len(issues) > 0 {
		return strings.Join(issues, "; "), nil
	}
	if err := dropUnusedDefs(run, d, r, slugs); err != nil {
		return "", err
	}
	hashes := map[string]bendx.Hash{}
	for _, slug := range slugs {
		h, err := bendx.Hashes(run.LawsDir(), slug)
		if err != nil {
			return "cannot hash the laws: " + err.Error(), nil
		}
		hashes[slug] = h
	}
	return "", writeJSON(lawsHashesPath(run, r.N), hashes)
}

// checkPlan checks the plan. A repo that is new to the run gets its worktree and its branch.
func checkPlan(run *store.Run, d *Deps, r *store.Round) (string, error) {
	if !exists(run.PlanPath(r.N)) {
		return "the plan file is missing: " + run.PlanPath(r.N), nil
	}
	text, err := readOptional(run.PlanPath(r.N))
	if err != nil {
		return "", err
	}
	plan, problems := judge.ParsePlan(text)
	if len(problems) > 0 {
		return strings.Join(problems, "; "), nil
	}
	if problems := judge.PlanOrderProblems(plan); len(problems) > 0 {
		return strings.Join(problems, "; "), nil
	}
	// Each conformance table needs its line in the plan, and a task that writes its test.
	idx, err := readTableIndex(*run)
	if err != nil {
		return "", err
	}
	if problems := conformProblems(plan, idx); len(problems) > 0 {
		return strings.Join(problems, "; "), nil
	}
	// A follow-up with targets changes only those repos.
	problem, err := targetProblem(*run, *r, plan)
	if err != nil || problem != "" {
		return problem, err
	}
	var folders []string
	if run.Mode == "workspace" {
		folders = gitx.WorkspaceRepos(run.Main)
	}
	var fresh []string
	for _, t := range plan.Tasks {
		if repoByName(*run, t.Repo) != nil || contains(fresh, t.Repo) {
			continue
		}
		if run.Mode == "workspace" && contains(folders, t.Repo) {
			fresh = append(fresh, t.Repo)
			continue
		}
		return fmt.Sprintf("task %s names repo %s, which is not in the run", t.ID, t.Repo), nil
	}
	for _, name := range fresh {
		problem, err := addRepo(run, d, r, name)
		if err != nil {
			return "", err
		}
		if problem != "" {
			return problem, nil
		}
	}
	// Git must ignore each conformance test, so that no commit of a repo gets a forge file. The check runs here,
	// when each repo of the plan has its worktree.
	hidden, err := ignoreProblems(*run, plan)
	if err != nil {
		return "", err
	}
	return strings.Join(hidden, "; "), nil
}

// targetProblem checks a plan against the targets of the follow-up of its round. The user named the repos that the
// follow-up may change, so a task in another repo is a problem. A task that the last plan had, with the same text
// and with a done code node, is not new work, so it can name any repo. A round with no target has no limit.
func targetProblem(run store.Run, r store.Round, plan judge.Plan) (string, error) {
	if r.Followup == nil || len(r.Followup.Targets) == 0 {
		return "", nil
	}
	targets := r.Followup.Targets
	done, _, err := doneTasks(run, r.N)
	if err != nil {
		return "", err
	}
	for _, t := range plan.Tasks {
		if contains(targets, t.Repo) {
			continue
		}
		if body, ok := done[t.ID]; ok && body == strings.TrimSpace(t.Body) {
			continue
		}
		return fmt.Sprintf("task %s changes repo %s, which is not a target of the follow-up (targets: %s). Only a task that did not change since the last plan can name another repo", t.ID, t.Repo, strings.Join(targets, ", ")), nil
	}
	return "", nil
}

// checkCode checks the result of a code node: each conformance file that its task names must be in the worktree,
// at the path of the plan: each test, and each helper. A file at another path has no copy in the run folder, and the
// program cannot guard it.
func checkCode(run store.Run, r store.Round, node store.Node) (string, error) {
	if node.Task == "" || node.ID == "code-followup" {
		return "", nil
	}
	task, err := findTask(run, r.N, node.Task)
	if err != nil {
		return "", err
	}
	missing, err := missingConformTests(run, r.N, task)
	if err != nil {
		return "", err
	}
	if len(missing) > 0 {
		return "a conformance file is missing at the path of the plan: " + strings.Join(missing, ", "), nil
	}
	return "", nil
}

// addRepo makes the worktree of a new repo of the run and records its base commit in the round.
// A git error comes back as the problem text, so the plan is a failed try. The bool error is for files.
func addRepo(run *store.Run, d *Deps, r *store.Round, name string) (string, error) {
	path := filepath.Join(run.Main, name)
	base := gitx.DefaultBase(path)
	if base == "" {
		return "cannot tell the base branch of repo " + name, nil
	}
	wt := filepath.Join(run.Main, "worktrees", run.ID, name)
	// A branch that already has a worktree keeps it, so forge did not make that worktree.
	_, already := gitx.WorktreeOf(path, run.Branch)
	if err := gitx.AddRepoWorktree(path, wt, run.Branch, base, d.Fetch); err != nil {
		return err.Error(), nil
	}
	head, err := gitx.Head(wt)
	if err != nil {
		return err.Error(), nil
	}
	run.Repos = append(run.Repos, store.Repo{
		Name: name, Path: path, Worktree: wt, Branch: run.Branch, Base: base, BaseCommit: head, OwnWorktree: !already,
	})
	if r.BaseCommits == nil {
		r.BaseCommits = map[string]string{}
	}
	r.BaseCommits[name] = head
	if err := store.SaveRun(*run); err != nil {
		return "", err
	}
	return "", logLine(run, d, r.N, "", "notice", "added repo "+name+" on branch "+run.Branch)
}

// checkCommit checks the result of a commit node: no file may be left in the worktree after it.
// A clean worktree with the HEAD of the node start has nothing left to commit, for example after a commit hook
// formatted the files back to HEAD. That is not a failure: the node is done with no commit.
func checkCommit(run store.Run, r store.Round, node store.Node) (string, error) {
	rp := repoByName(run, node.Repo)
	if rp == nil {
		return "", fmt.Errorf("the commit names repo %s, which is not in the run", node.Repo)
	}
	left, err := gitx.Dirty(rp.Worktree)
	if err != nil {
		return "", err
	}
	if len(left) > 0 {
		return "files are left after the commit: " + strings.Join(left, ", "), nil
	}
	return "", nil
}

// commitStartFilesPath is the file that lists the changed files of the repo when the commit node started.
func commitStartFilesPath(run store.Run, n int, id string) string {
	return filepath.Join(run.RoundDir(n), id+".files")
}

// madeNoCommit reports whether a commit node ends with no commit: the worktree is clean and HEAD is the HEAD
// of the node start.
func madeNoCommit(run store.Run, r store.Round, node store.Node) (bool, error) {
	rp := repoByName(run, node.Repo)
	if rp == nil {
		return false, fmt.Errorf("commit node %s names repo %s, which is not in the run", node.ID, node.Repo)
	}
	left, err := gitx.Dirty(rp.Worktree)
	if err != nil || len(left) > 0 {
		return false, err
	}
	start, err := commitStartHead(run, r, node)
	if err != nil {
		return false, err
	}
	head, err := gitx.Head(rp.Worktree)
	if err != nil {
		return false, err
	}
	return head == start, nil
}

// noCommitText is the log text of a commit node that ends with no commit. It names the files that were changed
// when the node started, so a hook that took a change back leaves a trace.
func noCommitText(run store.Run, n int, id string) (string, error) {
	text, err := readOptional(commitStartFilesPath(run, n, id))
	if err != nil {
		return "", err
	}
	files := splitLines(text)
	if len(files) == 0 {
		return "nothing to commit: the worktree equals HEAD", nil
	}
	return "nothing to commit: the worktree equals HEAD. Changed at the start of the node: " + strings.Join(files, ", "), nil
}

// commitStartHeadPath is the file that holds the HEAD of a commit node when the node started.
func commitStartHeadPath(run store.Run, n int, id string) string {
	return filepath.Join(run.RoundDir(n), id+".head")
}

// commitStartHead returns the HEAD that the repo had when the commit node started.
// A round that started before this check has no file: then the base commit of the round is used.
func commitStartHead(run store.Run, r store.Round, node store.Node) (string, error) {
	p := commitStartHeadPath(run, r.N, node.ID)
	if !exists(p) {
		return r.BaseCommits[node.Repo], nil
	}
	text, err := readOptional(p)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(text), nil
}

// commitAfterHeadPath is the file that holds the HEAD of a commit node after the node is done.
func commitAfterHeadPath(run store.Run, n int, id string) string {
	return filepath.Join(run.RoundDir(n), id+".head-after")
}

// recordHeadAfter saves the HEAD of the repo of a commit node, now that the node is done.
func recordHeadAfter(run store.Run, r store.Round, node store.Node) error {
	rp := repoByName(run, node.Repo)
	if rp == nil {
		return fmt.Errorf("commit node %s names repo %s, which is not in the run", node.ID, node.Repo)
	}
	head, err := gitx.Head(rp.Worktree)
	if err != nil {
		return err
	}
	return writeText(commitAfterHeadPath(run, r.N, node.ID), head+"\n")
}

// judgeProof turns the result of a proof into proved, a case for the user, or a failed try.
func judgeProof(run *store.Run, d *Deps, r *store.Round, id, text string) error {
	node := r.Node(id)
	law := node.Law
	hashes, err := readLawsHashes(*run, r.N)
	if err != nil {
		return err
	}
	atLaws, ok := hashes[law]
	if !ok {
		return failTry(run, d, r, id, "the laws node has no hashes for law "+law)
	}
	res := d.Bend.JudgeProof(run.LawsDir(), law, atLaws)
	switch res.Kind {
	case "proved":
		h, err := bendx.Hashes(run.LawsDir(), law)
		if err != nil {
			return failTry(run, d, r, id, "cannot hash the proof files: "+err.Error())
		}
		proved, err := store.LoadProved(*run)
		if err != nil {
			return err
		}
		proved[law] = store.Proved{Model: h.Model, Laws: h.Laws, Proof: h.Proof, Round: r.N}
		if err := store.SaveProved(*run, proved); err != nil {
			return err
		}
		return completeNode(run, d, r, id, text)
	case "counterexample", "untestable":
		return keepProofCase(run, d, r, id, law, res.Kind)
	case "unverified":
		return unverifiedTry(run, d, r, id, res.Detail, text)
	}
	return failTry(run, d, r, id, res.Detail)
}

// keepProofCase closes a proof that found a counterexample or an untestable law, or a random test that found a
// counterexample, and keeps the law as an open fix case of the laws node. The node stops, and nothing runs again by
// itself: the user chooses the fix. This is not a failed try. The other nodes go on.
func keepProofCase(run *store.Run, d *Deps, r *store.Round, proofID, slug, kind string) error {
	proof := r.Node(proofID)
	proof.Returns++
	if err := d.Agent.Close(*run, r.N, proofID, proof.Tries+1, proof.Terminal); err != nil {
		return fmt.Errorf("close %s: %w", proofID, err)
	}
	proof.Terminal = ""
	proof.Status = store.NodeStopped
	if err := logLine(run, d, r.N, proofID, "notice", fmt.Sprintf("law %s is %s: the case waits for the user", slug, kind)); err != nil {
		return err
	}
	laws := r.Node("laws")
	if laws == nil {
		return fmt.Errorf("law %s has a case, but the round has no laws node", slug)
	}
	laws.Fixes = addFixCase(openFixes(*laws), slug)
	laws.Law = ""
	return nil
}

// dropFixCase removes a law from the open fix cases of the laws node. A proof that starts again has no open case.
func dropFixCase(r *store.Round, slug string) {
	laws := r.Node("laws")
	if laws == nil || !contains(openFixes(*laws), slug) {
		return
	}
	var left []string
	for _, s := range openFixes(*laws) {
		if s != slug {
			left = append(left, s)
		}
	}
	laws.Fixes = left
	laws.Law = ""
}

// queueModelAndLaws makes the model node, the audit node, and the laws node run again, in that order. Only the model node writes
// MODEL.bend, so each new laws run starts from a model that the model node made from the same input.
// A node that already waits is left as it is. A round from before the model node gets its model node here.
func queueModelAndLaws(run *store.Run, d *Deps, r *store.Round) error {
	if model := r.Node("model"); model == nil {
		r.Upsert(newNode("model", store.StepProve, store.KindModel, nil))
	} else if model.Status == store.NodeDone {
		if err := bump(run, d, r, "model"); err != nil {
			return err
		}
	}
	// The audit node runs again after the model node. It starts no agent when the model did not change.
	if audit := r.Node("audit"); audit == nil {
		r.Upsert(newNode("audit", store.StepProve, store.KindAudit, []string{"model"}))
	} else if audit.Status == store.NodeDone {
		if err := bump(run, d, r, "audit"); err != nil {
			return err
		}
	}
	laws := r.Node("laws")
	if laws == nil {
		r.Upsert(newNode("laws", store.StepProve, store.KindLaws, []string{"audit"}))
		return nil
	}
	addDep(laws, "model")
	addDep(laws, "audit")
	if laws.Status == store.NodeWaiting {
		return nil
	}
	return bump(run, d, r, "laws")
}

// unverifiedTry handles a proof that Bend could not verify. A result below the limit of the loops file runs the
// proof again, with the reason and the Blocked text in the task, and no coordinator call. The result that reaches
// the limit makes the law a proof gap, with the result of its random test. Neither is a failed try.
func unverifiedTry(run *store.Run, d *Deps, r *store.Round, id, detail, text string) error {
	node := r.Node(id)
	blocked, _ := judge.Section(text, "Blocked")
	earlier := node.Unverified
	// A node from an old round.json has no count. Its last failed try was this result when LastError has the text.
	if earlier == 0 && node.LastError == bendx.UnverifiedDetail {
		earlier = 1
	}
	node.Unverified = earlier + 1
	if node.Unverified < d.loops().Proof.UnverifiedTries {
		return sendBackWithHint(run, d, r, id, detail, strings.TrimSpace(blocked))
	}
	gapReason := firstLine(strings.TrimSpace(blocked))
	if gapReason == "" {
		gapReason = "the agent gave no reason"
	}
	test, err := pbtGapNote(*run, node.Law)
	if err != nil {
		return err
	}
	return makeProofGap(run, d, r, id, gapReason+test)
}

// makeProofGap ends a proof node with no proof and no counterexample. The node is done, and nothing goes to
// proved.json. The node keeps the Blocked text as its summary, one line.
func makeProofGap(run *store.Run, d *Deps, r *store.Round, id, blocked string) error {
	node := r.Node(id)
	if err := d.Agent.Close(*run, r.N, id, node.Tries+1, node.Terminal); err != nil {
		return fmt.Errorf("close %s: %w", id, err)
	}
	node.Terminal = ""
	node.Gap = true
	node.Status = store.NodeDone
	reason := firstLine(strings.TrimSpace(blocked))
	if reason == "" {
		reason = "the agent gave no reason"
	}
	node.Summary = "proof gap: " + reason
	node.Ended = d.stamp()
	node.Hint = ""
	node.LastError = ""
	if err := clearOverride(*run, r.N, id); err != nil {
		return err
	}
	if err := recordProofGap(*run, r.N, node.Law, reason); err != nil {
		return err
	}
	return logLine(run, d, r.N, id, "notice", fmt.Sprintf("law %s is a proof gap: no proof and no counterexample after %d tries", node.Law, node.Tries+1))
}

// recordProofGap saves a proof gap in gaps.json, with the hashes of the model and of the law as they are now. A law
// whose files cannot be hashed gets no record, so the next round tries its proof again.
func recordProofGap(run store.Run, n int, slug, reason string) error {
	now, err := bendx.Hashes(run.LawsDir(), slug)
	if err != nil {
		return nil
	}
	gaps, err := store.LoadGaps(run)
	if err != nil {
		return err
	}
	gaps[slug] = store.ProofGap{Model: now.Model, Laws: now.Laws, Reason: reason, Round: n}
	return store.SaveGaps(run, gaps)
}

// keptProofGap returns the record of a law that an earlier round left as a proof gap, when the model and the law
// are the same as then. Such a law gets no new proof try: the same agent on the same files gives the same result.
func keptProofGap(run store.Run, gaps map[string]store.ProofGap, slug string) (store.ProofGap, bool) {
	gap, ok := gaps[slug]
	if !ok {
		return store.ProofGap{}, false
	}
	now, err := bendx.Hashes(run.LawsDir(), slug)
	if err != nil || now.Model != gap.Model || now.Laws != gap.Laws {
		return store.ProofGap{}, false
	}
	return gap, true
}

// proofGapIsOld reports whether the model or the law of a proof gap changed after the record of the gap. A gap with
// no record, or a law whose files cannot be hashed, is not old: nothing shows that a new try would differ.
func proofGapIsOld(run store.Run, gaps map[string]store.ProofGap, slug string) bool {
	gap, ok := gaps[slug]
	if !ok {
		return false
	}
	now, err := bendx.Hashes(run.LawsDir(), slug)
	return err == nil && (now.Model != gap.Model || now.Laws != gap.Laws)
}

// reopenProofGap sends the proof of a gap back to the queue, because its model or its law changed. The proof starts
// a new count of its UNVERIFIED results.
func reopenProofGap(run *store.Run, d *Deps, r *store.Round, id string) error {
	node := r.Node(id)
	node.Gap = false
	node.Unverified = 0
	node.Summary = ""
	if err := logLine(run, d, r.N, id, "notice", fmt.Sprintf("law %s is no proof gap any more: the model or the law changed", node.Law)); err != nil {
		return err
	}
	return bump(run, d, r, id)
}

// cutOverTimeProof closes a running proof whose try has run for the time limit of the loops file. Its law becomes a
// proof gap at once.
// This is not a failed try and no coordinator call is made. A proof whose result is already complete is not cut:
// it returns false, and the normal check judges it. It returns true when the proof was cut.
func cutOverTimeProof(run *store.Run, d *Deps, r *store.Round, id string) (bool, error) {
	node := r.Node(id)
	if node.Kind != store.KindProof || node.Status != store.NodeRunning {
		return false, nil
	}
	minutes := d.loops().Proof.TimeLimitMinutes
	started, err := time.Parse(time.RFC3339, node.Started)
	if err != nil || d.now().Sub(started) < time.Duration(minutes)*time.Minute {
		return false, nil
	}
	text, err := readOptional(outputOf(*run, r.N, *node))
	if err != nil {
		return false, err
	}
	_, _, hasStatus := judge.Status(text)
	if hasStatus || (hasVerdict(text) && d.Agent.State(node.Terminal) != hc.Working) {
		return false, nil
	}
	if err := logLine(run, d, r.N, id, "notice", fmt.Sprintf("time limit: no result after %d minutes", minutes)); err != nil {
		return false, err
	}
	return true, makeProofGap(run, d, r, id, fmt.Sprintf("time limit, no result after %d minutes", minutes))
}

// openFixes returns the open fix cases of a laws node. A node written before Fixes existed has one case in Law.
func openFixes(n store.Node) []string {
	out := append([]string{}, n.Fixes...)
	if n.Law != "" && !contains(out, n.Law) {
		out = append([]string{n.Law}, out...)
	}
	return out
}

// addFixCase adds a slug to the open fix cases, once. The order of the list is the order the cases came.
func addFixCase(cases []string, slug string) []string {
	if contains(cases, slug) {
		return cases
	}
	return append(cases, slug)
}

// completeNode marks an agent node done, closes its terminal, and runs the step that follows it.
func completeNode(run *store.Run, d *Deps, r *store.Round, id, text string) error {
	node := r.Node(id)
	if err := d.Agent.Close(*run, r.N, id, node.Tries+1, node.Terminal); err != nil {
		return fmt.Errorf("close %s: %w", id, err)
	}
	node.Terminal = ""
	node.Status = store.NodeDone
	node.Summary = judge.Summary(text)
	node.Ended = d.stamp()
	// The change text and the failure context belong to the tries of one failure. A done node keeps neither.
	node.Hint = ""
	node.LastError = ""
	if err := clearOverride(*run, r.N, id); err != nil {
		return err
	}
	if node.Kind == store.KindCommit {
		if err := recordHeadAfter(*run, *r, *node); err != nil {
			return err
		}
		nothing, err := madeNoCommit(*run, *r, *node)
		if err != nil {
			return err
		}
		if nothing {
			note, err := noCommitText(*run, r.N, id)
			if err != nil {
				return err
			}
			node.Summary = "nothing to commit"
			if err := logLine(run, d, r.N, id, "notice", note); err != nil {
				return err
			}
		}
	}
	if err := logLine(run, d, r.N, id, "done", node.Title); err != nil {
		return err
	}
	return afterDone(run, d, r, id, text)
}

// afterDone runs the step that follows a node that finished. Audit, laws, and review have such steps.
func afterDone(run *store.Run, d *Deps, r *store.Round, id, text string) error {
	node := r.Node(id)
	switch node.Kind {
	case store.KindLaws:
		// Each laws run ends with a compare of the laws and the approval of the user.
		r.ApprovalDue = true
		// The laws run has handled every open fix case, so the list is cleared.
		node.Law = ""
		node.Fixes = nil
		if err := queuePBT(run, d, r); err != nil {
			return err
		}
		// The new nodes can move the node list.
		node = r.Node(id)
		// A risk that the user wants fixed always needs a change of the code, also when the laws agent does not say it.
		fixes, err := risksToFix(*run, r.N)
		if err != nil {
			return err
		}
		if len(fixes) > 0 || strings.EqualFold(lastValue(text, "CODE"), "wrong") {
			return codeWrong(run, d, r)
		}
	case store.KindAudit:
		return afterAudit(run, d, r, id, text)
	case store.KindCode:
		// A code node may write a conformance test. The program keeps a copy of it in the run folder.
		return keepConformTests(*run, r.N)
	case store.KindReview:
		return afterReview(run, d, r, text)
	case store.KindFix:
		// The run folder keeps a copy of each conformance test that a fix wrote, also when the round stops below.
		// A fix for failing tests or failing checks may not change a conformance test, so no new copy is kept after it.
		if node.ID != "fix-tests" && node.ID != "fix-checks" {
			if err := keepConformTests(*run, r.N); err != nil {
				return err
			}
		}
		// A fix for failing tests that names only wrong conformance tests gets a repair of those tests in this round.
		if node.ID == "fix-tests" {
			if repair, err := repairConformTests(run, d, r, text); repair || err != nil {
				return err
			}
		}
		// A finding that only the user can decide stops the round at once, with decisions.md.
		if stopped, err := stopForDecisions(run, d, r, id, text); stopped || err != nil {
			return err
		}
		if !isTestsLoopFix(node.ID) {
			if err := recordFixDone(*run, *r); err != nil {
				return err
			}
		}
		if node.ID == "fix-code" {
			if err := markRisksFixed(*run, r.N); err != nil {
				return err
			}
		}
		// A review fix that changed no file gives the same tests and the same review. The coordinator decides at once.
		if node.ID == "fix-review" {
			st, err := loadFixLoop(*run, r.N)
			if err != nil {
				return err
			}
			if st.Fix == "fix-review" && st.Before != "" && st.Before == st.After {
				changes, notes, err := fixSections(*run, *r, "fix-review")
				if err != nil {
					return err
				}
				must := ""
				if review, err := readOptional(run.OutPath(r.N, "review")); err == nil {
					rv, _ := judge.ParseReview(review)
					if items := mustFixItems(rv.MustFix); len(items) > 0 {
						must = items[0]
					}
				}
				return askFixLoop(run, d, r, "fix-review", fmt.Sprintf("(a) the fix node fix-review changed nothing, so the tests and the review would give the same result. Must fix: %s. Fix node Changes: %s. Fix node Notes: %s", orNone(must), changes, notes))
			}
		}
		return nil
	}
	return nil
}

// codeWrong starts a fix when the laws agent says the code is wrong, or when the user wants a risk of the review fixed.
// Then the tests, the checks, and the review run again.
func codeWrong(run *store.Run, d *Deps, r *store.Round) error {
	if r.Node("tests") == nil || r.Node("review") == nil {
		return nil
	}
	if fix := r.Node("fix-code"); fix != nil && fix.Status == store.NodeWaiting {
		return nil
	}
	if err := addFix(run, d, r, "fix-code", "review", ""); err != nil {
		return err
	}
	return requeueChecks(run, d, r, "fix-code")
}

// fixLoopReason starts the stop reason of a round that stopped because the review asks for the same fix again.
const fixLoopReason = "the review asks for the same fix again"

// fixLoop is the state of the review loop of one round. Fix is the id of the fix node that ran last. Before and
// After are the fingerprints of the worktrees when that node started and when it was done. LastMust holds the keys
// of the must fixes of the last review. The file is fix-loop.json in the round folder. A round without it has none.
type fixLoop struct {
	Fix      string   `json:"fix,omitempty"`
	Before   string   `json:"before,omitempty"`
	After    string   `json:"after,omitempty"`
	LastMust []string `json:"lastMust,omitempty"`
}

// fixLoopPath returns the file of the review loop state of round n.
func fixLoopPath(run store.Run, n int) string {
	return filepath.Join(run.RoundDir(n), "fix-loop.json")
}

// loadFixLoop reads the review loop state of round n. A missing file gives an empty state.
func loadFixLoop(run store.Run, n int) (fixLoop, error) {
	var st fixLoop
	text, err := readOptional(fixLoopPath(run, n))
	if err != nil {
		return st, err
	}
	if strings.TrimSpace(text) == "" {
		return st, nil
	}
	if err := json.Unmarshal([]byte(text), &st); err != nil {
		return st, fmt.Errorf("read fix-loop.json: %w", err)
	}
	return st, nil
}

// roundFingerprint hashes the uncommitted state of every repo of the run, in repo order.
func roundFingerprint(run store.Run) (string, error) {
	h := sha256.New()
	for _, root := range lawRoots(run) {
		fp, err := gitx.Fingerprint(root.worktree)
		if err != nil {
			return "", fmt.Errorf("fingerprint of %s: %w", root.worktree, err)
		}
		fmt.Fprintf(h, "%s %s\n", root.name, fp)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// fixFingerprint is the fingerprint of the worktrees and of what git ignores but a fix can change: the conformance
// tests and the tables of each repo.
func fixFingerprint(run store.Run, n int) (string, error) {
	fp, err := roundFingerprint(run)
	if err != nil {
		return "", err
	}
	for _, rp := range run.Repos {
		cp, err := conformPrint(run, n, rp)
		if err != nil {
			return "", err
		}
		fp += "|" + cp
	}
	return fp, nil
}

// recordFixStart saves the fingerprint of the worktrees when a fix node starts.
func recordFixStart(run store.Run, r store.Round, id string) error {
	fp, err := fixFingerprint(run, r.N)
	if err != nil {
		return err
	}
	st, err := loadFixLoop(run, r.N)
	if err != nil {
		return err
	}
	st.Fix, st.Before, st.After = id, fp, ""
	return writeJSON(fixLoopPath(run, r.N), st)
}

// recordFixDone saves the fingerprint of the worktrees when a fix node is done.
func recordFixDone(run store.Run, r store.Round) error {
	fp, err := fixFingerprint(run, r.N)
	if err != nil {
		return err
	}
	st, err := loadFixLoop(run, r.N)
	if err != nil {
		return err
	}
	st.After = fp
	return writeJSON(fixLoopPath(run, r.N), st)
}

// listItemRe reads a line that starts with a list mark, and keeps the text after the mark.
var listItemRe = regexp.MustCompile(`^(?:[-*+]|\d+\.)\s+(.*)$`)

// reviewLabelLineRe reads the label lines that end a review output: SUMMARY, STATUS, and the labels before the sections.
var reviewLabelLineRe = regexp.MustCompile(`(?i)^[*_` + "`" + `\s]*(SUMMARY|STATUS|VERDICT|COMPARE|SKILLS)\s*:`)

// mustFixItems returns the items of a must fix section. A line that starts a list mark is a new item, and any
// other line joins the item before it. A label line is not part of an item. The item none is left out.
func mustFixItems(body string) []string {
	var items []string
	for _, line := range strings.Split(body, "\n") {
		s := strings.TrimSpace(line)
		if s == "" || reviewLabelLineRe.MatchString(s) {
			continue
		}
		if m := listItemRe.FindStringSubmatch(s); m != nil {
			items = append(items, m[1])
			continue
		}
		if len(items) > 0 {
			items[len(items)-1] += " " + s
		} else {
			items = append(items, s)
		}
	}
	var out []string
	for _, item := range items {
		if !strings.EqualFold(strings.Trim(strings.TrimSpace(item), ".*_`"), "none") {
			out = append(out, item)
		}
	}
	return out
}

// mustFixKey returns the key of a must fix: the text before the first ": " (the file and the line), then the first
// 8 words after it. Case and spaces do not count.
func mustFixKey(item string) string {
	place, text, found := strings.Cut(item, ": ")
	if !found {
		place, text = "", item
	}
	words := strings.Fields(strings.ToLower(text))
	if len(words) > 8 {
		words = words[:8]
	}
	return strings.Join(strings.Fields(strings.ToLower(place)), " ") + "|" + strings.Join(words, " ")
}

// mustFixKeysOf returns the keys of the must fixes of a review.
func mustFixKeysOf(rv judge.Review) []string {
	var keys []string
	for _, item := range mustFixItems(rv.MustFix) {
		keys = append(keys, mustFixKey(item))
	}
	return keys
}

// fixLoopCause returns why a review that says fix goes to the coordinator, or "" when it goes on as today.
// Two causes: (a) the fix node that ran since the last review changed nothing, so both fingerprints are equal;
// (b) a must fix of this review was a must fix of the review before it. The text names the must fix, and the
// first 300 characters of the Changes and Notes of the fix node.
func fixLoopCause(run store.Run, r store.Round, st fixLoop, rv judge.Review) (string, error) {
	var causes []string
	if st.Fix != "" && st.After != "" && st.Before == st.After {
		causes = append(causes, "(a) the fix node "+st.Fix+" changed nothing")
	}
	items := mustFixItems(rv.MustFix)
	before := map[string]bool{}
	for _, k := range st.LastMust {
		before[k] = true
	}
	must := ""
	if len(items) > 0 {
		must = items[0]
	}
	for _, item := range items {
		if before[mustFixKey(item)] {
			causes = append(causes, "(b) a must fix came back from the review before")
			must = item
			break
		}
	}
	if len(causes) == 0 {
		return "", nil
	}
	changes, notes, err := fixSections(run, r, st.Fix)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s. Must fix: %s. Fix node Changes: %s. Fix node Notes: %s", strings.Join(causes, "; "), must, changes, notes), nil
}

// fixSections returns the first 300 characters of the Changes and Notes sections of a fix node.
// A round with no fix node gives no text.
func fixSections(run store.Run, r store.Round, id string) (string, string, error) {
	node := r.Node(id)
	if id == "" || node == nil {
		return "no fix node ran", "no fix node ran", nil
	}
	text, err := readOptional(outputOf(run, r.N, *node))
	if err != nil {
		return "", "", err
	}
	changes, _ := judge.Section(text, "Changes")
	notes, _ := judge.Section(text, "Notes")
	return firstChars(changes, 300), firstChars(notes, 300), nil
}

// firstChars returns the first n characters of a text, trimmed at the ends.
func firstChars(s string, n int) string {
	rs := []rune(strings.TrimSpace(s))
	if len(rs) > n {
		return string(rs[:n])
	}
	return string(rs)
}

// askFixLoop asks the coordinator about a review loop. A retry gives the fix node the hint, and the fix node,
// the tests, and the review run again. A stop stops the round with the reason.
func askFixLoop(run *store.Run, d *Deps, r *store.Round, fixID, detail string) error {
	reason := fixLoopReason + ": " + detail
	return stopFromResultWith(run, d, r, "review", causeFixLoop, reason, func(hint string) error {
		fix := r.Node(fixID)
		if fix == nil {
			return fmt.Errorf("the review loop has no fix node to run again")
		}
		fix.Hint = hint
		fix.LastError = reason
		if err := bump(run, d, r, fixID); err != nil {
			return err
		}
		return requeueChecks(run, d, r, fixID)
	})
}

// afterReview applies the verdict and the compare result of the review.
func afterReview(run *store.Run, d *Deps, r *store.Round, text string) error {
	rv, _ := judge.ParseReview(text)
	if err := saveReviewPrints(*run, *r); err != nil {
		return err
	}
	st, err := loadFixLoop(*run, r.N)
	if err != nil {
		return err
	}
	loop := ""
	if rv.Verdict == "fix" {
		loop, err = fixLoopCause(*run, *r, st, rv)
		if err != nil {
			return err
		}
	}
	// The fingerprints belong to the fix nodes since the last review. The must fixes of this review are kept for the next one.
	st.Before, st.After = "", ""
	st.LastMust = nil
	if rv.Verdict == "fix" {
		st.LastMust = mustFixKeysOf(rv)
	}
	if err := writeJSON(fixLoopPath(*run, r.N), st); err != nil {
		return err
	}
	risks, _, _ := judge.ParseReviewRisks(text)
	if err := saveRisks(*run, r.N, risks); err != nil {
		return err
	}
	switch {
	case loop != "":
		return askFixLoop(run, d, r, st.Fix, loop)
	case rv.Verdict == "fix":
		if err := addFix(run, d, r, "fix-review", "review", ""); err != nil {
			return err
		}
		return requeueChecks(run, d, r, "fix-review")
	case rv.Compare == "mismatch" && r.MismatchReturns() < d.loops().Review.ProveReturns:
		return reprove(run, d, r, rv.Mismatch)
	case rv.Compare == "mismatch":
		return stopFromResult(run, d, r, "review", causeMismatch, secondMismatchReason+" after "+proofRounds(r.MismatchReturns())+": "+firstLine(rv.Mismatch))
	case len(risks) > 0:
		return stopForRisks(run, d, r)
	}
	return finishExecute(run, d, r)
}

// requeueChecks puts the tests, the checks, and the review in the queue again, after a fix node.
func requeueChecks(run *store.Run, d *Deps, r *store.Round, fixID string) error {
	waitForChecks(r, fixID)
	if r.Node("review") != nil {
		if err := addDepTo(r, "review", fixID); err != nil {
			return err
		}
		return bump(run, d, r, "review")
	}
	return nil
}

// proofRounds names a count of proof rounds in a stop reason: "one proof round", or "<n> proof rounds".
func proofRounds(n int) string {
	if n == 1 {
		return "one proof round"
	}
	return fmt.Sprintf("%d proof rounds", n)
}

// reprove adds the mismatch to SPEC.md and runs the model and the laws again. A round does it at most
// review.proveReturns times: the caller checks the limit of the loops file.
func reprove(run *store.Run, d *Deps, r *store.Round, mismatch string) error {
	r.Reproves = r.MismatchReturns() + 1
	r.Reproved = true
	spec, err := readOptional(run.SpecPath())
	if err != nil {
		return err
	}
	date := d.now().Format("2006-01-02")
	if err := writeText(run.SpecPath(), judge.AddFollowupNote(spec, date, mismatch)); err != nil {
		return err
	}
	if err := logLine(run, d, r.N, "", "notice", "the mismatch went to SPEC.md, and the laws run again"); err != nil {
		return err
	}
	return proveAgain(run, d, r)
}

// proveAgain runs the model, the laws, the tests, the checks, and the review again after the review.
func proveAgain(run *store.Run, d *Deps, r *store.Round) error {
	if err := writeLawsBefore(*run, r.N); err != nil {
		return err
	}
	if err := queueModelAndLaws(run, d, r); err != nil {
		return err
	}
	waitForChecks(r, "")
	if r.Node("review") != nil {
		return bump(run, d, r, "review")
	}
	return nil
}

// finishExecute adds one commit node for each repo with changes, then one publish node for each repo that may be
// published, then the report. The conformance tests leave the worktrees first: the review was the last node that
// needs them.
func finishExecute(run *store.Run, d *Deps, r *store.Round) error {
	if err := dropConformTestsOrNote(run, d, r); err != nil {
		return err
	}
	names, err := changedNames(*run, *r)
	if err != nil {
		return err
	}
	var commits []string
	for _, name := range names {
		id := "commit-" + name
		if r.Node(id) == nil {
			n := newNode(id, store.StepExecute, store.KindCommit, []string{"review"})
			n.Repo = name
			n.Title = tasks.Title("commit", "", "", "", "", commitTitleRepo(*run, name))
			r.Upsert(n)
		}
		commits = append(commits, id)
	}
	if len(commits) == 0 {
		commits = []string{"review"}
	}
	publishes, err := addPublishNodes(*run, r, commits)
	if err != nil {
		return err
	}
	report := r.Node("report")
	switch {
	case report == nil && len(publishes) > 0:
		r.Upsert(newNode("report", store.StepExecute, store.KindReport, publishes))
	case report == nil:
		r.Upsert(newNode("report", store.StepExecute, store.KindReport, commits))
	case len(publishes) > 0 && report.Status == store.NodeWaiting:
		// A publish node that came after the report node was made: the report waits for it too.
		report.Deps = publishes
	}
	return nil
}

// commitTitleRepo returns the repo name for a commit title. A run with one repo shows no name.
func commitTitleRepo(run store.Run, name string) string {
	if len(run.Repos) > 1 {
		return name
	}
	return ""
}

// effectiveUntil returns the target end step of a round, defaulting to StepExecute.
func effectiveUntil(r store.Round) store.Step {
	if r.Until == "" {
		return store.StepExecute
	}
	return r.Until
}

// advance adds the nodes that follow from the nodes that finished. Every addition is idempotent.
func advance(run *store.Run, d *Deps, r *store.Round) (bool, error) {
	changed := false
	if q := r.Node("questions"); q != nil && q.Status == store.NodeDone && r.Node("explore") == nil {
		if err := addExploreNodes(*run, r); err != nil {
			return false, err
		}
		changed = true
	}
	// A round from before the model node has a laws node and no model node: it gets no model node here.
	var specDoneID string
	if e := r.Node("explore"); e != nil && e.Status == store.NodeDone {
		specDoneID = "explore"
	} else if s := r.Node("spec"); s != nil && s.Status == store.NodeDone {
		specDoneID = "spec"
	}
	if specDoneID != "" && r.Node("model") == nil && r.Node("laws") == nil && r.Node("report") == nil {
		if effectiveUntil(*r) == store.StepExplore {
			r.Upsert(newNode("report", store.StepExplore, store.KindReport, []string{specDoneID}))
		} else {
			r.Upsert(newNode("model", store.StepProve, store.KindModel, []string{specDoneID}))
		}
		changed = true
	}
	// The audit node follows the model node, and the laws node follows the audit node. A round from before the audit
	// node has a laws node and no audit node: it gets no audit node here.
	if m := r.Node("model"); m != nil && m.Status == store.NodeDone && r.Node("audit") == nil && r.Node("laws") == nil {
		r.Upsert(newNode("audit", store.StepProve, store.KindAudit, []string{"model"}))
		changed = true
	}
	if a := r.Node("audit"); a != nil && a.Status == store.NodeDone && r.Node("laws") == nil {
		r.Upsert(newNode("laws", store.StepProve, store.KindLaws, []string{"audit"}))
		changed = true
	}
	if l := r.Node("laws"); l != nil && l.Status == store.NodeDone {
		if r.ApprovalDue && openPBT(*r) {
			// The user reads the result of every random test together with the laws.
			return changed, nil
		}
		if r.ApprovalDue {
			// Nothing is proved before the user approved the laws: a new or changed law stops the round here.
			waits, err := waitForApproval(run, d, r)
			if err != nil {
				return false, err
			}
			if waits {
				return true, nil
			}
			// Every law has the approval of the user. A note of the user did its work, so it does not stay.
			r.ApprovalDue = false
			r.Note = ""
			changed = true
		}
		// A proof that found a problem with its law waits for the user. When no other proof waits or runs, the
		// round stops with the list of the cases.
		stopped, err := stopForProofCases(run, d, r)
		if err != nil {
			return false, err
		}
		if stopped {
			return true, nil
		}
		c, err := advanceProofs(run, d, r)
		if err != nil {
			return false, err
		}
		changed = changed || c
	}
	if p := r.Node("plan"); p != nil && p.Status == store.NodeDone && !hasKind(*r, store.KindCode) && r.Node("report") == nil {
		if effectiveUntil(*r) == store.StepPlan {
			r.Upsert(newNode("report", store.StepPlan, store.KindReport, []string{"plan"}))
		} else {
			// The setup node comes with the code nodes, so a round that already has code nodes never gets one.
			r.Upsert(newNode("setup", store.StepExecute, store.KindSetup, []string{"plan"}))
			if err := addCodeNodes(run, d, r); err != nil {
				return false, err
			}
		}
		changed = true
	}
	// A round that started directly at StepExecute (via forge resume after --until plan) has setup with no plan node.
	if r.Start == store.StepExecute && r.Node("setup") != nil && !hasKind(*r, store.KindCode) {
		if err := addCodeNodes(run, d, r); err != nil {
			return false, err
		}
		changed = true
	}
	if hasKind(*r, store.KindCode) && r.Node("tests") == nil {
		r.Upsert(newNode("tests", store.StepExecute, store.KindTests, codeIDs(*r)))
		changed = true
	}
	if r.Node("tests") != nil && r.Node("review") == nil {
		r.Upsert(newNode("review", store.StepExecute, store.KindReview, []string{"tests"}))
		changed = true
	}
	if addChecksNode(r) {
		changed = true
	}
	return changed, nil
}

// closeNodesOfRemovedLaws marks a node of the kind done when its law is not in laws.md any more, for example because
// the user made the law a test line. Such a node needs no agent. It returns true when a node changed.
func closeNodesOfRemovedLaws(r *store.Round, kind store.NodeKind, slugs []string) bool {
	what := "proof"
	if kind == store.KindPBT {
		what = "random test"
	}
	changed := false
	for i := range r.Nodes {
		n := &r.Nodes[i]
		if n.Kind != kind || n.Status == store.NodeDone || n.Status == store.NodeRunning || contains(slugs, n.Law) {
			continue
		}
		n.Status = store.NodeDone
		n.Summary = "the law is not in laws.md any more, so it needs no " + what
		changed = true
	}
	return changed
}

// advanceProofs adds a proof node for each law that needs one, and the plan once no proof is open.
// A done proof that needs a run again goes back to the queue.
func advanceProofs(run *store.Run, d *Deps, r *store.Round) (bool, error) {
	laws, _, err := lawsList(*run)
	if err != nil {
		return false, err
	}
	slugs := slugsOf(laws)
	proved, err := store.LoadProved(*run)
	if err != nil {
		return false, err
	}
	hashes := map[string]bendx.Hash{}
	for slug, p := range proved {
		hashes[slug] = bendx.Hash{Model: p.Model, Laws: p.Laws, Proof: p.Proof}
	}
	gaps, err := store.LoadGaps(*run)
	if err != nil {
		return false, err
	}
	changed := closeNodesOfRemovedLaws(r, store.KindProof, slugs)
	for _, slug := range bendx.NeedsProof(run.LawsDir(), slugs, hashes) {
		id := "proof-" + slug
		if n := r.Node(id); n != nil {
			if n.Status == store.NodeDone && n.Gap {
				// A proof gap stays a gap for the rest of the round while the model and the law stay the same.
				if !proofGapIsOld(*run, gaps, slug) {
					continue
				}
				if err := reopenProofGap(run, d, r, id); err != nil {
					return false, err
				}
				changed = true
				continue
			}
			if n.Status == store.NodeDone {
				held, err := oldProofHolds(run, d, r, slug, proved)
				if err != nil {
					return false, err
				}
				if held {
					changed = true
					continue
				}
				if err := bump(run, d, r, id); err != nil {
					return false, err
				}
				changed = true
			}
			continue
		}
		n := newNode(id, store.StepProve, store.KindProof, []string{"laws"})
		n.Law = slug
		n.Title = tasks.Title("proof", slug, lawTitle(laws, slug), "", "", "")
		if gap, ok := keptProofGap(*run, gaps, slug); ok {
			// The node is done with no agent. It is a gap of this round too, so the plan, the review, and the report name it.
			n.Status = store.NodeDone
			n.Gap = true
			n.Summary = fmt.Sprintf("proof gap: %s (kept from round %d: the model and the law did not change)", gap.Reason, gap.Round)
			r.Upsert(n)
			if err := logLine(run, d, r.N, id, "notice", fmt.Sprintf("law %s stays a proof gap from round %d: the model and the law did not change, so no proof runs", slug, gap.Round)); err != nil {
				return false, err
			}
			changed = true
			continue
		}
		r.Upsert(n)
		changed = true
	}
	if !anyOpenProof(*r) && r.Node("plan") == nil && r.Node("report") == nil {
		deps := proofIDs(*r)
		if len(deps) == 0 {
			deps = []string{"laws"}
		}
		if effectiveUntil(*r) == store.StepProve {
			r.Upsert(newNode("report", store.StepProve, store.KindReport, deps))
		} else {
			r.Upsert(newNode("plan", store.StepPlan, store.KindPlan, deps))
		}
		changed = true
	}
	return changed, nil
}

// oldProofHolds runs the program check of a done proof, when only the model of its law changed. The law file
// must be unchanged, and PROOF.bend must have the stored hash. The check is JudgeProof against the hashes that
// the laws node saved. The old mutant files are used as they are. When the check says proved, the new hashes are
// stored, the node stays done, and it returns true. Any other result, and any error of the check, returns false,
// so an agent runs the proof again. The check never fails the round.
func oldProofHolds(run *store.Run, d *Deps, r *store.Round, slug string, proved map[string]store.Proved) (bool, error) {
	stored, ok := proved[slug]
	if !ok || stored.Proof == "" {
		return false, nil
	}
	now, err := bendx.Hashes(run.LawsDir(), slug)
	if err != nil || now.Laws != stored.Laws || now.Model == stored.Model || now.Proof != stored.Proof {
		return false, nil
	}
	atLaws, err := readLawsHashes(*run, r.N)
	if err != nil {
		return false, nil
	}
	hash, ok := atLaws[slug]
	if !ok {
		return false, nil
	}
	if res := d.Bend.JudgeProof(run.LawsDir(), slug, hash); res.Kind != "proved" {
		return false, nil
	}
	proved[slug] = store.Proved{Model: now.Model, Laws: now.Laws, Proof: now.Proof, Round: r.N}
	if err := store.SaveProved(*run, proved); err != nil {
		proved[slug] = stored
		return false, nil
	}
	node := r.Node("proof-" + slug)
	return true, logLine(run, d, r.N, node.ID, "notice", node.Title+": the proof still holds with the new laws (checked by the program)")
}

// addCodeNodes adds one code node for each task of the plan. A code node waits for the code nodes that
// judge.CodeDeps names for its task. A task with no such dep waits for the setup node. A task that an earlier round
// already did, with the same text, gets a done node and no agent.
func addCodeNodes(run *store.Run, d *Deps, r *store.Round) error {
	planPath := newestPlan(*run, r.N)
	if planPath == "" {
		return fmt.Errorf("no plan file found up to round %d", r.N)
	}
	text, err := readOptional(planPath)
	if err != nil {
		return err
	}
	plan, problems := judge.ParsePlan(text)
	if len(problems) > 0 {
		return fmt.Errorf("the plan of round %d has problems: %s", r.N, strings.Join(problems, "; "))
	}
	done, from, err := doneTasks(*run, r.N)
	if err != nil {
		return err
	}
	// A conformance test that an earlier round left in a worktree gets its copy in the run folder now.
	if err := adoptConformTests(*run, r.N); err != nil {
		return err
	}
	deps := judge.CodeDeps(plan)
	for _, t := range plan.Tasks {
		var needs []string
		for _, dep := range deps[t.ID] {
			needs = append(needs, codeID(dep))
		}
		if len(needs) == 0 {
			needs = []string{"setup"}
		}
		n := newNode(codeID(t.ID), store.StepExecute, store.KindCode, needs)
		n.Repo = t.Repo
		n.Task = t.ID
		n.Title = tasks.Title("code", "", "", t.ID, t.Title, "")
		// A task whose conformance test has no copy in the run folder is not kept: its agent writes the test again.
		copies, err := hasConformCopies(*run, r.N, t)
		if err != nil {
			return err
		}
		if body, ok := done[t.ID]; ok && body == strings.TrimSpace(t.Body) && copies {
			// The task has the same text as in the last plan, and its code node is done there. So no agent runs.
			n.Status = store.NodeDone
			n.Summary = fmt.Sprintf("kept from round %d: the task did not change", from)
			n.Ended = d.stamp()
			if err := logLine(run, d, r.N, n.ID, "notice", n.Title+": "+n.Summary); err != nil {
				return err
			}
		}
		r.Upsert(n)
	}
	return nil
}

// doneTasks returns the text of each task of the newest earlier plan whose code node is done in the round of that
// plan, by task id, and the number of that round. With no earlier plan it returns nothing.
func doneTasks(run store.Run, n int) (map[string]string, int, error) {
	for m := n - 1; m >= 1; m-- {
		if !exists(run.PlanPath(m)) {
			continue
		}
		text, err := readOptional(run.PlanPath(m))
		if err != nil {
			return nil, 0, err
		}
		old, err := store.LoadRound(run, m)
		if err != nil {
			return nil, 0, err
		}
		plan, _ := judge.ParsePlan(text)
		out := map[string]string{}
		for _, t := range plan.Tasks {
			if node := old.Node(codeID(t.ID)); node != nil && node.Status == store.NodeDone {
				out[t.ID] = strings.TrimSpace(t.Body)
			}
		}
		return out, m, nil
	}
	return nil, 0, nil
}

// codeID returns the node id of the code node of a plan task, for example code-t1.
func codeID(task string) string {
	return "code-" + strings.ToLower(task)
}

// parallelPeer reports whether another code node of the round can run at the same time as this node:
// neither needs the other, directly or through other nodes.
func parallelPeer(r store.Round, node store.Node) bool {
	for _, o := range r.Nodes {
		if o.Kind != store.KindCode || o.ID == node.ID {
			continue
		}
		if reaches(r, node.ID, o.ID) || reaches(r, o.ID, node.ID) {
			continue
		}
		return true
	}
	return false
}

// reaches reports whether the node from needs the node to, through the deps of the round.
func reaches(r store.Round, from, to string) bool {
	seen := map[string]bool{}
	var walk func(id string) bool
	walk = func(id string) bool {
		n := r.Node(id)
		if n == nil || seen[id] {
			return false
		}
		seen[id] = true
		for _, d := range n.Deps {
			if d == to || walk(d) {
				return true
			}
		}
		return false
	}
	return walk(from)
}

// startWaiting starts the waiting nodes whose deps are done. A program node runs to its end here.
func startWaiting(run *store.Run, d *Deps, r *store.Round) (bool, error) {
	changed := false
	attempted := map[string]bool{}
	for r.Status == store.RoundRunning {
		id, ok := nextStartable(*r, attempted, d.parallel())
		if !ok {
			break
		}
		attempted[id] = true
		program := isProgram(r.Node(id).Kind)
		if !program && agentsLimited(d) {
			// The account is at a usage limit: the node waits, and a later tick starts it.
			continue
		}
		changed = true
		var err error
		if program {
			err = runProgram(run, d, r, id)
		} else {
			err = startAgentNode(run, d, r, id)
		}
		if err != nil {
			return changed, err
		}
		if err := persist(run, r); err != nil {
			return changed, err
		}
	}
	return changed, nil
}

// parallelKind reports whether a node kind may run at the same time as other nodes of its kind.
// Random tests, proofs, fact searches, and code tasks run in parallel. Every other kind runs alone.
func parallelKind(kind store.NodeKind) bool {
	return kind == store.KindPBT || kind == store.KindProof || kind == store.KindFact || kind == store.KindCode
}

// nextStartable returns the first waiting node that may start now. A parallel node starts when every running
// agent is a parallel node too, and the limit is not reached. A code node also waits for the laws and proofs, and a
// proof also waits for the random tests: the user reads their results first.
// Every other node waits for the running agents to end, and for the model, the audit, the laws, the random tests, and
// the proofs to be done.
func nextStartable(r store.Round, attempted map[string]bool, limit int) (string, bool) {
	agents, parallel := 0, 0
	blocked := false
	for _, n := range r.Nodes {
		if n.Status == store.NodeRunning {
			agents++
			if parallelKind(n.Kind) {
				parallel++
			}
		}
		if (n.Kind == store.KindProof || n.Kind == store.KindPBT || n.Kind == store.KindLaws || n.Kind == store.KindModel || n.Kind == store.KindAudit) &&
			(n.Status == store.NodeWaiting || n.Status == store.NodeRunning) {
			blocked = true
		}
	}
	for _, n := range r.Nodes {
		if n.Status != store.NodeWaiting || attempted[n.ID] || !depsDone(r, n.Deps) {
			continue
		}
		if parallelKind(n.Kind) {
			if agents-parallel > 0 || parallel >= limit {
				continue
			}
			if n.Kind == store.KindCode && blocked || n.Kind == store.KindProof && openPBT(r) {
				continue
			}
			return n.ID, true
		}
		if agents > 0 || (blocked && n.Kind != store.KindLaws && n.Kind != store.KindModel && n.Kind != store.KindAudit) {
			continue
		}
		return n.ID, true
	}
	return "", false
}

// startAgentNode archives the earlier output, builds the task, and starts the agent of one node.
func startAgentNode(run *store.Run, d *Deps, r *store.Round, id string) error {
	node := *r.Node(id)
	if err := d.Agent.Archive(*run, r.N, id, node.Tries); err != nil {
		return err
	}
	if node.Kind == store.KindProof {
		if err := archiveResult(run.LawDir(node.Law), node.Tries); err != nil {
			return err
		}
		// A proof that starts again has no open case any more: its next result decides.
		dropFixCase(r, node.Law)
	}
	if node.Kind == store.KindPBT {
		// A test that starts again has no open case any more: its next result decides.
		dropFixCase(r, node.Law)
		if done, err := pbtAgain(run, d, r, id); done || err != nil {
			return err
		}
	}
	if node.Kind == store.KindPlan {
		if err := archivePlan(*run, r.N, node.Tries); err != nil {
			return err
		}
		// The plan task names the conformance tables, so the program builds them before the task text.
		if err := buildTables(run, d, r); err != nil {
			return err
		}
	}
	if node.Kind == store.KindLaws {
		if err := snapshotLawsSpec(*run, r.N); err != nil {
			return err
		}
		// Every start of a laws node has the record of its limits, also a laws node of an old round.
		if err := ensureLawsRecord(*run, r.N); err != nil {
			return err
		}
	}
	if node.Kind == store.KindQuestions {
		if err := setAsideExplore(*run, r.N); err != nil {
			return err
		}
	}
	if node.Kind == store.KindAudit {
		// The last audit read this model and this map on the same code: a new audit would read the same text, so the node needs no agent.
		same, err := auditUpToDate(*run, *r)
		if err != nil {
			return err
		}
		if same {
			if err := completeNode(run, d, r, id, ""); err != nil {
				return err
			}
			r.Node(id).Summary = "the model did not change since the last audit"
			return nil
		}
	}
	if node.Kind == store.KindCode || node.Kind == store.KindFix || node.Kind == store.KindReview {
		// These agents work with the conformance tests, so each test that is not in its worktree comes from the run
		// folder now. A test that is there stays as it is: another code agent may still write it.
		if err := putConformTests(run, d, r, false); err != nil {
			return err
		}
	}
	if node.Tries == 0 {
		if err := snapshotStart(*run, r.N, node); err != nil {
			return err
		}
	}
	// A commit node that runs for the pull request text only needs an agent also when nothing is left to commit.
	if node.Kind == store.KindCommit && !node.TextOnly {
		// A repo with nothing left to commit needs no agent: the program ends the node.
		nothing, err := madeNoCommit(*run, *r, node)
		if err != nil {
			return err
		}
		if nothing {
			return completeNode(run, d, r, id, "")
		}
	}
	task, err := taskFor(run, d, r, node)
	if err != nil {
		return err
	}
	cwd, extra, err := folderFor(*run, *r, node)
	if err != nil {
		return err
	}
	// The review loop record belongs to the fixes that the review checks. A fix of failing tests and a repair of a
	// conformance test do not touch it.
	if node.Kind == store.KindFix && !isTestsLoopFix(id) {
		if err := recordFixStart(*run, *r, id); err != nil {
			return err
		}
	}
	try := node.Tries + 1
	started, err := d.Agent.Start(agent.Spec{
		Run: *run, Round: r.N, Node: id, Try: try, Role: roleOf(node), ModelRole: modelRoleOf(node),
		Cwd: cwd, Task: task, ExtraDirs: extra,
	})
	if err != nil {
		return failTry(run, d, r, id, "the agent did not start: "+err.Error())
	}
	live := r.Node(id)
	live.Status = store.NodeRunning
	live.Terminal = started.Terminal
	live.Nudged = false
	live.Started = d.stamp()
	// Save the running node before any later step can fail. Then a crash or a failed log write
	// cannot leave the node waiting, which would start a second agent for the same try.
	if err := persist(run, r); err != nil {
		return err
	}
	return logLine(run, d, r.N, id, "start", fmt.Sprintf("try %d", try))
}

// snapshotStart saves what a node must not break, at the first try of the node.
func snapshotStart(run store.Run, n int, node store.Node) error {
	switch node.Kind {
	case store.KindExplore, store.KindSpec:
		spec, err := readOptional(run.SpecPath())
		if err != nil {
			return err
		}
		return writeText(specBeforePath(run, n), spec)
	case store.KindLaws:
		return writeLawsBefore(run, n)
	case store.KindCommit:
		rp := repoByName(run, node.Repo)
		if rp == nil {
			return fmt.Errorf("commit node %s names repo %s, which is not in the run", node.ID, node.Repo)
		}
		head, err := gitx.Head(rp.Worktree)
		if err != nil {
			return err
		}
		dirty, err := gitx.Dirty(rp.Worktree)
		if err != nil {
			return err
		}
		if err := writeText(commitStartFilesPath(run, n, node.ID), strings.Join(dirty, "\n")+"\n"); err != nil {
			return err
		}
		return writeText(commitStartHeadPath(run, n, node.ID), head+"\n")
	}
	return nil
}

// taskFor returns the task text of a try. An override file replaces it. A later try gets the retry section.
func taskFor(run *store.Run, d *Deps, r *store.Round, node store.Node) (string, error) {
	if p := overridePath(*run, r.N, node.ID); exists(p) {
		return readOptional(p)
	}
	built, err := buildTask(run, d, *r, node)
	if err != nil {
		return "", err
	}
	built = tasks.WithLessons(built, d.lessons)
	// The retry section needs a failure that is still open. A done node has neither, so its later run has none.
	if node.Tries > 0 && (node.LastError != "" || node.Hint != "") {
		earlier, err := earlierTasks(*run, r.N, node)
		if err != nil {
			return "", err
		}
		built = tasks.WithRetry(built, &tasks.Retry{
			Try: node.Tries + 1, Error: node.LastError, Hint: node.Hint, Earlier: earlier,
			Screen: lastScreen(*run, r.N, node.ID, node.Tries),
		})
	}
	return built, nil
}

// earlierTasks lists the earlier failed tries of a node, with their errors and hints.
func earlierTasks(run store.Run, n int, node store.Node) ([]tasks.Earlier, error) {
	errs, err := errorsByTry(run, n, node.ID)
	if err != nil {
		return nil, err
	}
	out := make([]tasks.Earlier, 0, len(node.Decisions))
	for _, d := range node.Decisions {
		out = append(out, tasks.Earlier{Try: d.Try, Error: errs[d.Try], Hint: d.Hint})
	}
	return out, nil
}

// buildTask builds the task text of a node kind, before any retry section is added.
func buildTask(run *store.Run, d *Deps, r store.Round, node store.Node) (string, error) {
	switch node.Kind {
	case store.KindQuestions:
		return buildQuestions(*run, r, node, vaultOldNotes(d))
	case store.KindFact:
		return buildFact(*run, r, node)
	case store.KindExplore:
		return buildExplore(*run, r, node, d.loops().Explore.FactRounds, vaultRef(d), vaultOldNotes(d))
	case store.KindSpec:
		return buildSpec(*run, r, node, vaultRef(d))
	case store.KindModel:
		return buildModel(*run, r, node)
	case store.KindAudit:
		return buildAudit(*run, r, node, d.loops().Audit.Rounds)
	case store.KindLaws:
		return buildLaws(*run, r, node)
	case store.KindPBT:
		return buildPBT(*run, d, r, node)
	case store.KindProof:
		return buildProof(*run, node)
	case store.KindPlan:
		return buildPlan(*run, d, r, node)
	case store.KindCode:
		return buildCode(*run, d, r, node)
	case store.KindFix:
		return buildFix(*run, d, r, node)
	case store.KindReview:
		return buildReview(*run, r, node)
	case store.KindCommit:
		return buildCommit(*run, r, node)
	}
	return "", fmt.Errorf("node %s has no agent task", node.ID)
}

// buildModel builds the model task. It has the same mismatch, fix cases, and follow-up as the laws task, because
// the model node always runs before the laws node.
func buildModel(run store.Run, r store.Round, node store.Node) (string, error) {
	mismatch, err := mismatchText(run, r)
	if err != nil {
		return "", err
	}
	var fixes []tasks.LawFix
	if laws := r.Node("laws"); laws != nil {
		fixes, err = lawFixes(run, *laws)
		if err != nil {
			return "", err
		}
	}
	// A round that did not start at explore has no explore node that put the follow-up into the spec.
	var followup *tasks.FollowupText
	if r.Start != store.StepExplore {
		followup = followupText(r)
	}
	var folders []string
	for _, rp := range run.Repos {
		folders = append(folders, rp.Worktree)
	}
	changed, err := changedRules(run, r.N)
	if err != nil {
		return "", err
	}
	audit, err := loadAudit(run)
	if err != nil {
		return "", err
	}
	return tasks.Model(tasks.ModelInput{
		SpecPath:      run.SpecPath(),
		LawsDir:       run.LawsDir(),
		ModelPath:     filepath.Join(run.LawsDir(), "MODEL.bend"),
		MapPath:       filepath.Join(run.LawsDir(), "model.md"),
		OutputPath:    run.OutPath(r.N, node.ID),
		CodeFolders:   folders,
		ChangedRules:  changed,
		Mismatch:      mismatch,
		Fixes:         fixes,
		Followup:      followup,
		Note:          r.Note,
		AuditFindings: audit.Findings,
	}), nil
}

// changedRules returns the ids of the rules that are new, or that have another text than at the start of the explore
// node of the round. It returns nil when the round has no copy of the earlier spec, or when that copy has no rule:
// then every rule is new, and the model task names none.
func changedRules(run store.Run, n int) ([]string, error) {
	before, err := readOptional(specBeforePath(run, n))
	if err != nil {
		return nil, err
	}
	old := map[string]string{}
	for _, it := range judge.ParseSpec(before).Rules {
		old[it.ID] = it.Text
	}
	if len(old) == 0 {
		return nil, nil
	}
	now, err := readOptional(run.SpecPath())
	if err != nil {
		return nil, err
	}
	var out []string
	for _, it := range judge.ParseSpec(now).Rules {
		if text, ok := old[it.ID]; !ok || text != it.Text {
			out = append(out, it.ID)
		}
	}
	return out, nil
}

// buildLaws builds the laws task. It has the mismatch of a review, or the fix case of a proof.
func buildLaws(run store.Run, r store.Round, node store.Node) (string, error) {
	laws, _, err := lawsList(run)
	if err != nil {
		return "", err
	}
	slugs := slugsOf(laws)
	proved, err := store.LoadProved(run)
	if err != nil {
		return "", err
	}
	existing := append([]string{}, slugs...)
	for _, s := range sortedKeys(proved) {
		if !contains(existing, s) {
			existing = append(existing, s)
		}
	}
	files := []string{lawsMdPath(run)}
	for _, s := range slugs {
		files = append(files, filepath.Join(run.LawDir(s), "LAWS.bend"), filepath.Join(run.LawDir(s), "NOTE.md"))
	}
	mismatch, err := mismatchText(run, r)
	if err != nil {
		return "", err
	}
	fixes, err := lawFixes(run, node)
	if err != nil {
		return "", err
	}
	// A round that did not start at explore has no explore node that put the follow-up into the spec.
	var followup *tasks.FollowupText
	if r.Start != store.StepExplore {
		followup = followupText(r)
	}
	outside, err := factsByLabel(run, judge.LabelOutside)
	if err != nil {
		return "", err
	}
	unknown, err := factsByLabel(run, judge.LabelUnknown)
	if err != nil {
		return "", err
	}
	return tasks.Laws(tasks.LawsInput{
		OutsideFacts:  outside,
		UnknownFacts:  unknown,
		SpecPath:      run.SpecPath(),
		LawsDir:       run.LawsDir(),
		Files:         files,
		OutputPath:    run.OutPath(r.N, node.ID),
		ExistingSlugs: existing,
		Mismatch:      mismatch,
		Fixes:         fixes,
		Followup:      followup,
		Note:          r.Note,
	}), nil
}

// mismatchText returns the mismatch of the review, while the laws run again after it.
func mismatchText(run store.Run, r store.Round) (string, error) {
	if !r.Reproved {
		return "", nil
	}
	text, err := readOptional(run.OutPath(r.N, "review"))
	if err != nil {
		return "", err
	}
	if !strings.EqualFold(lastValue(text, "COMPARE"), "mismatch") {
		return "", nil
	}
	m, _ := judge.Section(text, "Mismatch")
	return m, nil
}

// lawFixes reads the result of each open fix case of the laws node, in the order the cases came.
// It returns nil for a run with no open case.
func lawFixes(run store.Run, node store.Node) ([]tasks.LawFix, error) {
	var out []tasks.LawFix
	for _, slug := range openFixes(node) {
		// A random test runs before the proof of its law, so a counterexample in its record is the open case.
		rec, err := loadPBT(run, slug)
		if err != nil {
			return nil, err
		}
		if rec.Result == bendx.PBTCounterexample {
			out = append(out, tasks.LawFix{Slug: slug, Kind: rec.Result, UseCase: rec.UseCase})
			continue
		}
		text, err := readOptional(filepath.Join(run.LawDir(slug), "result.md"))
		if err != nil {
			return nil, err
		}
		kind := "counterexample"
		if strings.EqualFold(lastValue(text, "VERDICT"), "UNTESTABLE") {
			kind = "untestable"
		}
		useCase, _ := judge.Section(text, "Use case")
		out = append(out, tasks.LawFix{Slug: slug, Kind: kind, UseCase: useCase})
	}
	return out, nil
}

// buildProof builds the task of one proof node. The task does not name the time limit of a try: an agent
// that reads it gives it as the reason to stop. cutOverTimeProof keeps the limit.
func buildProof(run store.Run, node store.Node) (string, error) {
	laws, _, err := lawsList(run)
	if err != nil {
		return "", err
	}
	lawDir := run.LawDir(node.Law)
	text := tasks.Proof(tasks.ProofInput{
		Slug:      node.Law,
		LawTitle:  lawTitle(laws, node.Law),
		LawDir:    lawDir,
		ModelPath: filepath.Join(run.LawsDir(), "MODEL.bend"),
		Files: []string{
			filepath.Join(lawDir, "PROOF.bend"),
			filepath.Join(lawDir, "mutant"),
			filepath.Join(lawDir, "cex"),
			filepath.Join(lawDir, "result.md"),
		},
		CheckCommand: "bend PROOF.bend --verdict",
	})
	return text + "\n" + proofOutputNote + "\n", nil
}

// proofOutputNote tells a proof agent that result.md is its output. The agent package adds an
// out/<node>.md line to every task, and this note says that line does not apply to a proof.
const proofOutputNote = "For this node, `result.md` in the law folder is your output. Write the same SUMMARY and STATUS lines to the output path below, and nothing else there."

// prPath returns the pull request text of a repo. A round with more than one commit node gets one file per repo.
func prPath(run store.Run, r store.Round, repo string) string {
	commits := 0
	for _, n := range r.Nodes {
		if n.Kind == store.KindCommit {
			commits++
		}
	}
	if commits > 1 {
		return filepath.Join(run.RoundDir(r.N), "PR-"+repo+".md")
	}
	return run.PRPath(r.N)
}

// buildPlan builds the plan task. It names the conformance tables of the run, and the operations with no table.
func buildPlan(run store.Run, d *Deps, r store.Round, node store.Node) (string, error) {
	var folders []string
	if run.Mode == "workspace" {
		folders = gitx.WorkspaceRepos(run.Main)
	}
	tables, noTable, err := tableRefs(run)
	if err != nil {
		return "", err
	}
	proofGaps, err := proofGapSlugs(run, r)
	if err != nil {
		return "", err
	}
	return tasks.Plan(tasks.PlanInput{
		SpecPath:     run.SpecPath(),
		LawsPath:     lawsMdPath(run),
		PlanPath:     run.PlanPath(r.N),
		OutputPath:   run.OutPath(r.N, node.ID),
		Workspace:    run.Mode == "workspace",
		Root:         run.Main,
		RepoFolders:  folders,
		Repos:        repoCmds(run, d),
		Followup:     followupText(r),
		LastPlanPath: newestPlan(run, r.N-1),
		Gaps:         proofGaps,
		Tables:       tables,
		NoTable:      noTable,
	}), nil
}

// buildCode builds the task of one code node. The follow-up code node takes the follow-up text.
func buildCode(run store.Run, d *Deps, r store.Round, node store.Node) (string, error) {
	if node.ID == "code-followup" {
		repo := tasks.RepoRef{Worktree: run.Worktree}
		if len(run.Repos) == 1 {
			repo = repoRef(run.Repos[0])
		}
		f := followupText(r)
		body := ""
		if f != nil {
			body = fmt.Sprintf("Follow-up: %s", f.Text)
		}
		body += "\nEarlier plan, read it first: " + newestPlan(run, r.N-1)
		return tasks.Code(tasks.CodeInput{
			TaskID:         "followup",
			TaskTitle:      "follow-up",
			TaskBody:       body,
			Repo:           repo,
			PackageManager: gitx.PackageManager(repo.Worktree, d.PmOnPath),
			SpecPath:       run.SpecPath(),
			LawsPath:       lawsMdPath(run),
			PlanPath:       newestPlan(run, r.N-1),
			OutputPath:     run.OutPath(r.N, node.ID),
		}), nil
	}
	task, err := findTask(run, r.N, node.Task)
	if err != nil {
		return "", err
	}
	rp := repoByName(run, node.Repo)
	if rp == nil {
		return "", fmt.Errorf("code node %s names repo %s, which is not in the run", node.ID, node.Repo)
	}
	repo := repoRef(*rp)
	return tasks.Code(tasks.CodeInput{
		TaskID:         task.ID,
		TaskTitle:      task.Title,
		TaskBody:       task.Body,
		Repo:           repo,
		PackageManager: gitx.PackageManager(repo.Worktree, d.PmOnPath),
		SpecPath:       run.SpecPath(),
		LawsPath:       lawsMdPath(run),
		PlanPath:       newestPlan(run, r.N),
		OutputPath:     run.OutPath(r.N, node.ID),
		Parallel:       parallelPeer(r, node),
	}), nil
}

// findTask returns one task of the newest plan up to round n.
func findTask(run store.Run, n int, id string) (judge.Task, error) {
	text, err := readOptional(newestPlan(run, n))
	if err != nil {
		return judge.Task{}, err
	}
	plan, _ := judge.ParsePlan(text)
	for _, t := range plan.Tasks {
		if t.ID == id {
			return t, nil
		}
	}
	return judge.Task{}, fmt.Errorf("the plan has no task %s", id)
}

// buildFix builds the task of a fix node. The fix kind comes from the node id.
func buildFix(run store.Run, d *Deps, r store.Round, node store.Node) (string, error) {
	in := tasks.FixInput{
		SpecPath:   run.SpecPath(),
		PlanPath:   newestPlan(run, r.N),
		OutputPath: run.OutPath(r.N, node.ID),
	}
	review, err := readOptional(run.OutPath(r.N, "review"))
	if err != nil {
		return "", err
	}
	switch node.ID {
	case "fix-tests":
		in.Kind = "tests"
		failing, err := failingRepos(run, r.N)
		if err != nil {
			return "", err
		}
		var paths, outs []string
		recs, err := readTests(run, r.N)
		if err != nil {
			return "", err
		}
		for _, name := range failing {
			rec := recs[name]
			if rec.Ran && !rec.OK {
				text, err := readOptional(run.TestsPath(r.N, name))
				if err != nil {
					return "", err
				}
				paths = append(paths, run.TestsPath(r.N, name))
				outs = append(outs, "== "+name+" tests ==\n"+text)
			}
		}
		in.TestOutputPath = strings.Join(paths, ", ")
		in.TestOutput = strings.Join(outs, "\n")
		in.Repos, err = repoCmdsFor(run, d, failing)
		if err != nil {
			return "", err
		}
	case "fix-checks":
		in.Kind = "checks"
		recs, err := loadChecks(checksPath(run, r.N))
		if err != nil {
			return "", err
		}
		for _, name := range recs.failing() {
			for _, kind := range checkKinds {
				rec := recs[name][kind]
				if !rec.failed() {
					continue
				}
				text, err := readOptional(rec.NewPath)
				if err != nil {
					return "", err
				}
				in.Checks = append(in.Checks, tasks.FailedCheck{
					Repo: name, Name: checkName(kind), Command: rec.Command, NewLines: text, NewPath: rec.NewPath, OutputPath: rec.Output,
				})
			}
		}
		in.Repos, err = repoCmdsFor(run, d, recs.failing())
		if err != nil {
			return "", err
		}
	case conformRepairID:
		in.Kind = "conformance"
		in.Conformance, err = conformRepairs(run, r.N)
		if err != nil {
			return "", err
		}
		failing, err := failingRepos(run, r.N)
		if err != nil {
			return "", err
		}
		var paths []string
		for _, name := range failing {
			paths = append(paths, run.TestsPath(r.N, name))
		}
		in.TestOutputPath = strings.Join(paths, ", ")
		in.TablesDir = tablesDir(run)
		in.Repos, err = repoCmdsFor(run, d, failing)
		if err != nil {
			return "", err
		}
	case "fix-review":
		in.Kind = "review"
		in.MustFix, _ = judge.Section(review, "Must fix")
		names, err := changedNames(run, r)
		if err != nil {
			return "", err
		}
		in.Repos, err = repoCmdsFor(run, d, names)
		if err != nil {
			return "", err
		}
	default:
		in.Risks, err = risksToFix(run, r.N)
		if err != nil {
			return "", err
		}
		in.Kind = "counterexample"
		in.Law = "review mismatch"
		in.UseCase, _ = judge.Section(review, "Mismatch")
		if len(in.Risks) > 0 {
			in.Kind = "risks"
		}
		names, err := changedNames(run, r)
		if err != nil {
			return "", err
		}
		in.Repos, err = repoCmdsFor(run, d, names)
		if err != nil {
			return "", err
		}
	}
	return tasks.Fix(in), nil
}

// buildReview builds the review task for the repos with changes. After a fix, a repo with no change since its last
// review and no open must fix is not read again.
func buildReview(run store.Run, r store.Round, node store.Node) (string, error) {
	names, err := reviewRepos(run, r)
	if err != nil {
		return "", err
	}
	var repos []tasks.ReviewRepo
	for _, name := range names {
		rp := repoByName(run, name)
		files, err := gitx.Dirty(rp.Worktree)
		if err != nil {
			return "", err
		}
		// Git ignores a conformance test, so the list of changed files does not have it. The review reads it too.
		hidden, err := repoConformTests(run, r.N, name)
		if err != nil {
			return "", err
		}
		repos = append(repos, tasks.ReviewRepo{RepoRef: repoRef(*rp), ChangedFiles: files, ConformTests: hidden})
	}
	tests, err := testResult(run, r.N)
	if err != nil {
		return "", err
	}
	gaps, err := conformGaps(run, r.N)
	if err != nil {
		return "", err
	}
	var conformGapRefs []tasks.ConformGap
	for _, cl := range gaps {
		conformGapRefs = append(conformGapRefs, tasks.ConformGap{Def: cl.Def, Repo: cl.Repo, Reason: cl.Gap, TablePath: tablePath(run, cl.Def)})
	}
	proofGaps, err := proofGapSlugs(run, r)
	if err != nil {
		return "", err
	}
	checks, err := checkLines(run, r, "")
	if err != nil {
		return "", err
	}
	risks, err := lastRisks(run, r.N)
	if err != nil {
		return "", err
	}
	return tasks.Review(tasks.ReviewInput{
		Checks:      checks,
		LastRisks:   risks,
		Repos:       repos,
		SpecPath:    run.SpecPath(),
		LawsPath:    lawsMdPath(run),
		OutputPath:  run.OutPath(r.N, node.ID),
		Tests:       tests,
		Gaps:        proofGaps,
		ConformGaps: conformGapRefs,
	}), nil
}

// buildCommit builds the commit task of one repo.
func buildCommit(run store.Run, r store.Round, node store.Node) (string, error) {
	rp := repoByName(run, node.Repo)
	if rp == nil {
		return "", fmt.Errorf("commit node %s names repo %s, which is not in the run", node.ID, node.Repo)
	}
	base := r.BaseCommits[node.Repo]
	dirty, err := gitx.Dirty(rp.Worktree)
	if err != nil {
		return "", err
	}
	subjects := gitx.RecentSubjects(rp.Worktree, 10)
	recs, err := readTests(run, r.N)
	if err != nil {
		return "", err
	}
	earlier, err := earlierPRPath(run, r, node.Repo)
	if err != nil {
		return "", err
	}
	checks, err := checkLines(run, r, node.Repo)
	if err != nil {
		return "", err
	}
	known, err := knownRiskLines(run, r.N)
	if err != nil {
		return "", err
	}
	return tasks.Commit(tasks.CommitInput{
		CheckLines:     checks,
		AcceptedRisks:  acceptedRiskLines(run),
		KnownRisks:     known,
		RunBaseCommit:  rp.BaseCommit,
		EarlierPRPath:  earlier,
		TextOnly:       node.TextOnly,
		Repo:           repoRef(*rp),
		Branch:         firstNonEmpty(rp.Branch, run.Branch),
		BaseCommit:     base,
		ChangedFiles:   dirty,
		RecentSubjects: subjects,
		TestLine:       testLine(recs[node.Repo]),
		PRPath:         prPath(run, r, node.Repo),
		OutputPath:     run.OutPath(r.N, node.ID),
	}), nil
}

// earlierPRPath returns the pull request text that the newest earlier round wrote for a repo, or "" when no
// earlier round has one. A follow-up round reads it, so that the new text covers the whole branch. A round before
// the move of the repo to a follow-up branch is not read: its text describes the merged pull request.
func earlierPRPath(run store.Run, r store.Round, repo string) (string, error) {
	first := 1
	if rp := repoByName(run, repo); rp != nil && rp.MovedInRound > first {
		first = rp.MovedInRound
	}
	for m := r.N - 1; m >= first; m-- {
		if !exists(run.RoundPath(m)) {
			continue
		}
		prev, err := store.LoadRound(run, m)
		if err != nil {
			return "", err
		}
		if prev.Node("commit-"+repo) == nil {
			continue
		}
		if p := prPath(run, prev, repo); exists(p) {
			return p, nil
		}
	}
	return "", nil
}

// testLine describes the test result of one repo for the commit task.
func testLine(rec testRecord) string {
	switch {
	case rec.Ran && rec.OK:
		return "passed: " + rec.Command
	case rec.Ran:
		return "failed: " + rec.Command
	case rec.Reason != "":
		return "not run: " + rec.Reason
	}
	return "not run: no test record"
}

// folderFor returns the working folder of a node and the folders that the agent may also use.
func folderFor(run store.Run, r store.Round, node store.Node) (string, []string, error) {
	var names []string
	var err error
	switch {
	case node.Kind == store.KindQuestions, node.Kind == store.KindFact, node.Kind == store.KindExplore, node.Kind == store.KindSpec,
		node.Kind == store.KindPlan, node.Kind == store.KindModel, node.Kind == store.KindAudit, node.Kind == store.KindLaws, node.Kind == store.KindPBT, node.Kind == store.KindProof:
		return run.Worktree, nil, nil
	case node.Kind == store.KindCommit, node.Kind == store.KindCode && node.ID != "code-followup":
		names = []string{node.Repo}
	case node.ID == "code-followup":
		names = repoNames(run)
	case node.ID == "fix-checks":
		var recs checkResults
		recs, err = loadChecks(checksPath(run, r.N))
		names = recs.failing()
	case isTestsLoopFix(node.ID):
		names, err = failingRepos(run, r.N)
	case node.Kind == store.KindReview, node.Kind == store.KindFix:
		names, err = changedNames(run, r)
	}
	if err != nil {
		return "", nil, err
	}
	return workingFolder(run, names)
}

// workingFolder returns the folder for one repo, or the run folder with every repo folder added for several.
func workingFolder(run store.Run, names []string) (string, []string, error) {
	switch len(names) {
	case 0:
		return run.Worktree, nil, nil
	case 1:
		rp := repoByName(run, names[0])
		if rp == nil {
			return "", nil, fmt.Errorf("repo %s is not in the run", names[0])
		}
		return rp.Worktree, nil, nil
	}
	var extra []string
	for _, name := range names {
		rp := repoByName(run, name)
		if rp == nil {
			return "", nil, fmt.Errorf("repo %s is not in the run", name)
		}
		extra = append(extra, rp.Worktree)
	}
	return run.Worktree, extra, nil
}

// roleOf returns the agent role of a node. A fix and a follow-up code node use the code role,
// because the agent package reads the prompt of a role from roles/<role>.md and there is no fix.md.
func roleOf(node store.Node) string {
	switch node.Kind {
	case store.KindQuestions:
		return "questions"
	case store.KindFact:
		return "fact"
	case store.KindExplore:
		return "explore"
	case store.KindSpec:
		return "spec"
	case store.KindModel:
		return "model"
	case store.KindAudit:
		return "audit"
	case store.KindLaws:
		return "laws"
	case store.KindPBT:
		return "pbt"
	case store.KindProof:
		return "proof"
	case store.KindPlan:
		return "plan"
	case store.KindReview:
		return "review"
	case store.KindCommit:
		return "commit"
	}
	return "code"
}

// modelRoleOf returns the row of the models file of a node, when it is not the row of its role. A fix node reads
// the prompt of the code role, and it has its own row for the model. A proof node has its own row from its second
// try on. Every other node returns "".
func modelRoleOf(node store.Node) string {
	switch {
	case node.Kind == store.KindFix:
		return rules.FixRole
	case node.Kind == store.KindProof && node.Tries > 0:
		return rules.ProofRetryRole
	}
	return ""
}

// bump sends a finished or waiting node back to the queue as a new run. The run counts as a try,
// so the output of the earlier run gets its own name. The notice rule applies to it.
func bump(run *store.Run, d *Deps, r *store.Round, id string) error {
	node := r.Node(id)
	node.Status = store.NodeWaiting
	node.Tries++
	node.Terminal = ""
	node.Nudged = false
	if err := clearOverride(*run, r.N, id); err != nil {
		return err
	}
	title, tries := node.Title, node.Tries
	if err := logLine(run, d, r.N, id, "notice", title+" runs again"); err != nil {
		return err
	}
	if isNotice(tries) {
		return logLine(run, d, r.N, id, "notice", fmt.Sprintf("%s counts %d tries", title, tries))
	}
	return nil
}

// runAgainAfterStop puts one node of a round back in the queue. It is for a round that stopped on a
// result, so that no node is stopped. A second mismatch runs the review again. Any other stop runs
// the node that ended last. The node goes back through bump, as a failed node does.
func runAgainAfterStop(run *store.Run, d *Deps, r *store.Round, reason string) error {
	// A round that waits for the approval of its laws has nothing to run again: the next tick compares the laws
	// with the approval again.
	if strings.HasPrefix(reason, approvalStop) {
		return nil
	}
	// A round stops for the vault only while no agent runs, so no work is lost: the next tick checks the vault
	// again and goes on.
	if strings.HasPrefix(reason, vaultStop) {
		return nil
	}
	// A round that stopped on the review loop runs the review again. No coordinator is asked at once, so the
	// must fixes of the last review are forgotten here.
	// A round that stopped for decisions has its fix done. The tests and the review of the other fixes wait for it,
	// so nothing runs again here: the next tick runs them. When the tests or the checks then fail in the same way, their
	// fix node gets one more run: the user asked to go on, and its rules or the code can be new.
	if strings.HasPrefix(reason, decisionsStop) {
		r.FixAgain = true
		return nil
	}
	if f, ok := failureStop(reason); ok {
		return goOnAfterFailure(*run, r, f)
	}
	if strings.HasPrefix(reason, fixLoopReason) {
		if r.Node("review") == nil {
			return fmt.Errorf("the round stopped on the review loop, but it has no review node")
		}
		st, err := loadFixLoop(*run, r.N)
		if err != nil {
			return err
		}
		st.LastMust = nil
		// The fingerprints belong to the fix before the stop. The resumed review starts a new loop.
		st.Before, st.After = "", ""
		// The resumed review reads every repo with changes, so no open must fix of the last review is lost.
		if err := os.Remove(reviewPrintsPath(*run, r.N)); err != nil && !os.IsNotExist(err) {
			return err
		}
		if err := writeJSON(fixLoopPath(*run, r.N), st); err != nil {
			return err
		}
		return bump(run, d, r, "review")
	}
	if strings.HasPrefix(reason, secondMismatchReason) {
		if r.Node("review") == nil {
			return fmt.Errorf("the round stopped on a second mismatch, but it has no review node")
		}
		return bump(run, d, r, "review")
	}
	last, err := lastEnded(*r)
	if err != nil {
		return err
	}
	if last == "" {
		return fmt.Errorf("the round stopped with no node that ended, so there is nothing to run again")
	}
	return bump(run, d, r, last)
}

// lastEnded returns the id of the node that ended last, or "" when no node has an end time.
func lastEnded(r store.Round) (string, error) {
	var last string
	var lastAt time.Time
	for _, n := range r.Nodes {
		if n.Ended == "" {
			continue
		}
		at, err := time.Parse(time.RFC3339, n.Ended)
		if err != nil {
			return "", fmt.Errorf("node %s has a bad end time %q: %w", n.ID, n.Ended, err)
		}
		if last == "" || at.After(lastAt) {
			last, lastAt = n.ID, at
		}
	}
	return last, nil
}

// addFix adds a fix node, or sends the existing fix node back to the queue. A fix node has no deps.
func addFix(run *store.Run, d *Deps, r *store.Round, id, task, law string) error {
	if r.Node(id) != nil {
		return bump(run, d, r, id)
	}
	n := newNode(id, store.StepExecute, store.KindFix, nil)
	n.Task = task
	n.Law = law
	n.Title = fixTitle(id)
	r.Upsert(n)
	return logLine(run, d, r.N, id, "notice", n.Title+" is added")
}

// fixTitle returns the plain title of a fix node.
func fixTitle(id string) string {
	switch id {
	case "fix-tests":
		return "Fix: failing tests"
	case "fix-checks":
		return "Fix: lint and type errors"
	case "fix-review":
		return "Fix: review findings"
	case conformRepairID:
		return "Fix: a conformance test"
	}
	return "Fix: code that the spec rejects"
}

// updateStep sets the round step to the step of the earliest node that is not done.
func updateStep(run *store.Run, d *Deps, r *store.Round) (bool, error) {
	next := r.Step
	if r.Status == store.RoundDone {
		next = store.StepDone
	} else {
		for _, step := range store.StepOrder {
			if anyNotDone(*r, step) {
				next = step
				break
			}
		}
	}
	if next == r.Step {
		return false, nil
	}
	r.Step = next
	return true, logLine(run, d, r.N, "", "step", string(next))
}

// anyNotDone reports whether a node of the step is not done.
func anyNotDone(r store.Round, step store.Step) bool {
	for _, n := range r.Nodes {
		if n.Step == step && n.Status != store.NodeDone {
			return true
		}
	}
	return false
}

// runningKindOK reports whether a node kind can be started by the driver as an agent.
func isProgram(kind store.NodeKind) bool {
	return kind == store.KindSetup || kind == store.KindTests || kind == store.KindChecks || kind == store.KindReport || kind == store.KindPublish
}

// runProgram runs a program node to its end: the setup, the tests, the checks, a publish, or the report.
func runProgram(run *store.Run, d *Deps, r *store.Round, id string) error {
	switch r.Node(id).Kind {
	case store.KindPublish:
		return runPublish(run, d, r, id)
	case store.KindSetup:
		return runSetup(run, d, r)
	case store.KindTests:
		return runTests(run, d, r)
	case store.KindChecks:
		return runChecks(run, d, r)
	}
	return runReport(run, d, r)
}

// exploreMode returns the explore mode of the round. A follow-up round is in mode auto, unless the follow-up asks
// for me. Round 1 has the mode of the run.
func exploreMode(run store.Run, r store.Round) string {
	if r.Followup != nil {
		if r.Followup.Explore == "me" || r.Followup.Explore == "skip" {
			return r.Followup.Explore
		}
		return "auto"
	}
	if run.Explore == "" {
		return "auto"
	}
	return run.Explore
}

// followupText returns the follow-up of a round, or nil for round 1.
func followupText(r store.Round) *tasks.FollowupText {
	if r.Followup == nil {
		return nil
	}
	return &tasks.FollowupText{Text: r.Followup.Text, Targets: r.Followup.Targets}
}

// oldSpecPath returns the old spec copy of an old run, or "" when the run has none.
func oldSpecPath(run store.Run) string {
	p := filepath.Join(run.Dir, "old-SPEC.md")
	if exists(p) {
		return p
	}
	return ""
}

// repoRef turns a run repo into a task repo reference.
func repoRef(rp store.Repo) tasks.RepoRef {
	return tasks.RepoRef{Name: rp.Name, Path: rp.Path, Worktree: rp.Worktree, Branch: rp.Branch, PR: rp.PR}
}

// repoRefs returns every repo of the run as a task repo reference.
func repoRefs(run store.Run) []tasks.RepoRef {
	out := make([]tasks.RepoRef, 0, len(run.Repos))
	for _, rp := range run.Repos {
		out = append(out, repoRef(rp))
	}
	return out
}

// repoCmds returns every repo of the run with its package manager.
func repoCmds(run store.Run, d *Deps) []tasks.RepoCmd {
	out := make([]tasks.RepoCmd, 0, len(run.Repos))
	for _, rp := range run.Repos {
		out = append(out, tasks.RepoCmd{RepoRef: repoRef(rp), PackageManager: gitx.PackageManager(rp.Worktree, d.PmOnPath)})
	}
	return out
}

// repoCmdsFor returns the named repos with their package managers, in run order.
func repoCmdsFor(run store.Run, d *Deps, names []string) ([]tasks.RepoCmd, error) {
	var out []tasks.RepoCmd
	for _, name := range names {
		rp := repoByName(run, name)
		if rp == nil {
			return nil, fmt.Errorf("repo %s is not in the run", name)
		}
		out = append(out, tasks.RepoCmd{RepoRef: repoRef(*rp), PackageManager: gitx.PackageManager(rp.Worktree, d.PmOnPath)})
	}
	return out, nil
}

// repoNames returns the names of every repo of the run.
func repoNames(run store.Run) []string {
	out := make([]string, 0, len(run.Repos))
	for _, rp := range run.Repos {
		out = append(out, rp.Name)
	}
	return out
}

// repoByName returns the run repo with the name, or nil.
func repoByName(run store.Run, name string) *store.Repo {
	for i := range run.Repos {
		if run.Repos[i].Name == name {
			return &run.Repos[i]
		}
	}
	return nil
}

// changedNames returns the repos that have uncommitted changes. A commit that is already in the branch
// is not a change of the round.
func changedNames(run store.Run, r store.Round) ([]string, error) {
	var names []string
	for _, rp := range run.Repos {
		dirty, err := gitx.Dirty(rp.Worktree)
		if err != nil {
			return nil, err
		}
		if len(dirty) > 0 {
			names = append(names, rp.Name)
		}
	}
	return names, nil
}

// failingRepos returns the repos whose test run failed in round n, in name order.
func failingRepos(run store.Run, n int) ([]string, error) {
	recs, err := readTests(run, n)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, name := range sortedKeys(recs) {
		if recs[name].failed() {
			out = append(out, name)
		}
	}
	return out, nil
}

// readTests reads tests.json of round n. A missing file is an empty result.
func readTests(run store.Run, n int) (map[string]testRecord, error) {
	text, err := readOptional(testsPath(run, n))
	if err != nil {
		return nil, err
	}
	recs := map[string]testRecord{}
	if text == "" {
		return recs, nil
	}
	if err := json.Unmarshal([]byte(text), &recs); err != nil {
		return nil, fmt.Errorf("parse tests.json of round %d: %w", n, err)
	}
	return recs, nil
}

// reviewPrintsPath returns review-prints.json of round n: the fingerprint of each repo at its last review.
func reviewPrintsPath(run store.Run, n int) string {
	return filepath.Join(run.RoundDir(n), "review-prints.json")
}

// reviewRepos returns the repos that the review reads, and saves their fingerprints for the next review.
func reviewRepos(run store.Run, r store.Round) ([]string, error) {
	names, err := changedNames(run, r)
	if err != nil {
		return nil, err
	}
	prints := map[string]string{}
	text, err := readOptional(reviewPrintsPath(run, r.N))
	if err != nil {
		return nil, err
	}
	if text != "" {
		if err := json.Unmarshal([]byte(text), &prints); err != nil {
			return nil, fmt.Errorf("parse review-prints.json of round %d: %w", r.N, err)
		}
	}
	st, err := loadFixLoop(run, r.N)
	if err != nil {
		return nil, err
	}
	now := map[string]string{}
	for _, name := range names {
		fp, _ := gitx.Fingerprint(repoByName(run, name).Worktree)
		now[name] = fp
	}
	return reviewNames(names, prints, now, st.LastMust), nil
}

// saveReviewPrints saves the fingerprint of each repo with changes when a review is done. A review try that failed
// saves nothing, so its next try reads the same repos.
func saveReviewPrints(run store.Run, r store.Round) error {
	names, err := changedNames(run, r)
	if err != nil {
		return err
	}
	prints := map[string]string{}
	for _, name := range names {
		fp, _ := gitx.Fingerprint(repoByName(run, name).Worktree)
		prints[name] = fp
	}
	return writeJSON(reviewPrintsPath(run, r.N), prints)
}

// reviewNames returns the repos that the review reads: the repos with changes, less those with the same fingerprint
// as at their last review and no open must fix. A must fix that names no repo with changes gives all repos, and so
// does a result with no repo.
func reviewNames(names []string, prints, now map[string]string, lastMust []string) []string {
	known := map[string]bool{}
	for _, name := range names {
		known[name] = true
	}
	open := map[string]bool{}
	for _, key := range lastMust {
		repo, _, _ := strings.Cut(key, "/")
		if !known[repo] {
			return names
		}
		open[repo] = true
	}
	var out []string
	for _, name := range names {
		if old, ok := prints[name]; ok && now[name] != "" && old == now[name] && !open[name] {
			continue
		}
		out = append(out, name)
	}
	if len(out) == 0 {
		return names
	}
	return out
}

// testResult summarizes the test results of round n for the review task.
func testResult(run store.Run, n int) (tasks.TestResult, error) {
	recs, err := readTests(run, n)
	if err != nil {
		return tasks.TestResult{}, err
	}
	var ran, reasons, paths []string
	for _, name := range sortedKeys(recs) {
		rec := recs[name]
		if rec.Ran {
			ran = append(ran, name)
			paths = append(paths, run.TestsPath(n, name))
		} else {
			reasons = append(reasons, name+": "+rec.Reason)
		}
	}
	res := tasks.TestResult{Status: "passed", Reason: strings.Join(reasons, "; "), OutputPaths: paths}
	if len(ran) == 0 {
		res.Status = "not run"
	}
	return res, nil
}

// lawsList reads laws.md. It returns the laws, the problems of the file, and an error for a read failure.
func lawsList(run store.Run) ([]judge.Law, []string, error) {
	laws, _, problems, err := lawsAndTests(run)
	return laws, problems, err
}

// lawsAndTests reads laws.md. It returns the laws, the test lines, the problems of the file, and an error for a read failure.
func lawsAndTests(run store.Run) ([]judge.Law, []judge.TestLine, []string, error) {
	text, err := readOptional(lawsMdPath(run))
	if err != nil {
		return nil, nil, nil, err
	}
	laws, tests, problems := judge.ParseLaws(text)
	_, bad := judge.ParseRisks(text)
	return laws, tests, append(problems, bad...), nil
}

// rulesMoved reports whether every rule of a law has a test line. A law with no rule recorded is not moved. A fact of
// the law is not looked at here: factPlaceProblems checks each fact.
func rulesMoved(rules []string, tests []judge.TestLine) bool {
	if len(rules) == 0 {
		return false
	}
	for _, rule := range rules {
		if judge.IsFactID(rule) {
			continue
		}
		if !slices.ContainsFunc(tests, func(t judge.TestLine) bool { return contains(t.IDs(), rule) }) {
			return false
		}
	}
	return true
}

// slugsOf returns the slugs of the laws, in list order.
func slugsOf(laws []judge.Law) []string {
	out := make([]string, 0, len(laws))
	for _, l := range laws {
		out = append(out, l.Slug)
	}
	return out
}

// lawTitle returns the title of a law, or its slug when the list has none.
func lawTitle(laws []judge.Law, slug string) string {
	for _, l := range laws {
		if l.Slug == slug {
			return l.Title
		}
	}
	return slug
}

// lawsMdPath returns the path of laws.md.
func lawsMdPath(run store.Run) string {
	return filepath.Join(run.LawsDir(), "laws.md")
}

// specBeforePath returns the copy of SPEC.md from the start of the explore node.
func specBeforePath(run store.Run, n int) string {
	return filepath.Join(run.RoundDir(n), "spec-before.md")
}

// lawsBeforePath returns the list of law slugs from the start of the laws node.
func lawsBeforePath(run store.Run, n int) string {
	return filepath.Join(run.RoundDir(n), "laws-before.json")
}

// lawsHashesPath returns the hashes that the laws node saved for the proof nodes.
func lawsHashesPath(run store.Run, n int) string {
	return filepath.Join(run.RoundDir(n), "laws-hashes.json")
}

// lawsRecord is the record that the laws node starts with: the rules of each law.
type lawsRecord struct {
	Rules map[string][]string `json:"rules"`
}

// lawsRecordPath returns the file with the rules of each law at the start of the laws node.
func lawsRecordPath(run store.Run, n int) string {
	return filepath.Join(run.RoundDir(n), "laws-limits-before.json")
}

// writeLawsBefore saves the law slugs and the rules of each law, as the laws node starts.
func writeLawsBefore(run store.Run, n int) error {
	laws, _, _, err := lawsAndTests(run)
	if err != nil {
		return err
	}
	if err := writeJSON(lawsBeforePath(run, n), slugsOf(laws)); err != nil {
		return err
	}
	return writeLawsRecord(run, n)
}

// writeLawsRecord saves the rules of each law, as they are on disk now.
func writeLawsRecord(run store.Run, n int) error {
	laws, _, _, err := lawsAndTests(run)
	if err != nil {
		return err
	}
	limits := lawsRecord{Rules: map[string][]string{}}
	for _, l := range laws {
		limits.Rules[l.Slug] = l.Rules
	}
	return writeJSON(lawsRecordPath(run, n), limits)
}

// ensureLawsRecord saves the record of the laws node when the round has none yet.
// A round from before the record existed gets it from the files on disk when its laws node starts again.
func ensureLawsRecord(run store.Run, n int) error {
	_, known, err := readLawsRecord(run, n)
	if err != nil || known {
		return err
	}
	return writeLawsRecord(run, n)
}

// readLawsRecord reads the rules that the laws node saved. The bool is false when the round has
// no record. A missing record is not an error.
func readLawsRecord(run store.Run, n int) (lawsRecord, bool, error) {
	var limits lawsRecord
	text, err := readOptional(lawsRecordPath(run, n))
	if err != nil {
		return limits, false, err
	}
	if text == "" {
		return limits, false, nil
	}
	if err := json.Unmarshal([]byte(text), &limits); err != nil {
		return limits, false, fmt.Errorf("parse laws-limits-before.json of round %d: %w", n, err)
	}
	return limits, true, nil
}

// readLawsBefore reads the law slugs from the start of the laws node. A missing file is an empty list.
func readLawsBefore(run store.Run, n int) ([]string, error) {
	text, err := readOptional(lawsBeforePath(run, n))
	if err != nil {
		return nil, err
	}
	if text == "" {
		return nil, nil
	}
	var slugs []string
	if err := json.Unmarshal([]byte(text), &slugs); err != nil {
		return nil, fmt.Errorf("parse laws-before.json of round %d: %w", n, err)
	}
	return slugs, nil
}

// readLawsHashes reads the hashes that the laws node saved. A missing file is an empty map.
func readLawsHashes(run store.Run, n int) (map[string]bendx.Hash, error) {
	text, err := readOptional(lawsHashesPath(run, n))
	if err != nil {
		return nil, err
	}
	hashes := map[string]bendx.Hash{}
	if text == "" {
		return hashes, nil
	}
	if err := json.Unmarshal([]byte(text), &hashes); err != nil {
		return nil, fmt.Errorf("parse laws-hashes.json of round %d: %w", n, err)
	}
	return hashes, nil
}

// clearOverride removes the change text of a node. It is for the next try of one failure only.
// A missing file is not an error.
func clearOverride(run store.Run, n int, id string) error {
	if err := os.Remove(overridePath(run, n, id)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove the change text of %s: %w", id, err)
	}
	return nil
}

// snapshotLawsSpec saves SPEC.md at the start of a laws try, so the check can see what the try changed.
func snapshotLawsSpec(run store.Run, n int) error {
	spec, err := readOptional(run.SpecPath())
	if err != nil {
		return err
	}
	return writeText(specBeforeLawsPath(run, n), spec)
}

// specBeforeLawsPath returns the copy of SPEC.md from the start of the laws try.
func specBeforeLawsPath(run store.Run, n int) string {
	return filepath.Join(run.RoundDir(n), "spec-before-laws.md")
}

// lawsDecisionProblem returns the problem text when the laws try changed or dropped a (user) decision.
// The spec is then restored from the copy of the laws try. It returns "" when every (user) decision is kept.
func lawsDecisionProblem(run store.Run, n int) (string, error) {
	before, err := readOptional(specBeforeLawsPath(run, n))
	if err != nil {
		return "", err
	}
	now, err := readOptional(run.SpecPath())
	if err != nil {
		return "", err
	}
	var problems []string
	for _, p := range judge.CheckSpec(before, now) {
		if strings.HasPrefix(p, "user decision ") {
			problems = append(problems, p)
		}
	}
	if len(problems) == 0 {
		return "", nil
	}
	if err := writeText(run.SpecPath(), before); err != nil {
		return "", err
	}
	return strings.Join(problems, "; "), nil
}

// archivePlan moves plan.impl.md of round n aside before a new try of the plan node.
// It is named with the try that wrote it, like the output of that try.
func archivePlan(run store.Run, n, tries int) error {
	src := run.PlanPath(n)
	if !exists(src) {
		return nil
	}
	dst := filepath.Join(run.RoundDir(n), fmt.Sprintf("plan.impl-t%d.md", tries))
	if err := os.Rename(src, dst); err != nil {
		return fmt.Errorf("archive the plan %s: %w", src, err)
	}
	return nil
}

// archiveResult moves result.md of a proof out of the way before the proof runs again.
func archiveResult(lawDir string, tries int) error {
	src := filepath.Join(lawDir, "result.md")
	if !exists(src) {
		return nil
	}
	return os.Rename(src, filepath.Join(lawDir, fmt.Sprintf("result-t%d.md", tries)))
}

// errorsByTry returns the error of each failed try of a node, read from the log of round n.
func errorsByTry(run store.Run, n int, node string) (map[int]string, error) {
	lines, err := store.ReadLog(run, n)
	if err != nil {
		return nil, err
	}
	out := map[int]string{}
	for _, l := range lines {
		if l.Node != node || l.Kind != "failed" {
			continue
		}
		head, msg, ok := strings.Cut(l.Text, ": ")
		if !ok {
			continue
		}
		try, err := strconv.Atoi(strings.TrimPrefix(head, "try "))
		if err != nil {
			continue
		}
		out[try] = msg
	}
	return out, nil
}

// newestPlan returns the newest plan.impl.md of rounds 1 to upTo, or "" when there is none.
func newestPlan(run store.Run, upTo int) string {
	return newestFile(run, upTo, run.PlanPath)
}

// newestFile returns the newest existing file of rounds 1 to upTo. pathOf gives the path of a round.
func newestFile(run store.Run, upTo int, pathOf func(int) string) string {
	for n := upTo; n >= 1; n-- {
		if p := pathOf(n); exists(p) {
			return p
		}
	}
	return ""
}

// newNode returns a waiting node with the given id, step, kind, and deps. The title is the default one of its kind.
func newNode(id string, step store.Step, kind store.NodeKind, deps []string) store.Node {
	if deps == nil {
		deps = []string{}
	}
	return store.Node{
		ID:        id,
		Step:      step,
		Kind:      kind,
		Title:     tasks.Title(string(kind), "", "", "", "", ""),
		Status:    store.NodeWaiting,
		Deps:      deps,
		Decisions: []store.Decision{},
	}
}

// addDep adds a dep to a node, once.
func addDep(n *store.Node, dep string) {
	if !contains(n.Deps, dep) {
		n.Deps = append(n.Deps, dep)
	}
}

// addDepTo adds a dep to the node with the id.
func addDepTo(r *store.Round, id, dep string) error {
	n := r.Node(id)
	if n == nil {
		return fmt.Errorf("round %d has no node %s", r.N, id)
	}
	addDep(n, dep)
	return nil
}

// depsDone reports whether every dep is a done node of the round.
func depsDone(r store.Round, deps []string) bool {
	for _, dep := range deps {
		n := r.Node(dep)
		if n == nil || n.Status != store.NodeDone {
			return false
		}
	}
	return true
}

// hasKind reports whether the round has a node of the kind.
func hasKind(r store.Round, kind store.NodeKind) bool {
	for _, n := range r.Nodes {
		if n.Kind == kind {
			return true
		}
	}
	return false
}

// codeIDs returns the ids of the code nodes of the round, in node order.
func codeIDs(r store.Round) []string {
	var ids []string
	for _, n := range r.Nodes {
		if n.Kind == store.KindCode {
			ids = append(ids, n.ID)
		}
	}
	return ids
}

// anyOpenProof reports whether a proof node is not done.
func anyOpenProof(r store.Round) bool {
	for _, n := range r.Nodes {
		if n.Kind == store.KindProof && n.Status != store.NodeDone {
			return true
		}
	}
	return false
}

// proofIDs returns the ids of the proof nodes of the round.
func proofIDs(r store.Round) []string {
	var ids []string
	for _, n := range r.Nodes {
		if n.Kind == store.KindProof {
			ids = append(ids, n.ID)
		}
	}
	return ids
}

// hasVerdict reports whether a text has a VERDICT line.
func hasVerdict(text string) bool {
	_, ok := judge.LastLabel(text, "VERDICT")
	return ok
}

// lastValue returns the value of the last line with the label, or "".
func lastValue(text, label string) string {
	v, _ := judge.LastLabel(text, label)
	return v
}

// firstLine returns the first non-empty line of a text, trimmed.
func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(line)
}

// contains reports whether the list has the item.
func contains(list []string, item string) bool {
	for _, x := range list {
		if x == item {
			return true
		}
	}
	return false
}

// sortedKeys returns the keys of a map in order.
func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// readOptional returns the text of a file, or "" when the file does not exist.
func readOptional(path string) (string, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	return string(data), nil
}

// exists reports whether a path exists.
func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// writeText writes text to a file and creates its folder first.
func writeText(path, text string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create folder for %s: %w", path, err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// writeJSON writes a value as indented JSON with a final newline.
func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("encode %s: %w", path, err)
	}
	return writeText(path, string(data)+"\n")
}
