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
	"forge/internal/judge"
	"forge/internal/store"
	"forge/internal/tasks"
)

// tableNote is the note at the top of each conformance table. It says how to read the values.
const tableNote = "The forge program wrote this file from the model. Do not edit it. Each row has the input values of the operation in parameter order, and the output that the model gives. A constructor with no field is its name. A constructor with fields is an object with \"$\" and its fields. When the model stops for an input, the row has \"error\" and no \"out\"."

// tableFile is one conformance table, as laws/tables/<def>.json and as its copy in a repo.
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
// one line. Both paths of a line stay inside the repo, the table path ends with .json, and one task of the repo
// names both paths in Files.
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
		case !inRepo(cl.Fixture) || !strings.HasSuffix(cl.Fixture, ".json"):
			problems = append(problems, fmt.Sprintf("the table file of %s must be a .json path inside the repo, and the plan names %s", cl.Def, cl.Fixture))
		case !inRepo(cl.Test) || path.Clean(cl.Test) == path.Clean(cl.Fixture):
			problems = append(problems, fmt.Sprintf("the test file of %s must be a path inside the repo that is not the table file, and the plan names %s", cl.Def, cl.Test))
		case !taskNamesBoth(plan, cl):
			problems = append(problems, fmt.Sprintf("no task of repo %s names both %s and %s in Files", cl.Repo, cl.Fixture, cl.Test))
		}
	}
	return problems
}

// inRepo reports whether a path of a plan is a relative path that stays inside its repo.
func inRepo(p string) bool {
	clean := path.Clean(p)
	return p != "" && !path.IsAbs(clean) && clean != ".." && !strings.HasPrefix(clean, "../")
}

// taskNamesBoth reports whether one task of the repo of the line names the table file and the test file in Files.
func taskNamesBoth(plan judge.Plan, cl judge.ConformLine) bool {
	for _, t := range plan.Tasks {
		if t.Repo != cl.Repo {
			continue
		}
		fixture, test := false, false
		for _, f := range t.Files {
			fixture = fixture || path.Clean(f) == path.Clean(cl.Fixture)
			test = test || path.Clean(f) == path.Clean(cl.Test)
		}
		if fixture && test {
			return true
		}
	}
	return false
}

// conformLines returns the conformance lines of the newest plan up to round n that the program can use: the def has
// a table, both paths stay inside the repo, and the repo is in the run.
func conformLines(run store.Run, n int) ([]judge.ConformLine, error) {
	planPath := newestPlan(run, n)
	if planPath == "" {
		return nil, nil
	}
	text, err := readOptional(planPath)
	if err != nil {
		return nil, err
	}
	plan, _ := judge.ParsePlan(text)
	var out []judge.ConformLine
	for _, cl := range plan.Conformance {
		if exists(tablePath(run, cl.Def)) && inRepo(cl.Fixture) && inRepo(cl.Test) && repoByName(run, cl.Repo) != nil {
			out = append(out, cl)
		}
	}
	return out, nil
}

// repoFile returns the full path of a plan path in the worktree of its repo.
func repoFile(run store.Run, repo, rel string) string {
	return filepath.Join(repoByName(run, repo).Worktree, filepath.FromSlash(path.Clean(rel)))
}

// writeFixtures copies each conformance table into its repo, at the path that the plan names. The file in the repo
// is always the table of the program: a changed file is written again.
func writeFixtures(run store.Run, n int) error {
	lines, err := conformLines(run, n)
	if err != nil {
		return err
	}
	for _, cl := range lines {
		table, err := os.ReadFile(tablePath(run, cl.Def))
		if err != nil {
			return err
		}
		target := repoFile(run, cl.Repo, cl.Fixture)
		if now, err := os.ReadFile(target); err == nil && string(now) == string(table) {
			continue
		}
		if err := writeText(target, string(table)); err != nil {
			return err
		}
	}
	return nil
}

// conformCopyPath returns the copy of a conformance test that the program keeps in the round folder.
func conformCopyPath(run store.Run, n int, def string) string {
	return filepath.Join(run.RoundDir(n), "conform", def+".test")
}

// keepConformTests saves a copy of each conformance test that exists now. It runs when a code node is done, and
// when a fix node of the review is done: these nodes may write the test.
func keepConformTests(run store.Run, n int) error {
	lines, err := conformLines(run, n)
	if err != nil {
		return err
	}
	for _, cl := range lines {
		text, err := os.ReadFile(repoFile(run, cl.Repo, cl.Test))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if err := writeText(conformCopyPath(run, n, cl.Def), string(text)); err != nil {
			return err
		}
	}
	return nil
}

// restoreConformTests puts a conformance test back when it differs from the copy of the program. A fix node for
// failing tests runs between the copy and the test run, so it cannot make a conformance test pass by a change of
// the test.
func restoreConformTests(run *store.Run, d *Deps, r *store.Round) error {
	lines, err := conformLines(*run, r.N)
	if err != nil {
		return err
	}
	for _, cl := range lines {
		kept, err := os.ReadFile(conformCopyPath(*run, r.N, cl.Def))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		target := repoFile(*run, cl.Repo, cl.Test)
		if now, err := os.ReadFile(target); err == nil && string(now) == string(kept) {
			continue
		}
		if err := writeText(target, string(kept)); err != nil {
			return err
		}
		if err := logLine(run, d, r.N, "tests", "notice", fmt.Sprintf("the conformance test %s changed after its task: the program put it back", cl.Test)); err != nil {
			return err
		}
	}
	return nil
}

// prepareConformance makes the tables, the table files in the repos, and the conformance tests ready for a test
// run: all three are the ones of the program.
func prepareConformance(run *store.Run, d *Deps, r *store.Round) error {
	if err := buildTables(run, d, r); err != nil {
		return err
	}
	if err := writeFixtures(*run, r.N); err != nil {
		return err
	}
	return restoreConformTests(run, d, r)
}
