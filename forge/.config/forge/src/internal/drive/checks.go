package drive

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"forge/internal/coord"
	"forge/internal/gitx"
	"forge/internal/judge"
	"forge/internal/slot"
	"forge/internal/store"
)

// checkKinds are the checks of a whole repo, in the order that they run. Each one has its own command, so a failed
// lint does not hide a type error.
var checkKinds = []string{"lint", "typecheck"}

// checkName returns the plain name of a check kind.
func checkName(kind string) string {
	if kind == "typecheck" {
		return "type check"
	}
	return kind
}

// checkRecord is the result of one check of one repo.
type checkRecord struct {
	Command string `json:"command"`
	Ran     bool   `json:"ran"`
	// OK means exit code 0 for a run before the code. For a run after the code, it means that the check has no new error.
	OK bool `json:"ok"`
	// Reason says why the check did not run.
	Reason string `json:"reason,omitempty"`
	// Output is the output file of the run.
	Output string `json:"output,omitempty"`
	// Dirty is true for a run before the code in a repo that had uncommitted changes already.
	Dirty bool `json:"dirty,omitempty"`
	// Old is true for a run after the code that failed with old errors only.
	Old bool `json:"old,omitempty"`
	// New is the count of the new lines of a run after the code, and NewPath is the file that lists them.
	New     int    `json:"new,omitempty"`
	NewPath string `json:"newPath,omitempty"`
	// Fingerprint is the fingerprint of the worktree at the run. OutputPrint is a hash of the new lines.
	Fingerprint string `json:"fingerprint,omitempty"`
	OutputPrint string `json:"outputPrint,omitempty"`
}

// failed reports whether the check ran after the code and found a new error.
func (rec checkRecord) failed() bool { return rec.Ran && !rec.OK }

// checkResults holds the records of a round, by repo and by check kind.
type checkResults map[string]map[string]checkRecord

// failing returns the repos with a failed check, in name order.
func (c checkResults) failing() []string {
	var out []string
	for _, name := range sortedKeys(c) {
		for _, kind := range checkKinds {
			if c[name][kind].failed() {
				out = append(out, name)
				break
			}
		}
	}
	return out
}

// checksBeforePath returns the file with the results of the checks before the code nodes of round n.
func checksBeforePath(run store.Run, n int) string {
	return filepath.Join(run.RoundDir(n), "checks-before.json")
}

// checksPath returns the file with the results of the checks after the code nodes of round n.
func checksPath(run store.Run, n int) string {
	return filepath.Join(run.RoundDir(n), "checks.json")
}

// loadChecks reads a file with check results. A missing file has none.
func loadChecks(path string) (checkResults, error) {
	text, err := readOptional(path)
	if err != nil {
		return nil, err
	}
	out := checkResults{}
	if text == "" {
		return out, nil
	}
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return out, nil
}

// addChecksNode adds the checks node between the tests and the review. Only a round whose setup did not run yet gets
// one: the setup runs the checks before the code changes, and without that run no error can be called new. A round
// from before the checks node goes on as it began.
func addChecksNode(r *store.Round) bool {
	setup := r.Node("setup")
	if setup == nil || setup.Status != store.NodeWaiting || r.Node("tests") == nil || r.Node("checks") != nil {
		return false
	}
	r.Upsert(newNode("checks", store.StepExecute, store.KindChecks, []string{"tests"}))
	if review := r.Node("review"); review != nil {
		addDep(review, "checks")
	}
	return true
}

// waitForChecks puts the tests and the checks in the queue again. With a fix node, both wait for it.
func waitForChecks(r *store.Round, fixID string) {
	for _, id := range []string{"tests", "checks"} {
		node := r.Node(id)
		if node == nil {
			continue
		}
		if fixID != "" {
			addDep(node, fixID)
		}
		node.Status = store.NodeWaiting
	}
}

// eachRepo calls work for each repo at the same time, and returns the results by repo. Each call gets a function that
// runs one short job at a time over all repos, for a log line or a question to the coordinator.
func eachRepo(names []string, work func(name string, oneAtATime func(func())) (map[string]checkRecord, error)) (checkResults, error) {
	var mu sync.Mutex
	oneAtATime := func(job func()) {
		mu.Lock()
		defer mu.Unlock()
		job()
	}
	recs := make([]map[string]checkRecord, len(names))
	errs := make([]error, len(names))
	var wg sync.WaitGroup
	for i, name := range names {
		wg.Add(1)
		go func(i int, name string) {
			defer wg.Done()
			recs[i], errs[i] = work(name, oneAtATime)
		}(i, name)
	}
	wg.Wait()
	out := checkResults{}
	for i, name := range names {
		out[name] = recs[i]
	}
	return out, errors.Join(errs...)
}

// sameForAllChecks returns one record for each check kind, all with this reason for no run.
func sameForAllChecks(reason string) map[string]checkRecord {
	out := map[string]checkRecord{}
	for _, kind := range checkKinds {
		out[kind] = checkRecord{Reason: reason}
	}
	return out
}

// runChecksBefore runs the checks of each repo that the code nodes change, before the code changes. The result says
// which errors are old. It never stops the round: a check with no usable command does not run in this round, and the
// report says why.
func runChecksBefore(run *store.Run, d *Deps, r *store.Round) error {
	n := r.N
	recs, err := eachRepo(setupRepos(*run, *r), func(name string, oneAtATime func(func())) (map[string]checkRecord, error) {
		rp := repoByName(*run, name)
		if why := setupFailure(*run, n, name); why != "" {
			return sameForAllChecks("setup failed: " + why), nil
		}
		dirty, err := gitx.Dirty(rp.Worktree)
		if err != nil {
			return nil, err
		}
		if len(dirty) > 0 {
			// The uncommitted changes are the work of a round that did not end. An error of that work is new, so the
			// result from before that work holds.
			old, err := earlierChecksBefore(*run, n, name)
			if err != nil {
				return nil, err
			}
			if old != nil {
				return old, nil
			}
		}
		out := map[string]checkRecord{}
		for _, kind := range checkKinds {
			rec, err := checkBefore(*run, d, n, *rp, kind, oneAtATime)
			if err != nil {
				return nil, err
			}
			rec.Dirty = len(dirty) > 0
			out[kind] = rec
			line := fmt.Sprintf("%s: the %s before the code: %s", name, checkName(kind), checkBeforeWord(rec))
			var logErr error
			oneAtATime(func() { logErr = logLine(run, d, n, "setup", "notice", line) })
			if logErr != nil {
				return nil, logErr
			}
		}
		return out, nil
	})
	if err != nil {
		return err
	}
	return writeJSON(checksBeforePath(*run, n), recs)
}

// earlierChecksBefore returns the records of a repo from the newest earlier round that has them, or nil.
func earlierChecksBefore(run store.Run, n int, name string) (map[string]checkRecord, error) {
	for m := n - 1; m >= 1; m-- {
		recs, err := loadChecks(checksBeforePath(run, m))
		if err != nil {
			return nil, err
		}
		if recs[name] != nil {
			return recs[name], nil
		}
	}
	return nil, nil
}

// checkBeforeWord returns the result of a check before the code in plain words.
func checkBeforeWord(rec checkRecord) string {
	switch {
	case !rec.Ran:
		return "not run: " + rec.Reason
	case rec.OK:
		return "passed"
	}
	return "failed, so its errors count as old"
}

// checkBefore finds the command of one check and runs it before the code changes. The command comes from the config
// file, else from the last round where it ran, else from the coordinator. A command that cannot be used goes to the
// coordinator once, with the reason.
func checkBefore(run store.Run, d *Deps, n int, rp store.Repo, kind string, oneAtATime func(func())) (checkRecord, error) {
	command := gitx.ConfigCheckCommand(run.Main, rp.Folder(), kind)
	config := command != ""
	if !config {
		old, err := earlierChecksBefore(run, n, rp.Name)
		if err != nil {
			return checkRecord{}, err
		}
		if old[kind].Ran {
			command = old[kind].Command
		}
	}
	ask := coord.CommandInput{RunDir: run.Dir, Kind: kind, Repo: rp.Name, Worktree: rp.Worktree, PlanPath: newestPlan(run, n)}
	var rec checkRecord
	for try := 1; try <= commandAsks; try++ {
		if command == "" {
			var answer coord.CommandAnswer
			oneAtATime(func() { answer = d.Coord.Command(context.Background(), ask) })
			if answer.Fallback || answer.Command == "" {
				if ask.Refused != "" {
					return rec, nil
				}
				return checkRecord{Reason: fmt.Sprintf("no %s command: %s", checkName(kind), orNone(answer.Reason))}, nil
			}
			command = answer.Command
		}
		var again string
		var err error
		rec, again, err = runCheckBefore(run, d, n, rp, kind, command, config)
		if err != nil || again == "" || config {
			return rec, err
		}
		ask.Refused, ask.Last = again, command
		command = ""
	}
	return rec, nil
}

// changeFlagRe matches a word of a command that lets a check change files, such as --fix or --write=true.
var changeFlagRe = regexp.MustCompile(`(^|\s)--(fix|write)([=-]\S*)?(\s|$)`)

// A formatter writes files with -w. For npm and pnpm the same option names a workspace, so there it is fine.
var (
	shortFlagRe = regexp.MustCompile(`\s-w(\s|$)`)
	workspaceRe = regexp.MustCompile(`(^|\s)p?npm\s`)
)

// changesFiles reports whether an option of the command lets a check change files.
func changesFiles(command string) bool {
	return changeFlagRe.MatchString(command) || shortFlagRe.MatchString(command) && !workspaceRe.MatchString(command)
}

// runCheckBefore runs one check command before the code changes. It returns the record, and the reason to ask the
// coordinator for another command: a refused command, a program that cannot start, or a changed file in git.
func runCheckBefore(run store.Run, d *Deps, n int, rp store.Repo, kind, command string, config bool) (checkRecord, string, error) {
	rec := checkRecord{Command: command}
	if !config {
		why := commandRefusal(run, d, rp, command)
		if why == "" && changesFiles(command) {
			why = "a check must not change files, so leave out the option that fixes or writes"
		}
		if why != "" {
			rec.Reason = "the command was refused: " + why
			return rec, rec.Reason, nil
		}
	}
	before, err := gitx.Dirty(rp.Worktree)
	if err != nil {
		return rec, "", err
	}
	rec.Output = run.ChecksPath(n, rp.Name, kind+"-before")
	ok, reason, err := runCheckCommand(d, rp, command, rec.Output)
	if err != nil {
		return rec, "", err
	}
	after, err := gitx.Dirty(rp.Worktree)
	if err != nil {
		return rec, "", err
	}
	if changed := newEntries(before, after); len(changed) > 0 {
		rec.Reason = "the command changed files in git: " + listUpTo(changed, 10)
		if !rp.OwnWorktree {
			rec.Reason += ". forge did not make this worktree, so the program put nothing back"
		} else if err := undoFiles(rp.Worktree, changed); err != nil {
			rec.Reason += ". The program could not put them all back: " + err.Error()
		}
		return rec, rec.Reason, nil
	}
	if reason != "" {
		rec.Reason = reason
		return rec, reason, nil
	}
	rec.Ran, rec.OK = true, ok
	return rec, "", nil
}

// missingScriptRe matches the message of a package manager for a script or a command that the repo does not have.
var missingScriptRe = regexp.MustCompile(`(?i)missing script|command "[^"]+" not found`)

// runCheckCommand runs one check command with a ci slot. The reason is set when the command did not do its work: its
// program or its script is missing, or it took too long.
func runCheckCommand(d *Deps, rp store.Repo, command, out string) (ok bool, reason string, err error) {
	ok, err = gitx.RunCommand(rp.Worktree, command, d.AgentPath, out, d.timeout(), slot.ClassCI, "forge checks: "+command)
	if err != nil || ok {
		return ok, "", err
	}
	text, err := readOptional(out)
	if err != nil {
		return false, "", err
	}
	tail := judge.Tail(text, 20)
	switch {
	case strings.Contains(tail, gitx.TimeoutMark):
		return false, "the command took longer than the time limit: " + command, nil
	case commandMissing(text), missingScriptRe.MatchString(tail):
		return false, "the command could not start: " + command, nil
	}
	return false, "", nil
}

// runChecks runs the checks of each repo with changes, after the tests passed. Only a new error fails a check: an
// error that the run before the code had too is old. A failed check gets a fix node, as failed tests do.
func runChecks(run *store.Run, d *Deps, r *store.Round) error {
	// A check of the whole repo would read the conformance tests too, and they are no files of the repo. The next agent
	// node of the round puts them back.
	if err := dropConformTestsOrNote(run, d, r); err != nil {
		return err
	}
	n := r.N
	base, err := loadChecks(checksBeforePath(*run, n))
	if err != nil {
		return err
	}
	prev, err := loadChecks(checksPath(*run, n))
	if err != nil {
		return err
	}
	names, err := changedNames(*run, *r)
	if err != nil {
		return err
	}
	if err := logLine(run, d, n, "checks", "notice", "the checks start: "+orNone(strings.Join(names, ", "))); err != nil {
		return err
	}
	recs, err := eachRepo(names, func(name string, oneAtATime func(func())) (map[string]checkRecord, error) {
		out, err := checkAfter(*run, d, n, *repoByName(*run, name), base[name], prev[name])
		if err != nil {
			return nil, err
		}
		for _, kind := range checkKinds {
			line := fmt.Sprintf("%s: %s %s", name, checkName(kind), checkWord(out[kind]))
			var logErr error
			oneAtATime(func() { logErr = logLine(run, d, n, "checks", "notice", line) })
			if logErr != nil {
				return nil, logErr
			}
		}
		return out, nil
	})
	if err != nil {
		return err
	}
	if err := writeJSON(checksPath(*run, n), recs); err != nil {
		return err
	}
	if err := writeChecksOut(*run, n, names, recs); err != nil {
		return err
	}
	fixAgain := r.FixAgain
	r.FixAgain = false
	failing := recs.failing()
	if len(failing) == 0 {
		node := r.Node("checks")
		node.Status = store.NodeDone
		node.Summary = "no new error, or the checks did not run"
		node.Ended = d.stamp()
		return logLine(run, d, n, "checks", "done", node.Title)
	}
	same := slices.ContainsFunc(failing, func(name string) bool { return sameChecks(prev[name], recs[name]) })
	return fixOrAsk(run, d, r, programFailure{
		node: "checks", fix: "fix-checks", cause: causeChecks, what: "the checks of " + strings.Join(failing, ", "),
		read: run.ChecksOutPath(n), same: same, fixAgain: fixAgain,
	})
}

// sameChecks reports whether a repo failed its checks again in the same way, with no file changed in between.
func sameChecks(old, now map[string]checkRecord) bool {
	failed := false
	for _, kind := range checkKinds {
		o, rec := old[kind], now[kind]
		if o.failed() != rec.failed() || rec.Fingerprint == "" || o.Fingerprint != rec.Fingerprint || o.OutputPrint != rec.OutputPrint {
			return false
		}
		failed = failed || rec.failed()
	}
	return failed
}

// checkAfter runs the checks of one repo after the code changed, with the commands of the run before the code. A repo
// with no change since its last run with no new error is not checked again.
func checkAfter(run store.Run, d *Deps, n int, rp store.Repo, base, prev map[string]checkRecord) (map[string]checkRecord, error) {
	if base == nil {
		return sameForAllChecks("the plan did not name this repo, so no check ran in it before the code changed"), nil
	}
	fp, _ := gitx.Fingerprint(rp.Worktree)
	if fp != "" && prev != nil && !slices.ContainsFunc(checkKinds, func(k string) bool { return prev[k].failed() || prev[k].Fingerprint != fp }) {
		return prev, nil
	}
	out := map[string]checkRecord{}
	for _, kind := range checkKinds {
		before := base[kind]
		rec := checkRecord{Command: before.Command, Reason: before.Reason, Fingerprint: fp}
		if before.Ran {
			var err error
			if rec, err = checkOneAfter(run, d, n, rp, kind, before, rec); err != nil {
				return nil, err
			}
		}
		out[kind] = rec
	}
	return out, nil
}

// checkOneAfter runs one check after the code changed, and compares its output with the output before the code.
func checkOneAfter(run store.Run, d *Deps, n int, rp store.Repo, kind string, before, rec checkRecord) (checkRecord, error) {
	rec.Output = run.ChecksPath(n, rp.Name, kind)
	ok, reason, err := runCheckCommand(d, rp, before.Command, rec.Output)
	if err != nil {
		return rec, err
	}
	if fp, _ := gitx.Fingerprint(rp.Worktree); fp != rec.Fingerprint {
		reason = "the command changed files of the repo: " + before.Command
	}
	if reason != "" {
		rec.Reason = reason
		return rec, nil
	}
	rec.Ran, rec.OK = true, ok
	if ok {
		return rec, nil
	}
	now, err := readOptional(rec.Output)
	if err != nil {
		return rec, err
	}
	old := ""
	if !before.OK {
		if old, err = readOptional(before.Output); err != nil {
			return rec, err
		}
	}
	list, count := newErrorLines(old, now)
	if count == 0 && !before.OK {
		rec.OK, rec.Old = true, true
		return rec, nil
	}
	if count == 0 {
		// The check passed before the code, so it has a new error, also when no line of its output names one.
		list, count = judge.Tail(now, testsOutLines), 1
	}
	rec.New = count
	rec.NewPath = run.ChecksPath(n, rp.Name, kind+"-new")
	if err := writeText(rec.NewPath, list+"\n"); err != nil {
		return rec, err
	}
	rec.OutputPrint = outputPrint(rec.NewPath)
	return rec, nil
}

// durationRe matches a time in an output whose numbers are replaced by #, such as #.#s or # ms.
var durationRe = regexp.MustCompile(`#(\.#)?\s?(ms|µs|us|s|sec|seconds?|m|min|minutes?)\b`)

// countLineRe matches a line that only counts errors, such as "✖ # problems (# errors, # warnings)" or
// "Found # errors in # files.". A count changes with each error, and it names none.
var countLineRe = regexp.MustCompile(`(?i)^[^\w#]*(found\s+)?#\s+(errors?|problems?|warnings?|issues?|files?)\b`)

// checkLineKey returns a line of a check output without the parts that change from run to run: color codes, numbers, and
// times. So an old error keeps its key when the code above it moves it to another line number. A line that names no
// error gives "": an empty line, a count of errors, or a line of forge itself.
func checkLineKey(line string) string {
	key := durationRe.ReplaceAllString(printNoiseRe.ReplaceAllString(colorRe.ReplaceAllString(line, ""), "#"), "#")
	key = strings.Join(strings.Fields(key), " ")
	if countLineRe.MatchString(key) || ownLineRe.MatchString(key) {
		return ""
	}
	return key
}

// ownLineRe matches a line that forge writes into the output of a command, for example while it waits for a slot.
var ownLineRe = regexp.MustCompile(`^(forge|forge slot|heavy-lock): `)

// colorRe matches a color code of a terminal.
var colorRe = regexp.MustCompile("\x1b\\[[0-9;]*m")

// newErrorLines compares two outputs of one check. It returns the lines that the output after the code has more often
// than the output before it, each with its line number in the output, and how many more there are. When some copies of
// a line are old, the list says how many of them are new, because the text of a line does not tell which one it is.
func newErrorLines(before, after string) (string, int) {
	old := map[string]int{}
	for _, line := range strings.Split(before, "\n") {
		old[checkLineKey(line)]++
	}
	lines := map[string][]string{}
	var keys []string
	for i, line := range strings.Split(after, "\n") {
		key := checkLineKey(line)
		if key == "" {
			continue
		}
		if lines[key] == nil {
			keys = append(keys, key)
		}
		lines[key] = append(lines[key], fmt.Sprintf("%d: %s", i+1, strings.TrimRight(colorRe.ReplaceAllString(line, ""), " \r")))
	}
	count := 0
	var out []string
	for _, key := range keys {
		more := len(lines[key]) - old[key]
		if more <= 0 {
			continue
		}
		count += more
		if more < len(lines[key]) {
			out = append(out, fmt.Sprintf("%d of the next %d lines are new:", more, len(lines[key])))
		}
		out = append(out, lines[key]...)
	}
	return strings.Join(out, "\n"), count
}

// checkWord returns the result of a check after the code in plain words.
func checkWord(rec checkRecord) string {
	switch {
	case !rec.Ran:
		return "not run: " + rec.Reason
	case rec.Old:
		return "passed: it has old errors only"
	case rec.OK:
		return "passed"
	}
	return fmt.Sprintf("failed: %d new lines in its output", rec.New)
}

// writeChecksOut writes out/checks.md of round n: for each repo the command, the result, and the new lines of each check.
func writeChecksOut(run store.Run, n int, names []string, recs checkResults) error {
	var b strings.Builder
	fmt.Fprintf(&b, "# Checks of round %d\n", n)
	if len(names) == 0 {
		b.WriteString("\nNo repo has changes to check.\n")
	}
	for _, name := range names {
		for _, kind := range checkKinds {
			rec := recs[name][kind]
			fmt.Fprintf(&b, "\n## %s, %s\n", name, checkName(kind))
			fmt.Fprintf(&b, "Command: %s\n", orNone(rec.Command))
			fmt.Fprintf(&b, "Result: %s\n", checkWord(rec))
			if rec.Output != "" {
				fmt.Fprintf(&b, "Output: %s\n", rec.Output)
			}
			if rec.failed() {
				if err := writeTail(&b, rec.NewPath); err != nil {
					return err
				}
			}
		}
	}
	return writeText(run.ChecksOutPath(n), b.String())
}

// checkLines returns one line for each check of each repo of round n, for the review task, the commit task, and the
// report. With a repo, only its checks count. A round with no checks node says that no check ran.
func checkLines(run store.Run, r store.Round, repo string) ([]string, error) {
	if r.Node("checks") == nil {
		return []string{"not run: the round began before forge ran these checks"}, nil
	}
	recs, err := loadChecks(checksPath(run, r.N))
	if err != nil {
		return nil, err
	}
	var out []string
	for _, name := range sortedKeys(recs) {
		if repo != "" && repo != name {
			continue
		}
		for _, kind := range checkKinds {
			out = append(out, fmt.Sprintf("%s, %s: %s", name, checkName(kind), checkWord(recs[name][kind])))
		}
	}
	return out, nil
}

// checksToReport returns the lines of the report about the checks that did not run, and about the checks that failed
// before the code already. A file that cannot be read gives its error as the one line, so the report is always written.
func checksToReport(run store.Run, r store.Round) []string {
	if r.Node("checks") == nil {
		return nil
	}
	recs, err := loadChecks(checksPath(run, r.N))
	if err != nil {
		return []string{"could not read checks.json: " + err.Error()}
	}
	base, err := loadChecks(checksBeforePath(run, r.N))
	if err != nil {
		return []string{"could not read checks-before.json: " + err.Error()}
	}
	var out []string
	for _, name := range sortedKeys(recs) {
		for _, kind := range checkKinds {
			rec := recs[name][kind]
			switch {
			case !rec.Ran:
				out = append(out, fmt.Sprintf("%s, %s: not run: %s", name, checkName(kind), rec.Reason))
			case rec.Old:
				line := fmt.Sprintf("%s, %s: it fails, and it failed before the round too. The round added no error. Output: %s", name, checkName(kind), rec.Output)
				if base[name][kind].Dirty {
					line += ". The repo had uncommitted changes when the round began, so an error of these changes counts as old"
				}
				out = append(out, line)
			}
		}
	}
	return out
}
