package bendx

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Param is one parameter of a def of the model: its name and the text of its type.
type Param struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// Sig is the first line of a def of the model: its name, its parameters, and the text of its result type.
type Sig struct {
	Name   string
	Params []Param
	Result string
}

// TableParam is one parameter of a conformance table, with the values that the table uses for it. Kind is "bool",
// "enum" (Names holds the constructors of the type), or "number" (Numbers holds the values that the map names).
type TableParam struct {
	Name    string   `json:"name"`
	Type    string   `json:"type"`
	Kind    string   `json:"kind"`
	Names   []string `json:"names,omitempty"`
	Numbers []int64  `json:"numbers,omitempty"`
}

// TableDef is one def of the model that gets a conformance table.
type TableDef struct {
	Name   string       `json:"name"`
	Params []TableParam `json:"params"`
	Result string       `json:"result"`
}

// Row is one row of a conformance table: the input values in parameter order, and the value that the model gives
// for them. Error is set when the model stops for that input, and Out is then empty.
type Row struct {
	In    []json.RawMessage `json:"in"`
	Out   json.RawMessage   `json:"out,omitempty"`
	Error string            `json:"error,omitempty"`
}

// maxTableRows is the most rows that one table can have. A def with more lists of input values gets no table.
const maxTableRows = 10000

// tablesTimeout stops a node run that hangs.
const tablesTimeout = 2 * time.Minute

var (
	sigLine  = regexp.MustCompile(`^def\s+([A-Za-z_][A-Za-z0-9_.]*)\s*\((.*)\)\s*->\s*(.+?)\s*:$`)
	enumCase = regexp.MustCompile(`^([A-Z][A-Za-z0-9_]*)\{\s*\}$`)
)

// Sigs returns the first line of each top-level def of a Bend text that has its parameters and its result type on
// one line, in file order. A def with another form is left out.
func Sigs(text string) []Sig {
	var out []Sig
	for _, raw := range strings.Split(text, "\n") {
		m := sigLine.FindStringSubmatch(strings.TrimRight(stripComment(raw), " \t"))
		if m == nil {
			continue
		}
		sig := Sig{Name: m[1], Result: m[3]}
		ok := true
		for _, part := range splitParams(m[2]) {
			name, typ, found := strings.Cut(part, ":")
			name, typ = strings.TrimSpace(name), strings.TrimSpace(typ)
			if !found || name == "" || typ == "" {
				ok = false
				break
			}
			sig.Params = append(sig.Params, Param{Name: name, Type: typ})
		}
		if ok {
			out = append(out, sig)
		}
	}
	return out
}

// splitParams splits the parameter text of a def at each comma that is not inside brackets. The arrow of a function
// type is not a bracket.
func splitParams(s string) []string {
	var out []string
	depth, start := 0, 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '<', '(', '[', '{':
			depth++
		case '>':
			if i == 0 || s[i-1] != '-' {
				depth--
			}
		case ')', ']', '}':
			depth--
		case ',':
			if depth == 0 {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	if strings.TrimSpace(s[start:]) != "" {
		out = append(out, s[start:])
	}
	return out
}

// EnumTypes returns each type of a Bend text whose every constructor has no field, with the names of its
// constructors in file order. Such a type has a finite list of values. A type with a type parameter is left out.
func EnumTypes(text string) map[string][]string {
	out := map[string][]string{}
	current, plain := "", true
	var names []string
	flush := func() {
		if current != "" && plain && len(names) > 0 {
			out[current] = names
		}
		current, plain, names = "", true, nil
	}
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimRight(stripComment(raw), " \t")
		if strings.TrimSpace(line) == "" {
			continue
		}
		if strings.TrimLeft(line, " \t") == line {
			flush()
			if m := typeName.FindStringSubmatch(line); m != nil && !strings.Contains(line, "<") {
				current = m[1]
			}
			continue
		}
		if current == "" {
			continue
		}
		if m := enumCase.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			names = append(names, m[1])
		} else {
			plain = false
		}
	}
	flush()
	return out
}

// TableFor returns the table def of a def of the model, or the reason why the def gets no table. Each parameter
// needs a finite list of values: an enum type of the model, Bool, or a number type (Nat or U32) with the values that
// the map names for it. numbers holds those values by "def.parameter".
func TableFor(sig Sig, enums map[string][]string, numbers map[string][]int64) (TableDef, string) {
	if strings.Contains(sig.Result, "->") {
		return TableDef{}, "the result is a function"
	}
	def := TableDef{Name: sig.Name, Result: sig.Result, Params: []TableParam{}}
	rows := 1
	for _, p := range sig.Params {
		if strings.HasPrefix(p.Name, "-") || strings.HasPrefix(p.Name, "~") {
			return TableDef{}, fmt.Sprintf("the parameter %s is not a value at run time", p.Name)
		}
		typ := strings.TrimPrefix(p.Type, "+")
		tp := TableParam{Name: strings.TrimPrefix(p.Name, "+"), Type: typ}
		count := 0
		switch {
		case typ == "Bool":
			tp.Kind, count = "bool", 2
		case len(enums[typ]) > 0:
			tp.Kind, tp.Names = "enum", enums[typ]
			count = len(tp.Names)
		case typ == "Nat" || typ == "U32":
			tp.Kind, tp.Numbers = "number", numbers[sig.Name+"."+tp.Name]
			count = len(tp.Numbers)
			if count == 0 {
				return TableDef{}, fmt.Sprintf("the parameter %s has the type %s, and model.md names no values for it under ## Values", tp.Name, typ)
			}
		default:
			return TableDef{}, fmt.Sprintf("the parameter %s has the type %s, which has no finite list of values", tp.Name, typ)
		}
		rows *= count
		if rows > maxTableRows {
			return TableDef{}, fmt.Sprintf("the table would have more than %d rows", maxTableRows)
		}
		def.Params = append(def.Params, tp)
	}
	return def, ""
}

// tablesScript is the node program that calls each def of the compiled model for each list of input values. It
// writes a value of the model as plain JSON: a constructor with no field is its name.
const tablesScript = `import M from "./model.mjs";
import { readFileSync } from "node:fs";

const defs = JSON.parse(readFileSync("./request.json", "utf8"));

function values(p) {
  if (p.kind === "bool") return [true, false];
  if (p.kind === "enum") return p.names.map((n) => ({ $: n }));
  return p.numbers;
}

function encode(v) {
  if (v === null || typeof v !== "object") return v;
  const keys = Object.keys(v);
  if (typeof v.$ === "string" && keys.length === 1) return v.$;
  const out = {};
  for (const k of keys) out[k] = k === "$" ? v.$ : encode(v[k]);
  return out;
}

function product(lists) {
  return lists.reduce((acc, list) => acc.flatMap((row) => list.map((v) => [...row, v])), [[]]);
}

const tables = {};
for (const def of defs) {
  const rows = [];
  for (const args of product(def.params.map(values))) {
    const row = { in: args.map(encode) };
    try {
      row.out = encode(M[def.name](...args));
    } catch (e) {
      row.error = String(e);
    }
    rows.push(row);
  }
  tables[def.name] = rows;
}
process.stdout.write(JSON.stringify(tables));
`

// TableRows compiles MODEL.bend of lawsDir to JavaScript and runs each def for each list of its input values. It
// returns the rows by def name. path is the PATH in which node is found. It needs the Bend binary and node.
func (c Checker) TableRows(lawsDir string, defs []TableDef, path string) (map[string][]Row, error) {
	if len(defs) == 0 {
		return map[string][]Row{}, nil
	}
	tmp, err := os.MkdirTemp("", "forge-tables-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	if code, out := c.run(lawsDir, "MODEL.bend", "-o", filepath.Join(tmp, "model.mjs")); code != 0 {
		return nil, fmt.Errorf("Bend cannot compile MODEL.bend to JavaScript: %s", tailJoined(out, 5))
	}
	request, err := json.Marshal(defs)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(tmp, "request.json"), request, 0o644); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(tmp, "tables.mjs"), []byte(tablesScript), 0o644); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), tablesTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, nodeBin(path), "tables.mjs")
	cmd.Dir = tmp
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("node cannot run the model: %v: %s", err, tailJoined(stderr.String(), 5))
	}
	rows := map[string][]Row{}
	if err := json.Unmarshal(stdout.Bytes(), &rows); err != nil {
		return nil, fmt.Errorf("the table output of node is not JSON: %w", err)
	}
	return rows, nil
}

// nodeBin finds node in the folders of path. With no node there, it returns the plain name, so that the PATH of
// the program is used.
func nodeBin(path string) string {
	for _, dir := range filepath.SplitList(path) {
		if p := filepath.Join(dir, "node"); dir != "" && exists(p) {
			return p
		}
	}
	return "node"
}
