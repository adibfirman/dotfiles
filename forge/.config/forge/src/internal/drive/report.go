package drive

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"

	"forge/internal/coord"
	"forge/internal/gitx"
	"forge/internal/judge"
	"forge/internal/slot"
	"forge/internal/store"
)

// testRecord is the result of the tests and the check of one repo. The records of a round are saved in tests.json.
type testRecord struct {
	Command string `json:"command"`
	Ran     bool   `json:"ran"`
	OK      bool   `json:"ok"`
	Reason  string `json:"reason"`
	// Check is the check command: the lint and the type check of the changed files.
	Check       string `json:"check,omitempty"`
	CheckRan    bool   `json:"checkRan,omitempty"`
	CheckOK     bool   `json:"checkOK,omitempty"`
	CheckReason string `json:"checkReason,omitempty"`
	// Fingerprint is the fingerprint of the worktree when the tests and the check ran.
	Fingerprint string `json:"fingerprint,omitempty"`
}

// failed reports whether the tests or the check of the repo ran and failed.
func (rec testRecord) failed() bool {
	return (rec.Ran && !rec.OK) || (rec.CheckRan && !rec.CheckOK)
}

// testsPath returns tests.json of round n.
func testsPath(run store.Run, n int) string {
	return filepath.Join(run.RoundDir(n), "tests.json")
}

// testJob is the work of one repo in a test run: the test command, the check command, and their files.
type testJob struct {
	rp          store.Repo
	hint        string
	test        string
	testReason  string
	testKey     string
	testFiles   []string
	config      bool
	check       string
	checkReason string
	checkKey    string
	checkFiles  []string
	fingerprint string
	// checkFirst runs the check before the tests, and the tests only when the check did not fail.
	checkFirst bool
}

// jobResult is the result of one test job. missing means that a program of the test command could not start.
type jobResult struct {
	job     testJob
	rec     testRecord
	missing bool
	err     error
}

// runTests runs the tests and the check of each repo with changes, and saves tests.json. A repo with no change since
// its last passing run is not run again. The repos run at the same time: each test run waits for a ci slot of the
// machine-wide queue and each check for a medium slot, so a check can run next to a test. A failed run adds the
// fix-tests node, and the tests wait for that fix.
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
	if err := logLine(run, d, r.N, "tests", "notice", "the tests and the checks start: "+orNone(strings.Join(names, ", "))); err != nil {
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
			if err := logLine(run, d, r.N, "tests", "notice", name+": no change since the last passing run, so the tests and the check do not run again"); err != nil {
				return err
			}
			continue
		}
		job, err := planTestJob(*run, d, r.N, *rp, strings.TrimSpace(plan.TestCommands[name]), cache)
		if err != nil {
			return err
		}
		job.fingerprint = fp
		// The last run failed only on the check. A check is fast, so the tests wait for it.
		if old, ok := prev[name]; ok && old.CheckRan && !old.CheckOK && !(old.Ran && !old.OK) {
			job.checkFirst = true
		}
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
		}
		if rec.Ran && res.job.testKey != "" {
			cache[res.job.testKey] = rec.Command
		}
		if rec.CheckRan && res.job.checkKey != "" {
			cache[res.job.checkKey] = rec.Check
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
	if len(failing) > 0 {
		// A repo that fails again with no file changed since its last failed run gets no new fix: the fix changed
		// nothing, and this run already ruled out a flaky test.
		for _, name := range failing {
			if old, ok := prev[name]; ok && old.failed() && old.Fingerprint != "" && old.Fingerprint == recs[name].Fingerprint {
				return stopRound(run, d, r, fmt.Sprintf("the tests or the check of %s still fail, and no file changed since the last failed run. Read %s", name, run.TestsOutPath(r.N)))
			}
		}
		if err := logLine(run, d, r.N, "tests", "failed", "the tests or the checks failed in "+strings.Join(failing, ", ")); err != nil {
			return err
		}
		if err := addFix(run, d, r, "fix-tests", "tests", ""); err != nil {
			return err
		}
		node := r.Node("tests")
		node.Status = store.NodeWaiting
		addDep(node, "fix-tests")
		return nil
	}
	node := r.Node("tests")
	node.Status = store.NodeDone
	node.Summary = "the tests passed or did not run"
	node.Ended = d.stamp()
	return logLine(run, d, r.N, "tests", "done", node.Title)
}

// planTestJob chooses the test and the check command of one repo. A command from the cache of the round is used
// again with no coordinator call. The test command gets no manifest, no lock file, and no deleted file.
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
	job.checkFiles = changed
	// The config command is the user's own and runs as written.
	if cmd := gitx.ConfigTestCommand(run.Main, rp.Folder()); cmd != "" {
		job.test, job.config = cmd, true
	} else {
		job.testKey = cacheKey("test", rp.Name, job.testFiles)
		if cmd, ok := cache[job.testKey]; ok {
			job.test = cmd
		} else {
			job.test, job.testReason = testCommandFor(run, d, n, rp, hint, job.testFiles)
		}
	}
	if len(job.checkFiles) > 0 {
		job.checkKey = cacheKey("check", rp.Name, job.checkFiles)
		if cmd, ok := cache[job.checkKey]; ok {
			job.check = cmd
		} else {
			job.check, job.checkReason = checkCommandFor(run, d, n, rp, job.checkFiles)
		}
	}
	return job, nil
}

// testCommandAgain asks the coordinator once more for the test command of one repo, after the last command could not
// start. It returns "" and the reason when the coordinator gives no command that may run.
func testCommandAgain(run store.Run, d *Deps, n int, rp store.Repo, hint string, files []string, last string) (string, string) {
	ask := coord.CommandInput{
		Kind: "test", Repo: rp.Name, Worktree: rp.Worktree, PlanPath: newestPlan(run, n), Hint: hint, Changed: files,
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

// runCheck runs the check of one repo. It returns whether the check ran, whether it passed, and its reason. A check
// that fails with no checked file in its output counts as passed: its errors were in the repo before the round.
func runCheck(run store.Run, d *Deps, n int, job testJob, logf func(string)) (ran, ok bool, reason string) {
	name := job.rp.Name
	reason = job.checkReason
	start := d.now()
	logf(name + ": the check starts: " + job.check)
	out := checkPath(run, n, name)
	passed, err := gitx.RunCommand(job.rp.Worktree, job.check, d.AgentPath, out, d.timeout(), slot.ClassMedium, "forge check: "+job.check, "FORGE_RUN="+run.Dir)
	text, _ := readOptional(out)
	switch {
	case err != nil:
		reason = err.Error()
	case !passed && commandMissing(text):
		reason = "the check command could not start: " + job.check
	case !passed && onlyBaseline(text, job.checkFiles):
		ran, ok = true, true
		reason = "the check found errors only in files that this round did not change"
	default:
		ran, ok = true, passed
	}
	logf(fmt.Sprintf("%s: the check %s in %ds", name, resultWord(ran, ok), int(d.now().Sub(start).Seconds())))
	return ran, ok, reason
}

// runTestJob runs the check and the tests of one repo at the same time. With checkFirst, the check runs first, and
// the tests run only when the check did not fail.
func runTestJob(run store.Run, d *Deps, n int, job testJob, logf func(string)) jobResult {
	name := job.rp.Name
	res := jobResult{job: job, rec: testRecord{Reason: job.testReason, Check: job.check, Fingerprint: job.fingerprint}}
	var wg sync.WaitGroup
	var checkRan, checkOK bool
	checkReason := job.checkReason
	switch {
	case job.check != "" && job.checkFirst:
		checkRan, checkOK, checkReason = runCheck(run, d, n, job, logf)
		if checkRan && !checkOK {
			res.rec.Reason = "the tests did not run: the check failed first"
			logf(name + ": the tests wait until the check passes")
			res.rec.CheckRan, res.rec.CheckOK, res.rec.CheckReason = checkRan, checkOK, checkReason
			return res
		}
	case job.check != "":
		wg.Add(1)
		go func() {
			defer wg.Done()
			checkRan, checkOK, checkReason = runCheck(run, d, n, job, logf)
		}()
	}
	if job.test != "" {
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
		}
		logf(fmt.Sprintf("%s: the tests %s in %ds", name, resultWord(res.rec.Ran, res.rec.OK), int(d.now().Sub(start).Seconds())))
	}
	wg.Wait()
	res.rec.CheckRan, res.rec.CheckOK, res.rec.CheckReason = checkRan, checkOK, checkReason
	return res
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
// last lines of the output of the run; for a repo with a check, also the check, its result, and the output of a
// failed check. With no repo to test, it says so.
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
		if rec.Check == "" {
			continue
		}
		fmt.Fprintf(&b, "Check: %s\n", rec.Check)
		fmt.Fprintf(&b, "Check result: %s\n", checkResultWord(rec))
		if rec.CheckRan && !rec.CheckOK {
			if err := writeTail(&b, checkPath(run, n, name)); err != nil {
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

// checkResultWord returns the result of the check of one repo in plain words.
func checkResultWord(rec testRecord) string {
	switch {
	case rec.CheckRan && rec.CheckOK && rec.CheckReason != "":
		return "passed (" + rec.CheckReason + ")"
	case rec.CheckRan && rec.CheckOK:
		return "passed"
	case rec.CheckRan:
		return "failed"
	}
	return "not run: " + orNone(rec.CheckReason)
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

// runReport writes report.md, marks the report done, and ends the round.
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
	if gaps := proofGapLines(r); len(gaps) > 0 {
		writeSection(&b, "Proof gaps", gaps)
	}
	// The conformance gaps appear only when the plan has one.
	if gaps := conformGapLines(run, r.N); len(gaps) > 0 {
		writeSection(&b, "Conformance gaps", gaps)
	}
	// The tests section appears only when a repo was not run.
	if notRun := testsNotRun(run, r.N); len(notRun) > 0 {
		writeSection(&b, "Tests not run", notRun)
	}
	writeSection(&b, "What changed", whatChanged(run, r))
	// The published section appears only when the round has a publish node.
	if lines := publishLines(r); len(lines) > 0 {
		writeSection(&b, "Published", lines)
	}
	writeSection(&b, "Proofs", proofLines(run))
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

// proofGapLines returns one line for each proof gap of the round: the slug, the title, and the reason.
func proofGapLines(r store.Round) []string {
	var out []string
	for _, n := range r.Nodes {
		if n.Kind == store.KindProof && n.Gap {
			out = append(out, fmt.Sprintf("%s, %s: %s", n.Law, n.Title, strings.TrimPrefix(n.Summary, "proof gap: ")))
		}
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
		for _, slug := range proofGapSlugs(r) {
			gaps[slug] = true
		}
		for _, l := range laws {
			name := l.Slug
			if l.Sec {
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

// proofLines lists each law of the list with its proof result and the round that proved it.
func proofLines(run store.Run) []string {
	laws, _, err := lawsList(run)
	if err != nil {
		return []string{"could not read laws.md: " + err.Error()}
	}
	proved, err := store.LoadProved(run)
	if err != nil {
		return []string{"could not read proved.json: " + err.Error()}
	}
	var out []string
	for _, l := range laws {
		if p, ok := proved[l.Slug]; ok {
			out = append(out, fmt.Sprintf("%s (%s): proved in round %d", l.Slug, l.Title, p.Round))
		} else {
			out = append(out, fmt.Sprintf("%s (%s): not proved", l.Slug, l.Title))
		}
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
