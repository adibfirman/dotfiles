package drive

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"forge/internal/bendx"
	"forge/internal/gitx"
	"forge/internal/judge"
	"forge/internal/store"
	"forge/internal/tasks"
)

// tableNote is the note at the top of each conformance table. It says how to read the values.
const tableNote = "The forge program wrote this file from the model. Do not edit it. Each row has the input values of the operation in parameter order, and the output that the model gives. A constructor with no field is its name. A constructor with fields is an object with \"$\" and its fields. When the model stops for an input, the row has \"error\" and no \"out\"."

// conformWord is the word that the file name of each conformance test has. The line *forgeconf* in the user ignore
// file of git hides such a file, so no conformance test goes into a commit.
const conformWord = "forgeconf"

// tableFile is one conformance table, as laws/tables/<def>.json. It lives only in the run folder: a conformance
// test reads it through the variable FORGE_RUN.
type tableFile struct {
	Def    string        `json:"def"`
	Source string        `json:"source"`
	Note   string        `json:"note"`
	Params []bendx.Param `json:"params"`
	Result string        `json:"result"`
	Rows   []bendx.Row   `json:"rows"`
}

// tableEntry is one table of the index.
type tableEntry struct {
	Def    string `json:"def"`
	Source string `json:"source"`
	Rows   int    `json:"rows"`
}

// tableSkip is one operation of the model that has no table, with the reason.
type tableSkip struct {
	Def    string `json:"def"`
	Reason string `json:"reason"`
}

// tableIndex is laws/tables/index.json: the tables that the program built from the model, and the operations with
// no table. Problem is set when the tables could not be built at all.
type tableIndex struct {
	Tables  []tableEntry `json:"tables"`
	Skipped []tableSkip  `json:"skipped"`
	Problem string       `json:"problem,omitempty"`
}

// tablesDir returns the folder of the conformance tables of the run.
func tablesDir(run store.Run) string {
	return filepath.Join(run.LawsDir(), "tables")
}

// tablePath returns the table file of one def.
func tablePath(run store.Run, def string) string {
	return filepath.Join(tablesDir(run), def+".json")
}

// tableIndexPath returns the index of the tables.
func tableIndexPath(run store.Run) string {
	return filepath.Join(tablesDir(run), "index.json")
}

// readTableIndex reads the index of the tables. A run with no index has no table.
func readTableIndex(run store.Run) (tableIndex, error) {
	var idx tableIndex
	data, err := os.ReadFile(tableIndexPath(run))
	if errors.Is(err, os.ErrNotExist) {
		return idx, nil
	}
	if err != nil {
		return idx, err
	}
	if err := json.Unmarshal(data, &idx); err != nil {
		return idx, fmt.Errorf("read %s: %w", tableIndexPath(run), err)
	}
	return idx, nil
}

// tableRows builds the rows of the tables. Tests replace it through Deps.TableRows.
func (d *Deps) tableRows(lawsDir string, defs []bendx.TableDef) (map[string][]bendx.Row, error) {
	if d.TableRows != nil {
		return d.TableRows(lawsDir, defs)
	}
	return d.Bend.TableRows(lawsDir, defs, d.AgentPath)
}

// buildTables builds the conformance tables of the run from the model, each time from the start. An operation of
// the model gets a table when its map line names the code or a rule, and each of its parameters has a finite list of
// values. A build that fails gives no table and a notice: it never fails a node. A run with no model has no table.
func buildTables(run *store.Run, d *Deps, r *store.Round) error {
	model, err := readOptional(filepath.Join(run.LawsDir(), "MODEL.bend"))
	if err != nil {
		return err
	}
	mapText, err := readOptional(modelMapPath(*run))
	if err != nil {
		return err
	}
	if strings.TrimSpace(model) == "" || strings.TrimSpace(mapText) == "" {
		return nil
	}
	mm, _ := judge.ParseModelMap(mapText)
	sigs := map[string]bendx.Sig{}
	for _, s := range bendx.Sigs(model) {
		sigs[s.Name] = s
	}
	enums := bendx.EnumTypes(model)
	idx := tableIndex{Tables: []tableEntry{}, Skipped: []tableSkip{}}
	var defs []bendx.TableDef
	sources := map[string]string{}
	for _, l := range mm.Defs {
		if kind, _, _ := judge.MapSource(l.Source); kind != "code" && kind != "rule" {
			continue
		}
		sig, ok := sigs[l.Name]
		if !ok {
			idx.Skipped = append(idx.Skipped, tableSkip{Def: l.Name, Reason: "the program cannot read the first line of the def"})
			continue
		}
		def, reason := bendx.TableFor(sig, enums, mm.Values)
		if reason != "" {
			idx.Skipped = append(idx.Skipped, tableSkip{Def: l.Name, Reason: reason})
			continue
		}
		defs = append(defs, def)
		sources[def.Name] = l.Source
	}
	if err := os.RemoveAll(tablesDir(*run)); err != nil {
		return err
	}
	// The program runs the compiled model with node. So it runs no model that the model check refuses, for example
	// a model with an import of host code that an agent wrote after the check.
	if problems := bendx.ModelProblems(model); len(problems) > 0 && len(defs) > 0 {
		idx.Problem = "the model check refuses the model: " + strings.Join(problems, "; ")
		if err := logLine(run, d, r.N, "", "notice", "no conformance table: "+idx.Problem); err != nil {
			return err
		}
		defs = nil
	}
	if len(defs) > 0 {
		rows, err := d.tableRows(run.LawsDir(), defs)
		if err != nil {
			idx.Problem = err.Error()
			if err := logLine(run, d, r.N, "", "notice", "no conformance table: "+idx.Problem); err != nil {
				return err
			}
			defs = nil
		}
		for _, def := range defs {
			tf := tableFile{Def: def.Name, Source: sources[def.Name], Note: tableNote, Params: []bendx.Param{}, Result: def.Result, Rows: rows[def.Name]}
			for _, p := range def.Params {
				tf.Params = append(tf.Params, bendx.Param{Name: p.Name, Type: p.Type})
			}
			if tf.Rows == nil {
				tf.Rows = []bendx.Row{}
			}
			if err := writeJSON(tablePath(*run, def.Name), tf); err != nil {
				return err
			}
			idx.Tables = append(idx.Tables, tableEntry{Def: def.Name, Source: tf.Source, Rows: len(tf.Rows)})
		}
	}
	return writeJSON(tableIndexPath(*run), idx)
}

// tableRefs returns the tables and the operations with no table, as the plan task shows them.
func tableRefs(run store.Run) ([]tasks.TableRef, []string, error) {
	idx, err := readTableIndex(run)
	if err != nil {
		return nil, nil, err
	}
	var refs []tasks.TableRef
	for _, t := range idx.Tables {
		refs = append(refs, tasks.TableRef{Def: t.Def, Source: t.Source, Path: tablePath(run, t.Def), Rows: t.Rows})
	}
	var noTable []string
	for _, s := range idx.Skipped {
		noTable = append(noTable, s.Def+": "+s.Reason)
	}
	return refs, noTable, nil
}

// conformProblems checks the conformance lines of a plan against the tables of the run. Each table needs exactly
// one line. The test path of a line stays inside the repo, its file name has the word forgeconf, and one task of
// the repo names the path in Files. A conformance gap is the one line of its table, and it names no test.
func conformProblems(plan judge.Plan, idx tableIndex) []string {
	var problems []string
	lines := map[string]int{}
	for _, cl := range plan.Conformance {
		lines[cl.Def]++
	}
	tables := map[string]bool{}
	for _, t := range idx.Tables {
		tables[t.Def] = true
		if n := lines[t.Def]; n != 1 {
			problems = append(problems, fmt.Sprintf("the plan has %d lines under ## Conformance for the table of %s, and it needs exactly one", n, t.Def))
		}
	}
	for _, cl := range plan.Conformance {
		switch {
		case !tables[cl.Def]:
			problems = append(problems, fmt.Sprintf("the plan names %s under ## Conformance, and the run has no table for that def", cl.Def))
		case cl.Gap != "":
			// A gap has no test file, so the checks of the path do not apply.
		case !inRepo(cl.Test):
			problems = append(problems, fmt.Sprintf("the test file of %s must be a path inside the repo, and the plan names %s", cl.Def, cl.Test))
		case !hasConformWord(cl.Test):
			problems = append(problems, fmt.Sprintf("the file name of the test of %s must have the word %s, so that git ignores the file, and the plan names %s", cl.Def, conformWord, cl.Test))
		case !taskNamesTest(plan, cl):
			problems = append(problems, fmt.Sprintf("no task of repo %s names %s in Files", cl.Repo, cl.Test))
		}
	}
	return problems
}

// hasConformWord reports whether the file name of a path has the word forgeconf.
func hasConformWord(p string) bool {
	return strings.Contains(path.Base(path.Clean(p)), conformWord)
}

// planConformFiles returns the files of a plan that are forge files, one entry for each file: the test file of each
// conformance line, and each other file with the word forgeconf in its name that a task names in Files. Such a
// file is a helper that only the conformance tests use. Its Def is "". Two lines can name the same test file, for
// two tables: the Def of that entry is the def of the first line. A conformance gap names no file.
func planConformFiles(plan judge.Plan) []judge.ConformLine {
	seen := map[string]bool{}
	var out []judge.ConformLine
	add := func(cl judge.ConformLine) {
		key := cl.Repo + "\x00" + path.Clean(cl.Test)
		if !seen[key] {
			seen[key] = true
			out = append(out, cl)
		}
	}
	for _, cl := range plan.Conformance {
		if cl.Gap == "" {
			add(cl)
		}
	}
	for _, t := range plan.Tasks {
		for _, f := range t.Files {
			if hasConformWord(f) {
				add(judge.ConformLine{Repo: t.Repo, Test: f})
			}
		}
	}
	return out
}

// ignoreProblems checks that git ignores each conformance file of a plan, in the worktree of its repo: each test,
// and each helper. A path that git can see would go into a commit of the repo. It runs after the plan check added
// each new repo of the plan.
func ignoreProblems(run store.Run, plan judge.Plan) ([]string, error) {
	var problems []string
	for _, cl := range planConformFiles(plan) {
		rp := repoByName(run, cl.Repo)
		if rp == nil || !inRepo(cl.Test) {
			continue
		}
		ignored, err := gitx.Ignored(rp.Worktree, filepath.FromSlash(path.Clean(cl.Test)))
		if err != nil {
			return nil, err
		}
		if !ignored {
			problems = append(problems, fmt.Sprintf("git does not ignore the conformance file %s in repo %s: the user ignore file of git needs the line *%s*", cl.Test, cl.Repo, conformWord))
		}
	}
	return problems, nil
}

// inRepo reports whether a path of a plan is a relative path that stays inside its repo.
func inRepo(p string) bool {
	clean := path.Clean(p)
	return p != "" && !path.IsAbs(clean) && clean != ".." && !strings.HasPrefix(clean, "../")
}

// taskNamesTest reports whether one task of the repo of the line names the test file in Files.
func taskNamesTest(plan judge.Plan, cl judge.ConformLine) bool {
	for _, t := range plan.Tasks {
		if t.Repo == cl.Repo && taskHasFile(t, cl.Test) {
			return true
		}
	}
	return false
}

// taskHasFile reports whether a task names the path in Files.
func taskHasFile(t judge.Task, rel string) bool {
	for _, f := range t.Files {
		if path.Clean(f) == path.Clean(rel) {
			return true
		}
	}
	return false
}

// conformTests returns the conformance files of the newest plan up to round n that the program can use, one entry
// for each file. These are the files that the program keeps out of git: it keeps a copy of each in the run folder,
// puts it into its worktree while forge works there, and deletes it again. A test file is used when its def has a
// table. Each file must stay inside its repo, have the word forgeconf in its name, and name a repo of the run. A
// helper, with the Def "", is used when a task names it in Files.
func conformTests(run store.Run, n int) ([]judge.ConformLine, error) {
	plan, err := newestParsedPlan(run, n)
	if err != nil {
		return nil, err
	}
	var out []judge.ConformLine
	for _, cl := range planConformFiles(plan) {
		if cl.Def != "" && !exists(tablePath(run, cl.Def)) {
			continue
		}
		if inRepo(cl.Test) && hasConformWord(cl.Test) && repoByName(run, cl.Repo) != nil {
			out = append(out, cl)
		}
	}
	return out, nil
}

// newestParsedPlan returns the newest plan up to round n. A run with no plan gives an empty plan.
func newestParsedPlan(run store.Run, n int) (judge.Plan, error) {
	planPath := newestPlan(run, n)
	if planPath == "" {
		return judge.Plan{}, nil
	}
	text, err := readOptional(planPath)
	if err != nil {
		return judge.Plan{}, err
	}
	plan, _ := judge.ParsePlan(text)
	return plan, nil
}

// conformGaps returns the conformance gaps of the newest plan up to round n. A gap is an operation with a table
// and with no conformance test: the plan says why no test can reach its code with no change of the repo.
func conformGaps(run store.Run, n int) ([]judge.ConformLine, error) {
	plan, err := newestParsedPlan(run, n)
	if err != nil {
		return nil, err
	}
	var out []judge.ConformLine
	for _, cl := range plan.Conformance {
		if cl.Gap != "" {
			out = append(out, cl)
		}
	}
	return out, nil
}

// repoConformTests returns the conformance file paths of one repo that are on disk in its worktree now.
func repoConformTests(run store.Run, n int, repo string) ([]string, error) {
	tests, err := conformTests(run, n)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, cl := range tests {
		if cl.Repo == repo && exists(repoFile(run, cl.Repo, cl.Test)) {
			out = append(out, path.Clean(cl.Test))
		}
	}
	return out, nil
}

// repoFile returns the full path of a plan path in the worktree of its repo.
func repoFile(run store.Run, repo, rel string) string {
	return filepath.Join(repoByName(run, repo).Worktree, filepath.FromSlash(path.Clean(rel)))
}

// conformCopyPath returns the copy of a conformance test that the program keeps in the run folder. A run has one
// copy of each test, for all its rounds.
func conformCopyPath(run store.Run, repo, rel string) string {
	return filepath.Join(run.Dir, "conform", "tests", repo, filepath.FromSlash(path.Clean(rel)))
}

// conformOutPath returns the output file of the conformance run of one repo, for forge conform.
func conformOutPath(run store.Run, repo string) string {
	return filepath.Join(run.Dir, "conform", "out", repo+".txt")
}

// keepConformTests saves a copy of each conformance test that is in a worktree now. It runs when a code node is
// done, and when a fix node of the review is done: these nodes may write the test.
func keepConformTests(run store.Run, n int) error {
	return copyConformTests(run, n, false)
}

// adoptConformTests saves a copy of each conformance test that is in a worktree and has no copy yet. It runs when
// the code nodes of a round are made, so a test that an earlier round left in a worktree is not lost.
func adoptConformTests(run store.Run, n int) error {
	return copyConformTests(run, n, true)
}

// copyConformTests copies each conformance test from its worktree to the run folder. With onlyNew, a test that
// already has a copy keeps that copy.
func copyConformTests(run store.Run, n int, onlyNew bool) error {
	tests, err := conformTests(run, n)
	if err != nil {
		return err
	}
	for _, cl := range tests {
		copyPath := conformCopyPath(run, cl.Repo, cl.Test)
		if onlyNew && exists(copyPath) {
			continue
		}
		text, err := os.ReadFile(repoFile(run, cl.Repo, cl.Test))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if err := writeText(copyPath, string(text)); err != nil {
			return err
		}
	}
	return nil
}

// putConformTests copies each conformance test from the run folder into its worktree, so that an agent or a test
// run finds it there. A test with no copy is left out. With restore, a test in the worktree that differs from the
// copy is written again, with a notice: a fix node for failing tests runs between the copy and the test run, so it
// cannot make a conformance test pass by a change of the test. Without restore, a test that is in the worktree
// stays as it is: a code agent may still write it.
func putConformTests(run *store.Run, d *Deps, r *store.Round, restore bool) error {
	tests, err := conformTests(*run, r.N)
	if err != nil {
		return err
	}
	for _, cl := range tests {
		kept, err := os.ReadFile(conformCopyPath(*run, cl.Repo, cl.Test))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		target := repoFile(*run, cl.Repo, cl.Test)
		now, err := os.ReadFile(target)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		onDisk := err == nil
		if onDisk && (!restore || string(now) == string(kept)) {
			continue
		}
		if err := writeText(target, string(kept)); err != nil {
			return err
		}
		if onDisk {
			if err := logLine(run, d, r.N, "tests", "notice", fmt.Sprintf("the conformance test %s changed after its task: the program put it back", cl.Test)); err != nil {
				return err
			}
		}
	}
	return nil
}

// dropConformTests deletes each conformance test from its worktree, when the run folder has the same text. So a
// worktree holds a forge file only while forge works there. A test that the run folder does not have, or has with
// another text, stays where it is, with a notice: the program deletes no work that it cannot put back.
func dropConformTests(run *store.Run, d *Deps, r *store.Round) error {
	tests, err := conformTests(*run, r.N)
	if err != nil {
		return err
	}
	for _, cl := range tests {
		rp := repoByName(*run, cl.Repo)
		target := repoFile(*run, cl.Repo, cl.Test)
		now, err := os.ReadFile(target)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		kept, err := os.ReadFile(conformCopyPath(*run, cl.Repo, cl.Test))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err != nil || string(kept) != string(now) {
			if err := logLine(run, d, r.N, "", "notice", fmt.Sprintf("the conformance test %s stays in the worktree: the run folder has no copy with the same text", cl.Test)); err != nil {
				return err
			}
			continue
		}
		if err := removeFileAndEmptyDirs(rp.Worktree, target); err != nil {
			return err
		}
	}
	return nil
}

// dropConformTestsOrNote deletes the conformance tests from the worktrees for a step that must go on in any case:
// the stop of a round, and the end of the review. A problem is a notice in the log, and the tests stay: git
// ignores them, so they still reach no commit.
func dropConformTestsOrNote(run *store.Run, d *Deps, r *store.Round) error {
	if err := dropConformTests(run, d, r); err != nil {
		return logLine(run, d, r.N, "", "notice", "the conformance tests stay in the worktrees: "+err.Error())
	}
	return nil
}

// RemoveConformTests deletes each conformance test of the run from its worktree, with or without a copy in the run
// folder. forge remove calls it: the run folder goes away, so no copy stays in any case.
func RemoveConformTests(run store.Run) error {
	r, ok, err := store.LatestRound(run)
	if err != nil || !ok {
		return err
	}
	tests, err := conformTests(run, r.N)
	if err != nil {
		return err
	}
	for _, cl := range tests {
		rp := repoByName(run, cl.Repo)
		if err := removeFileAndEmptyDirs(rp.Worktree, repoFile(run, cl.Repo, cl.Test)); err != nil {
			return err
		}
	}
	return nil
}

// removeFileAndEmptyDirs deletes one file of a worktree, then each folder above it that is empty now. It never
// deletes the worktree folder itself. A file that is not there is no error.
func removeFileAndEmptyDirs(worktree, file string) error {
	if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	root := filepath.Clean(worktree)
	for dir := filepath.Dir(file); within(root, dir) && filepath.Clean(dir) != root; dir = filepath.Dir(dir) {
		// A folder that still has a file is not deleted: os.Remove fails for it, and the walk ends.
		if err := os.Remove(dir); err != nil {
			break
		}
	}
	return nil
}

// taskConformTests returns the conformance tests that one plan task names in Files.
func taskConformTests(run store.Run, n int, task judge.Task) ([]judge.ConformLine, error) {
	tests, err := conformTests(run, n)
	if err != nil {
		return nil, err
	}
	var out []judge.ConformLine
	for _, cl := range tests {
		if cl.Repo == task.Repo && taskHasFile(task, cl.Test) {
			out = append(out, cl)
		}
	}
	return out, nil
}

// missingConformTests returns the conformance test paths of one plan task that are not in the worktree. The code
// node of the task must write each of them.
func missingConformTests(run store.Run, n int, task judge.Task) ([]string, error) {
	tests, err := taskConformTests(run, n, task)
	if err != nil {
		return nil, err
	}
	var missing []string
	for _, cl := range tests {
		if !exists(repoFile(run, cl.Repo, cl.Test)) {
			missing = append(missing, cl.Test)
		}
	}
	return missing, nil
}

// hasConformCopies reports whether the run folder has a copy of each conformance test of one plan task. A task
// with no conformance test has them all.
func hasConformCopies(run store.Run, n int, task judge.Task) (bool, error) {
	tests, err := taskConformTests(run, n, task)
	if err != nil {
		return false, err
	}
	for _, cl := range tests {
		if !exists(conformCopyPath(run, cl.Repo, cl.Test)) {
			return false, nil
		}
	}
	return true, nil
}

// prepareConformance makes the tables and the conformance tests ready for a test run: both are the ones of the
// program.
func prepareConformance(run *store.Run, d *Deps, r *store.Round) error {
	if err := buildTables(run, d, r); err != nil {
		return err
	}
	return putConformTests(run, d, r, true)
}

// ConformResult is the result of the conformance tests of one repo, for forge conform.
type ConformResult struct {
	Repo string
	// Tests lists the conformance files of the repo that the run covers: the tests, and the helpers that only
	// they use.
	Tests   []string
	Command string
	Ran     bool
	OK      bool
	// Reason says why the tests did not run.
	Reason string
	// Output is the file with the output of the test run.
	Output string
}

// Conform runs the conformance tests of a run outside a round, for example after a rebase or a change by hand.
// It builds the tables again from the model, puts the tests from the run folder into the worktrees, runs them in
// each repo, and deletes them from the worktrees again. It changes no code, no test, and no law. It holds the
// driver lock, so it is refused while a driver of the run is live.
func Conform(run store.Run, d *Deps) (results []ConformResult, err error) {
	unlock, err := store.Lock(run)
	if err != nil {
		return nil, err
	}
	defer unlock()
	r, ok, err := store.LatestRound(run)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errors.New("the run has no round, so it has no conformance test")
	}
	if r.Status == store.RoundRunning {
		return nil, errors.New("the round is running: wait for its end, or stop it with forge stop")
	}
	planText, err := readOptional(newestPlan(run, r.N))
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(planText) == "" {
		return nil, nil
	}
	// A plan with a problem gives no sure list of conformance tests. A plan from before the tests left the repos
	// is such a plan: its conformance lines have a table path. "No test" would be a wrong answer then.
	plan, problems := judge.ParsePlan(planText)
	if len(problems) > 0 {
		return nil, fmt.Errorf("the newest plan of the run has problems, so its conformance tests cannot run: %s", strings.Join(problems, "; "))
	}
	// The tests leave the worktrees again, also when a step below fails.
	defer func() {
		if dropErr := dropConformTests(&run, d, &r); dropErr != nil && err == nil {
			err = dropErr
		}
	}()
	if err := prepareConformance(&run, d, &r); err != nil {
		return nil, err
	}
	// With no table, no conformance line can be used, and the run would seem to have no test.
	idx, err := readTableIndex(run)
	if err != nil {
		return nil, err
	}
	if idx.Problem != "" {
		return nil, fmt.Errorf("the tables could not be built, so no conformance test can run: %s", idx.Problem)
	}
	tests, err := conformTests(run, r.N)
	if err != nil {
		return nil, err
	}
	for _, rp := range run.Repos {
		var named, onDisk []string
		for _, cl := range tests {
			if cl.Repo != rp.Name {
				continue
			}
			named = append(named, path.Clean(cl.Test))
			if exists(repoFile(run, cl.Repo, cl.Test)) {
				onDisk = append(onDisk, path.Clean(cl.Test))
			}
		}
		if len(named) == 0 {
			continue
		}
		res := ConformResult{Repo: rp.Name, Tests: named, Output: conformOutPath(run, rp.Name)}
		if len(onDisk) != len(named) {
			res.Reason = "the run folder has no copy of " + strings.Join(without(named, onDisk), ", ")
		} else if res.Command = gitx.ConfigTestCommand(run.Main, rp.Name); res.Command == "" {
			res.Command, res.Reason = testCommandFor(run, d, r.N, rp, strings.TrimSpace(plan.TestCommands[rp.Name]), onDisk)
		}
		if res.Command != "" {
			res.OK, err = gitx.RunTests(rp.Worktree, res.Command, d.AgentPath, res.Output, d.timeout(), "FORGE_RUN="+run.Dir)
			if err != nil {
				return results, err
			}
			res.Ran = true
		}
		results = append(results, res)
		if err := logLine(&run, d, r.N, "", "notice", "forge conform: "+rp.Name+": "+conformResultText(res)); err != nil {
			return results, err
		}
	}
	return results, nil
}

// conformResultText returns the result of one repo of forge conform in a few words.
func conformResultText(res ConformResult) string {
	switch {
	case !res.Ran:
		return "not run: " + res.Reason
	case res.OK:
		return "passed"
	}
	return "failed"
}

// without returns the entries of all that are not in some.
func without(all, some []string) []string {
	var out []string
	for _, a := range all {
		if !contains(some, a) {
			out = append(out, a)
		}
	}
	return out
}
