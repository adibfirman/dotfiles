package drive

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"

	"forge/internal/coord"
	"forge/internal/gitx"
	"forge/internal/judge"
	"forge/internal/store"
)

// testRecord is the result of the tests of one repo. The records of a round are saved in tests.json.
type testRecord struct {
	Command string `json:"command"`
	Ran     bool   `json:"ran"`
	OK      bool   `json:"ok"`
	Reason  string `json:"reason"`
	// Fingerprint is the fingerprint of the worktree when the tests ran.
	Fingerprint string `json:"fingerprint,omitempty"`
	// OutputPrint is a hash of the test output, from outputPrint. It tells a new failure from the same one.
	OutputPrint string `json:"outputPrint,omitempty"`
}

// failed reports whether the tests of the repo ran and failed.
func (rec testRecord) failed() bool {
	return rec.Ran && !rec.OK
}

// testsPath returns tests.json of round n.
func testsPath(run store.Run, n int) string {
	return filepath.Join(run.RoundDir(n), "tests.json")
}

// testJob is the work of one repo in a test run: the test command and its files.
type testJob struct {
	rp          store.Repo
	hint        string
	test        string
	testReason  string
	testKey     string
	testFiles   []string
	config      bool
	fingerprint string
}

// jobResult is the result of one test job. missing means that a program of the test command could not start.
type jobResult struct {
	job     testJob
	rec     testRecord
	missing bool
	err     error
}

// runTests runs the tests of each repo with changes, and saves tests.json. A repo with no change since its last passing
// run is not run again. The repos run at the same time, and each test run waits for a ci slot of the machine-wide
// queue. A failed run goes to the fix-tests node, and the tests wait for that fix. See fixOrAsk.
func runTests(run *store.Run, d *Deps, r *store.Round) error {
	// At each test run the tables and the conformance tests are the ones of the program.
	if err := prepareConformance(run, d, r); err != nil {
		return err
	}
	planText, err := readOptional(newestPlan(*run, r.N))
	if err != nil {
		return err
	}
	plan, _ := judge.ParsePlan(planText)
	names, err := changedNames(*run, *r)
	if err != nil {
		return err
	}
	prev, err := readTests(*run, r.N)
	if err != nil {
		return err
	}
	cache, err := loadCommandCache(*run, r.N)
	if err != nil {
		return err
	}
	if err := logLine(run, d, r.N, "tests", "notice", "the tests start: "+orNone(strings.Join(names, ", "))); err != nil {
		return err
	}
	recs := map[string]testRecord{}
	var jobs []testJob
	for _, name := range names {
		rp := repoByName(*run, name)
		if why := setupFailure(*run, r.N, name); why != "" {
			recs[name] = testRecord{Reason: "setup failed: " + why}
			continue
		}
		// The fingerprint of the worktree does not cover the tables and the conformance tests, which git ignores.
		fp, _ := gitx.Fingerprint(rp.Worktree)
		if fp != "" {
			cp, err := conformPrint(*run, r.N, *rp)
			if err != nil {
				return err
			}
			fp += "|" + cp
		}
		if old, ok := prev[name]; ok && fp != "" && old.Fingerprint == fp && old.Ran && !old.failed() {
			recs[name] = old
			if err := logLine(run, d, r.N, "tests", "notice", name+": no change since the last passing run, so the tests do not run again"); err != nil {
				return err
			}
			continue
		}
		job, err := planTestJob(*run, d, r.N, *rp, strings.TrimSpace(plan.TestCommands[name]), cache)
		if err != nil {
			return err
		}
		job.fingerprint = fp
		jobs = append(jobs, job)
	}
	for _, res := range runTestJobs(run, d, r.N, jobs) {
		if res.err != nil {
			return res.err
		}
		rec := res.rec
		name := res.job.rp.Name
		if res.missing {
			// A program of the test command could not start. That is not a fault of the code: the coordinator gets one
			// more ask, and a second miss stops the round.
			delete(cache, res.job.testKey)
			again, why := "", "the command comes from the config file"
			if !res.job.config {
				again, why = testCommandAgain(*run, d, r.N, res.job.rp, res.job.hint, res.job.testFiles, res.job.test)
			}
			if again == "" {
				return stopRound(run, d, r, fmt.Sprintf("the test command of %s could not start (%s): %s", name, res.job.test, why))
			}
			ok, err := gitx.RunTests(res.job.rp.Worktree, again, d.AgentPath, run.TestsPath(r.N, name), d.timeout(), "FORGE_RUN="+run.Dir)
			if err != nil {
				return err
			}
			if out, _ := readOptional(run.TestsPath(r.N, name)); !ok && commandMissing(out) {
				return stopRound(run, d, r, fmt.Sprintf("the test command of %s could not start: %s", name, again))
			}
			rec.Command, rec.Ran, rec.OK, rec.Reason = again, true, ok, ""
			rec.OutputPrint = outputPrint(run.TestsPath(r.N, name))
		}
		if rec.Ran && res.job.testKey != "" {
			cache[res.job.testKey] = rec.Command
		}
		recs[name] = rec
	}
	if err := saveCommandCache(*run, r.N, cache); err != nil {
		return err
	}
	if err := writeJSON(testsPath(*run, r.N), recs); err != nil {
		return err
	}
	if err := writeTestsOut(*run, r.N, names, recs); err != nil {
		return err
	}
	var failing []string
	for _, name := range sortedKeys(recs) {
		if recs[name].failed() {
			failing = append(failing, name)
		}
	}
	// A plain resume after a stop for the user asks for one more run of a fix node. The first failure uses the ask up:
	// it can be the failure of the checks, which run after the tests.
	fixAgain := r.FixAgain
	if len(failing) > 0 || r.Node("checks") == nil {
		r.FixAgain = false
	}
	if len(failing) > 0 {
		// A repo that fails again in the same way, with no file changed since its last failed run: the fix changed nothing,
		// and this run already ruled out a flaky test. A fix that changed only ignored files, such as generated code, can
		// change the failure: then it is another failure.
		same := slices.ContainsFunc(failing, func(name string) bool {
			old, now := prev[name], recs[name]
			return old.failed() && old.Fingerprint != "" && old.Fingerprint == now.Fingerprint && old.OutputPrint == now.OutputPrint
		})
		return fixOrAsk(run, d, r, programFailure{
			node: "tests", fix: "fix-tests", cause: causeTests, what: "the tests of " + strings.Join(failing, ", "),
			read: run.TestsOutPath(r.N), same: same, fixAgain: fixAgain,
		})
	}
	node := r.Node("tests")
	node.Status = store.NodeDone
	node.Summary = "the tests passed or did not run"
	node.Ended = d.stamp()
	return logLine(run, d, r.N, "tests", "done", node.Title)
}

// planTestJob chooses the test command of one repo. A command from the cache of the round is used again with no
// coordinator call. The test command gets the test files and the .go files of the round, and its conformance tests.
// With none of them, the repo has no test run.
func planTestJob(run store.Run, d *Deps, n int, rp store.Repo, hint string, cache commandCache) (testJob, error) {
	job := testJob{rp: rp, hint: hint}
	dirty, err := gitx.Dirty(rp.Worktree)
	if err != nil {
		return job, err
	}
	changed := existingFiles(rp.Worktree, dirty)
	// Git ignores a conformance test, so it is not in the list of changed files. The program adds it, and the test
	// command runs it too.
	hidden, err := repoConformTests(run, n, rp.Name)
	if err != nil {
		return job, err
	}
	job.testFiles = append(testFiles(changed), hidden...)
	// The config command is the user's own and runs as written.
	if cmd := gitx.ConfigTestCommand(run.Main, rp.Folder()); cmd != "" {
		job.test, job.config = cmd, true
	} else if len(job.testFiles) == 0 {
		job.testReason = "the round changed no test file"
	} else {
		job.testKey = cacheKey("test", rp.Name, job.testFiles)
		if cmd, ok := cache[job.testKey]; ok {
			job.test = cmd
		} else {
			job.test, job.testReason = testCommandFor(run, d, n, rp, hint, job.testFiles)
		}
	}
	return job, nil
}

// testCommandAgain asks the coordinator once more for the test command of one repo, after the last command could not
// start. It returns "" and the reason when the coordinator gives no command that may run.
func testCommandAgain(run store.Run, d *Deps, n int, rp store.Repo, hint string, files []string, last string) (string, string) {
	ask := coord.CommandInput{
		RunDir: run.Dir, Kind: "test", Repo: rp.Name, Worktree: rp.Worktree, PlanPath: newestPlan(run, n), Hint: hint, Changed: files,
		Refused: "the command could not start: a program of it was not found", Last: last,
	}
	answer := d.Coord.Command(context.Background(), ask)
	if answer.Fallback || answer.Command == "" {
		return "", orNone(answer.Reason)
	}
	if why := commandRefusal(run, d, rp, answer.Command); why != "" {
		return "", why
	}
	return answer.Command, ""
}

// runTestJobs runs the jobs at the same time and returns their results in job order. Log lines are written one at
// a time.
func runTestJobs(run *store.Run, d *Deps, n int, jobs []testJob) []jobResult {
	var mu sync.Mutex
	logf := func(text string) {
		mu.Lock()
		defer mu.Unlock()
		_ = logLine(run, d, n, "tests", "notice", text)
	}
	results := make([]jobResult, len(jobs))
	var wg sync.WaitGroup
	for i, job := range jobs {
		wg.Add(1)
		go func(i int, job testJob) {
			defer wg.Done()
			results[i] = runTestJob(*run, d, n, job, logf)
		}(i, job)
	}
	wg.Wait()
	return results
}

// runTestJob runs the tests of one repo.
func runTestJob(run store.Run, d *Deps, n int, job testJob, logf func(string)) jobResult {
	name := job.rp.Name
	res := jobResult{job: job, rec: testRecord{Reason: job.testReason, Fingerprint: job.fingerprint}}
	if job.test == "" {
		return res
	}
	start := d.now()
	logf(name + ": the tests start: " + job.test)
	ok, err := gitx.RunTests(job.rp.Worktree, job.test, d.AgentPath, run.TestsPath(n, name), d.timeout(), "FORGE_RUN="+run.Dir)
	if err != nil {
		res.err = err
	} else if text, _ := readOptional(run.TestsPath(n, name)); !ok && commandMissing(text) {
		res.missing = true
		res.rec.Reason = "the test command could not start: " + job.test
	} else {
		res.rec.Command, res.rec.Ran, res.rec.OK = job.test, true, ok
		res.rec.OutputPrint = outputPrint(run.TestsPath(n, name))
	}
	logf(fmt.Sprintf("%s: the tests %s in %ds", name, resultWord(res.rec.Ran, res.rec.OK), int(d.now().Sub(start).Seconds())))
	return res
}

// printNoiseRe matches what changes from run to run in a test output: a color code, a hex address, or a number.
var printNoiseRe = regexp.MustCompile("\x1b\\[[0-9;]*m|0x[0-9a-fA-F]+|[0-9]+")

// outputPrint returns a hash of a test output that stays the same when the same tests fail in the same way: color
// codes, addresses, and numbers are replaced, and the lines are sorted. A missing or empty file gives "".
func outputPrint(path string) string {
	text, err := readOptional(path)
	if err != nil || text == "" {
		return ""
	}
	lines := strings.Split(printNoiseRe.ReplaceAllString(text, "#"), "\n")
	sort.Strings(lines)
	h := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(h[:8])
}

// resultWord returns passed, failed, or did not run.
func resultWord(ran, ok bool) string {
	switch {
	case ran && ok:
		return "passed"
	case ran:
		return "failed"
	}
	return "did not run"
}

// testsOutLines is how many lines of a test output the tests file shows.
const testsOutLines = 60

// writeTestsOut writes out/tests.md of round n. For each repo with changes it gives the command, the result, and the
// last lines of the output of the run. With no repo to test, it says so.
func writeTestsOut(run store.Run, n int, names []string, recs map[string]testRecord) error {
	if len(names) == 0 {
		return writeText(run.TestsOutPath(n), "No repo has changes to test.\n")
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Tests of round %d\n", n)
	for _, name := range names {
		rec := recs[name]
		fmt.Fprintf(&b, "\n## %s\n", name)
		fmt.Fprintf(&b, "Command: %s\n", orNone(rec.Command))
		fmt.Fprintf(&b, "Result: %s\n", testResultWord(rec))
		if rec.Ran {
			if err := writeTail(&b, run.TestsPath(n, name)); err != nil {
				return err
			}
		}
	}
	return writeText(run.TestsOutPath(n), b.String())
}

// writeTail writes the last lines of an output file in a code fence.
func writeTail(b *strings.Builder, path string) error {
	out, err := readOptional(path)
	if err != nil {
		return err
	}
	tail := judge.Tail(out, testsOutLines)
	fence := fenceFor(tail)
	fmt.Fprintf(b, "\n%stext\n%s\n%s\n", fence, tail, fence)
	return nil
}

// fenceFor returns a code fence for text: at least 3 backticks, and one more than the longest run of backticks
// in the text, so a line of the text cannot close the fence.
func fenceFor(text string) string {
	longest, run := 0, 0
	for _, c := range text {
		if c != '`' {
			run = 0
			continue
		}
		run++
		longest = max(longest, run)
	}
	return strings.Repeat("`", max(3, longest+1))
}

// testResultWord returns the result of one repo test run in plain words: passed, failed, or not run with the reason.
func testResultWord(rec testRecord) string {
	switch {
	case rec.Ran && rec.OK:
		return "passed"
	case rec.Ran:
		return "failed"
	}
	return "not run: " + rec.Reason
}

// planBlockedWords are the first words that a plan test command may not have. Each one reaches outside the repo.
var planBlockedWords = map[string]bool{
	"forge": true, "hc": true, "herdr": true, "git": true, "gh": true,
	"curl": true, "wget": true, "sudo": true, "rm": true, "env": true,
}

// runReport writes report.md, marks the report done, sends the vault note, and ends the round.
func runReport(run *store.Run, d *Deps, r *store.Round) error {
	if err := writeText(run.ReportPath(r.N), buildReport(*run, *r)); err != nil {
		return err
	}
	node := r.Node("report")
	node.Status = store.NodeDone
	node.Summary = "the report is written"
	node.Ended = d.stamp()
	if err := logLine(run, d, r.N, "report", "done", node.Title); err != nil {
		return err
	}
	if err := sendVaultNote(run, d, r.N); err != nil {
		return err
	}
	r.Status = store.RoundDone
	r.Step = store.StepDone
	return logLine(run, d, r.N, "", "round", fmt.Sprintf("round %d is done", r.N))
}

// WriteStopReport writes report.md for a round. A stopped round puts its reason first.
func WriteStopReport(run store.Run, r store.Round) error {
	return writeText(run.ReportPath(r.N), buildReport(run, r))
}

// buildReport returns the text of report.md. The sections are in the order of SPEC.md, with the
// stop reason first when the round stopped. A git error is written into its section, so the report is always written.
func buildReport(run store.Run, r store.Round) string {
	var b strings.Builder
	if r.Status == store.RoundStopped {
		fmt.Fprintf(&b, "## Stopped\n%s\n\n", r.StopReason)
	}
	// The proof gaps appear only when the round has one.
	if gaps := proofGapLines(run, r); len(gaps) > 0 {
		writeSection(&b, "Proof gaps", gaps)
	}
	// The conformance gaps appear only when the plan has one.
	if gaps := conformGapLines(run, r.N); len(gaps) > 0 {
		writeSection(&b, "Conformance gaps", gaps)
	}
	// The conformance repairs appear only when the round repaired the code of a conformance test.
	if repairs := conformRepairLines(run, r); len(repairs) > 0 {
		writeSection(&b, "Conformance repairs", repairs)
	}
	// The tests section appears only when a repo was not run.
	if notRun := testsNotRun(run, r.N); len(notRun) > 0 {
		writeSection(&b, "Tests not run", notRun)
	}
	// The checks section appears only when a check did not run, or failed with old errors.
	if checks := checksToReport(run, r); len(checks) > 0 {
		writeSection(&b, "Lint and type check", checks)
	}
	// The risks section appears only when the user accepted a risk.
	if risks := acceptedRiskLines(run); len(risks) > 0 {
		writeSection(&b, "Accepted risks", risks)
	}
	writeSection(&b, "What changed", whatChanged(run, r))
	// The published section appears only when the round has a publish node.
	if lines := publishLines(r); len(lines) > 0 {
		writeSection(&b, "Published", lines)
	}
	writeSection(&b, "Proofs", proofLines(run, r))
	writeCover(&b, run, r)
	writeSection(&b, "Coordinator decisions", decisionLines(r))
	// The Steps for you section is left out when no step is left for the user.
	if steps := stepsForYou(run, r); len(steps) > 0 {
		writeSection(&b, "Steps for you", steps)
	}
	return b.String()
}

// writeSection writes one section with its items. An empty section says none.
func writeSection(b *strings.Builder, title string, items []string) {
	fmt.Fprintf(b, "## %s\n", title)
	if len(items) == 0 {
		b.WriteString("- none\n")
	}
	for _, it := range items {
		fmt.Fprintf(b, "- %s\n", it)
	}
	b.WriteString("\n")
}

// proofGapLines returns one line for each proof gap of the round: the slug, the title, and the reason. A round that
// ran no prove step has no proof node: there, a law with no proof that holds now is a gap, and its line says that
// the round ran no proof for it. A list that cannot be read gives the gaps of the nodes.
func proofGapLines(run store.Run, r store.Round) []string {
	var out []string
	inRound := map[string]bool{}
	for _, n := range r.Nodes {
		if n.Kind != store.KindProof {
			continue
		}
		inRound[n.Law] = true
		if n.Gap {
			out = append(out, fmt.Sprintf("%s, %s: %s", n.Law, n.Title, strings.TrimPrefix(n.Summary, "proof gap: ")))
		}
	}
	slugs, err := proofGapSlugs(run, r)
	if err != nil {
		return out
	}
	// A gap that an earlier round recorded for the same model and the same law has its reason.
	gaps, err := store.LoadGaps(run)
	if err != nil {
		gaps = nil
	}
	for _, slug := range slugs {
		if inRound[slug] {
			continue
		}
		if gap, ok := keptProofGap(run, gaps, slug); ok {
			out = append(out, fmt.Sprintf("%s: %s (a proof gap from round %d, and this round ran no proof)", slug, gap.Reason, gap.Round))
			continue
		}
		out = append(out, fmt.Sprintf("%s: the law has no proof for the model and the law as they are now, and this round ran no proof for it", slug))
	}
	return out
}

// conformGapLines returns one line for each conformance gap of the newest plan up to round n: the def, the repo,
// and the reason of the plan. No test compares the code of such an operation with the model. A plan that cannot be
// read gives its error as the one line, so the report is always written.
func conformGapLines(run store.Run, n int) []string {
	gaps, err := conformGaps(run, n)
	if err != nil {
		return []string{"cannot read the conformance gaps of the plan: " + err.Error()}
	}
	var out []string
	for _, cl := range gaps {
		out = append(out, fmt.Sprintf("%s, repo %s: no conformance test. %s", cl.Def, cl.Repo, cl.Gap))
	}
	return out
}

// writeCover writes the section ## What the proofs cover. Each law shows the code that the last review
// of the round names for it. A law with no such line shows "not named", as in a round from before this check.
func writeCover(b *strings.Builder, run store.Run, r store.Round) {
	laws, _, err := lawsList(run)
	b.WriteString("## What the proofs cover\n")
	switch {
	case err != nil:
		fmt.Fprintf(b, "- could not read laws.md: %s\n", err.Error())
	case len(laws) == 0:
		b.WriteString("This run has no law.\n")
	default:
		b.WriteString("- A law is proved on a small model of the rules, for every order of the events in that model. The proof does not read the code.\n")
		b.WriteString("- The review names the code that keeps each law:\n")
		text, readErr := readOptional(run.OutPath(r.N, "review"))
		if readErr != nil {
			text = ""
		}
		rv, _ := judge.ParseReview(text)
		gaps := map[string]bool{}
		// A list that cannot be read leaves the map empty: the report is always written.
		gapSlugs, _ := proofGapSlugs(run, r)
		for _, slug := range gapSlugs {
			gaps[slug] = true
		}
		for _, l := range laws {
			name := l.Slug
			if l.Class != "" {
				name += " (" + l.Class + ")"
			} else if l.Sec {
				name += " (SEC)"
			}
			site, ok := rv.Laws[l.Slug]
			var where string
			switch {
			case !ok:
				where = "not named"
			case site.None && len(site.KeptBy) > 0:
				where = "kept by " + strings.Join(site.KeptBy, " and ") + ", not by code"
			case site.None:
				where = "none"
			default:
				where = fmt.Sprintf("%s:%d", site.File, site.Line)
			}
			if gaps[l.Slug] {
				where = "proof gap, " + where
			}
			fmt.Fprintf(b, "  - %s: %s\n", name, where)
		}
	}
	b.WriteString("- A test line is checked by the tests of the plan, not by a proof.\n")
	b.WriteString("- Behaviour that the spec does not name has no proof and no test line.\n\n")
}

// testsNotRun lists the repos whose tests did not run, with the reason.
func testsNotRun(run store.Run, n int) []string {
	recs, err := readTests(run, n)
	if err != nil {
		return []string{"could not read tests.json: " + err.Error()}
	}
	var out []string
	for _, name := range sortedKeys(recs) {
		if !recs[name].Ran {
			out = append(out, name+": "+recs[name].Reason)
		}
	}
	return out
}

// whatChanged lists the commits and the changed files of each repo, from the commit nodes of the round.
// A commit node lists the commits from its start HEAD to its HEAD after it, so a foreign commit made
// before the node is not listed. A repo with no commit node lists none.
func whatChanged(run store.Run, r store.Round) []string {
	var out []string
	for _, rp := range run.Repos {
		var commits, files []string
		failed := false
		for _, n := range r.Nodes {
			if n.Kind != store.KindCommit || n.Repo != rp.Name {
				continue
			}
			c, f, err := nodeChanges(run, r, rp, n)
			if err != nil {
				out = append(out, fmt.Sprintf("%s: could not read the changes: %v", rp.Name, err))
				failed = true
				break
			}
			commits = append(commits, c...)
			files = append(files, f...)
		}
		if failed {
			continue
		}
		out = append(out, rp.Name+" commits: "+orNone(strings.Join(commits, "; ")))
		out = append(out, rp.Name+" files: "+orNone(strings.Join(files, ", ")))
	}
	return out
}

// nodeChanges returns the commit lines and the changed files of one commit node. The range is the start HEAD
// of the node to its HEAD after it. A round from before the start HEAD file existed uses its base commit.
// A node that did not finish has no HEAD-after file, so its range ends at the current HEAD.
func nodeChanges(run store.Run, r store.Round, rp store.Repo, node store.Node) ([]string, []string, error) {
	start, err := readOptional(commitStartHeadPath(run, r.N, node.ID))
	if err != nil {
		return nil, nil, err
	}
	start = strings.TrimSpace(start)
	if start == "" {
		return baseChanges(rp, r.BaseCommits[rp.Name])
	}
	end, err := readOptional(commitAfterHeadPath(run, r.N, node.ID))
	if err != nil {
		return nil, nil, err
	}
	end = strings.TrimSpace(end)
	if end == "" {
		end = "HEAD"
	}
	log, err := gitx.Git(rp.Worktree, "log", "--oneline", start+".."+end)
	if err != nil {
		return nil, nil, fmt.Errorf("could not read the commits: %w", err)
	}
	diff, err := gitx.Git(rp.Worktree, "diff", "--name-only", start, end)
	if err != nil {
		return nil, nil, fmt.Errorf("could not read the files: %w", err)
	}
	return splitLines(log), splitLines(diff), nil
}

// baseChanges returns the commits since the base commit and the files changed since it. It is the
// fallback for a round that has no start HEAD file.
func baseChanges(rp store.Repo, base string) ([]string, []string, error) {
	if base == "" {
		return nil, nil, fmt.Errorf("no base commit")
	}
	log, err := gitx.Git(rp.Worktree, "log", "--oneline", base+"..HEAD")
	if err != nil {
		return nil, nil, fmt.Errorf("could not read the commits: %w", err)
	}
	files, err := gitx.ChangedSince(rp.Worktree, base)
	if err != nil {
		return nil, nil, fmt.Errorf("could not read the files: %w", err)
	}
	return splitLines(log), files, nil
}

// splitLines returns the non-empty lines of text, trimmed.
func splitLines(text string) []string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	return out
}

// proofLines lists each law of the list with its proof result. A proof gap of the round is listed as a gap, also
// when proved.json still has the proof of an older version of the model or the law.
func proofLines(run store.Run, r store.Round) []string {
	laws, _, err := lawsList(run)
	if err != nil {
		return []string{"could not read laws.md: " + err.Error()}
	}
	proved, err := store.LoadProved(run)
	if err != nil {
		return []string{"could not read proved.json: " + err.Error()}
	}
	gaps, err := proofGapSlugs(run, r)
	if err != nil {
		return []string{"could not read the proof gaps: " + err.Error()}
	}
	var out []string
	for _, l := range laws {
		p, ok := proved[l.Slug]
		result := "not proved"
		switch {
		case contains(gaps, l.Slug) && ok:
			result = fmt.Sprintf("proof gap (an older version was proved in round %d)", p.Round)
		case contains(gaps, l.Slug):
			result = "proof gap"
		case ok:
			result = fmt.Sprintf("proved in round %d", p.Round)
		}
		out = append(out, fmt.Sprintf("%s (%s): %s", l.Slug, l.Title, result))
	}
	return out
}

// decisionLines lists each coordinator decision of each node of the round.
func decisionLines(r store.Round) []string {
	var out []string
	for _, n := range r.Nodes {
		for _, d := range n.Decisions {
			out = append(out, fmt.Sprintf("%s, try %d: %s: %s", n.Title, d.Try, d.Kind, d.Reason))
		}
	}
	return out
}

// stepsForYou collects the Steps for you items of the newest output of each node, without duplicates.
func stepsForYou(run store.Run, r store.Round) []string {
	seen := map[string]bool{}
	var out []string
	for _, n := range r.Nodes {
		text, err := readOptional(outputOf(run, r.N, n))
		if err != nil {
			out = append(out, fmt.Sprintf("%s: could not read the output: %v", n.Title, err))
			continue
		}
		for _, item := range judge.StepsForYou(text) {
			if isNoneItem(item) {
				continue
			}
			if !seen[item] {
				seen[item] = true
				out = append(out, item)
			}
		}
	}
	return out
}

// isNoneItem reports whether a Steps for you item only says none, in any case, with or without a final period.
func isNoneItem(item string) bool {
	return strings.EqualFold(strings.TrimSuffix(strings.TrimSpace(item), "."), "none")
}

// orNone returns s, or "none" when s is empty.
func orNone(s string) string {
	if s == "" {
		return "none"
	}
	return s
}
