// The conformance tables: the program builds one table from the model for each operation with a finite list of
// inputs. The tables live only in the run folder.

package drive

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"forge/internal/bendx"
	"forge/internal/judge"
	"forge/internal/store"
	"forge/internal/tasks"
)

// tableNote is the note at the top of each conformance table. It says how to read the values.
const tableNote = "The forge program wrote this file from the model. Do not edit it. Each row has the input values of the operation in parameter order, and the output that the model gives. A constructor with no field is its name. A constructor with fields is an object with \"$\" and its fields. When the model stops for an input, the row has \"error\" and no \"out\"."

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
