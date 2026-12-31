package bendx

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// scriptHead has the imports that every script needs.
const scriptHead = `import * as fc from "fast-check";
import M from "./model.mjs";
import L from "./law.mjs";
import { RUNS, hit } from "./forge.mjs";
`

// toggleLaw is a law whose statement calls one def of the model and one def of the law file.
const toggleLaw = `import Base
import ../MODEL.bend as M

def inv_other(b: Bool) -> Bool:
  M.check(b)

def inv_on(b: Bool) -> Bool:
  b

# The law. It does not call M.fake(b).
law toggles:
  for b: Bool
  # M.fake(b) is not here
  {inv_on(M.toggle(b)) == True{} : Bool}
`

// TestPBTScriptProblems checks each rule for a script. The good script breaks none.
func TestPBTScriptProblems(t *testing.T) {
	const good = scriptHead + "// never use {$: \"True\"}\nawait fc.assert(fc.property(fc.boolean(), (b) => { hit(); return L.inv_on(M[\"toggle\"](b)); }), { numRuns: RUNS });\n"
	cases := []struct {
		name, old, new string
		want           []string
	}{
		{name: "a good script"},
		{name: "no model import", old: "import M from \"./model.mjs\";", want: []string{`must import the default export of "./model.mjs": the law names toggle`}},
		{name: "no law import", old: "import L from \"./law.mjs\";", want: []string{`must import the default export of "./law.mjs": the law names inv_on`}},
		{name: "no hit import", old: "RUNS, hit", new: "RUNS", want: []string{`must import { RUNS, hit } from "./forge.mjs"`}},
		{name: "a copy of the def of the law", old: "L.inv_on(", new: "inv_on(", want: []string{"never calls L.inv_on of ./law.mjs"}},
		{name: "a copy of the def of the model", old: "M[\"toggle\"](b)", new: "!b /* M.toggle(b) */", want: []string{"never calls M.toggle of ./model.mjs"}},
		{name: "another def with a longer name", old: "M[\"toggle\"](b)", new: "M.toggle_all(b)", want: []string{"never calls M.toggle of ./model.mjs"}},
		{name: "global plugins off", old: "numRuns: RUNS", new: "numRuns: RUNS, noGlobalPlugins: true", want: []string{"must not use noGlobalPlugins"}},
		{name: "new global settings", old: "await", new: "fc.configureGlobal({ seed: 1 });\nawait", want: []string{"must not use configureGlobal"}},
		{name: "a Bool made as an object", old: "fc.boolean()", new: "fc.constant({ $: \"True\" })", want: []string{"Bend compiles Bool to JS true/false"}},
		{name: "a Bool compared as an object", old: "return L", new: "return b?.$ !== 'False' && L", want: []string{"Bend compiles Bool to JS true/false"}},
		{name: "a constructor that is no Bool", old: "fc.boolean()", new: "fc.constant({ $: \"Ok\" })"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			script := good
			if tc.old != "" {
				if !strings.Contains(good, tc.old) {
					t.Fatalf("the good script has no %q", tc.old)
				}
				script = strings.Replace(good, tc.old, tc.new, 1)
			}
			got := PBTScriptProblems(script, toggleLaw)
			if len(got) != len(tc.want) {
				t.Fatalf("problems = %q, want %d: %q", got, len(tc.want), tc.want)
			}
			for i, want := range tc.want {
				if !strings.Contains(got[i], want) {
					t.Fatalf("problem %d = %q, want it to contain %q", i, got[i], want)
				}
			}
		})
	}
}

// pbtLaw writes a law folder with one script, and returns the laws folder. The model text is not compiled: the fake
// Bend of compileTo gives the JavaScript.
func pbtLaw(t *testing.T, script string) string {
	t.Helper()
	lawsDir := t.TempDir()
	writeFile(t, filepath.Join(lawsDir, "MODEL.bend"), "import Base\ndef ok(n: Nat) -> Bool:\n  Nat.is_ge(4n, n)\n")
	writeFile(t, filepath.Join(lawsDir, "cap", "LAWS.bend"), "import Base\nimport ../MODEL.bend as M\n\nlaw cap:\n  for n: Nat\n  {M.ok(n) == True{} : Bool}\n")
	if script != "" {
		writeFile(t, filepath.Join(lawsDir, "cap", "pbt.mjs"), scriptHead+script)
	}
	return lawsDir
}

// compileTo is a Bend that compiles every law file to this JavaScript.
func compileTo(t *testing.T, js string) Exec {
	return func(dir string, args ...string) (int, string) {
		if len(args) != 3 || args[0] != "LAWS.bend" || args[1] != "-o" {
			t.Errorf("bend %v, want a compile", args)
			return 1, "no compile"
		}
		if err := os.WriteFile(args[2], []byte(js), 0o644); err != nil {
			return 1, err.Error()
		}
		return 0, ""
	}
}

// TestRunPBTWithRealFastCheck runs real scripts with the real fast-check, and a fake Bend.
func TestRunPBTWithRealFastCheck(t *testing.T) {
	root, _, err := FindFastCheck(os.Getenv("PATH"))
	if err != nil {
		t.Skipf("fast-check not installed on this machine: %v", err)
	}
	const property = "await fc.assert(fc.property(fc.integer({ min: 0, max: 99 }), (n) => { if (n >= 50) hit(); return M.ok(n); }), { numRuns: RUNS });\n"
	tests := []struct {
		name, js, script string
		want             PBTResult
		wantError        string
	}{
		{name: "a pass counts the inputs that reach the condition", js: "() => true", script: property, want: PBTResult{Passed: true, NumRuns: 1000}},
		{name: "a failure has the smallest input", js: "(n) => n < 5", script: property, want: PBTResult{Runs: []PBTRun{{Failed: true, Counterexample: json.RawMessage("[5]")}}}},
		{name: "no script", wantError: "pbt.mjs is missing in laws/cap"},
		{name: "a script with no property", js: "() => true", script: "M.ok(1);\n", wantError: "pbt.mjs has no fc.assert call"},
		{name: "a script that stops node", js: "() => true", script: "M.ok(1);\nprocess.exit(0);\n", wantError: "pbt.mjs ended node before the end of the check"},
		{name: "a script with a wrong name", js: "() => true", script: "M.ok(1);\nnope();\n", wantError: "nope is not defined"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lawsDir := pbtLaw(t, tt.script)
			c := Checker{Exec: compileTo(t, "export default { \"../MODEL:ok\": "+tt.js+", other: () => 1 };\n"), FastCheckRoot: root, NodePath: os.Getenv("PATH"), PBTRuns: 1000}
			got, err := c.RunPBT(lawsDir, "cap", "")
			if err != nil {
				t.Fatalf("RunPBT: %v", err)
			}
			if got.Passed != tt.want.Passed || !strings.Contains(got.Error, tt.wantError) {
				t.Fatalf("result = %+v, want %+v with the error %q", got, tt.want, tt.wantError)
			}
			if tt.want.NumRuns > 0 && (got.NumRuns != tt.want.NumRuns || got.Hits < 300 || got.Hits > 700) {
				t.Fatalf("runs = %d, hits = %d, want 1000 runs and about 500 hits", got.NumRuns, got.Hits)
			}
			if len(tt.want.Runs) > 0 {
				run, found := got.counterexample()
				if !found || string(run.Counterexample) != string(tt.want.Runs[0].Counterexample) || run.CounterexamplePath == "" {
					t.Fatalf("run = %+v, want the counterexample %s with its path", run, tt.want.Runs[0].Counterexample)
				}
				again, err := c.RunPBT(lawsDir, "cap", "")
				if next, _ := again.counterexample(); err != nil || next.Seed != run.Seed || next.CounterexamplePath != run.CounterexamplePath {
					t.Fatalf("a second run gives %+v, %v, want the same as %+v", next, err, run)
				}
			}
		})
	}
}

// TestRunPBTWithRealBend judges a real script on a real model: a good script fails on a broken model, and a script
// that reads nothing of the law does not.
func TestRunPBTWithRealBend(t *testing.T) {
	if _, err := os.Stat(bendBin()); err != nil {
		t.Skipf("bend not installed on this machine: %v", err)
	}
	root, _, err := FindFastCheck(os.Getenv("PATH"))
	if err != nil {
		t.Skipf("fast-check not installed on this machine: %v", err)
	}
	for name, tt := range map[string]struct{ body, result, text string }{
		"strong": {"if (n >= 4) hit(); return L.inv_small(n) === M.ok(n);", PBTStrong, "line 3 of MODEL.bend"},
		"weak":   {"hit(); return typeof L.inv_small(n) === typeof M.ok(n);", PBTWeak, "the script also passes on all 2 broken models"},
	} {
		t.Run(name, func(t *testing.T) {
			lawsDir := pbtLaw(t, "await fc.assert(fc.property(fc.nat(9), (n) => { "+tt.body+" }), { numRuns: RUNS });\n")
			writeFile(t, filepath.Join(lawsDir, "MODEL.bend"), "import Base\ndef ok(n: Nat) -> Bool:\n  Nat.is_gt(4n, n)\n")
			writeFile(t, filepath.Join(lawsDir, "cap", "LAWS.bend"), "import Base\nimport ../MODEL.bend as M\n\ndef inv_small(n: Nat) -> Bool:\n  Nat.is_le(n, 3n)\n\nlaw cap:\n  for n: Nat\n  {inv_small(n) == M.ok(n) : Bool}\n")
			v, err := Checker{FastCheckRoot: root, NodePath: os.Getenv("PATH"), PBTRuns: 500}.JudgePBT(lawsDir, "cap", []string{"ok"})
			if err != nil || v.Result != tt.result || !strings.Contains(v.Caught+v.Reason, tt.text) {
				t.Fatalf("verdict = %+v, err = %v, want %s with %q", v, err, tt.result, tt.text)
			}
		})
	}
}

// TestJudgePBT checks each result of a script, with a fake run of it.
func TestJudgePBT(t *testing.T) {
	pass := PBTResult{Passed: true, NumRuns: 1000, Hits: 100, Runs: []PBTRun{{NumRuns: 1000}}}
	fails := PBTResult{NumRuns: 3, Runs: []PBTRun{{Failed: true, NumRuns: 3, Seed: 7, CounterexamplePath: "2:1", Counterexample: json.RawMessage("[5]"), Message: "Property failed"}}}
	crash := PBTResult{Runs: []PBTRun{{Failed: true, Counterexample: json.RawMessage("[5]"), Message: "RangeError: Maximum call stack size exceeded"}}}
	few, rare := pass, pass
	few.NumRuns, rare.Hits = 999, 99
	refused := fmt.Errorf("%w: a type error", errModelRefused)
	tests := []struct {
		name         string
		real, broken PBTResult
		realErr      error
		brokenErr    error
		want         string
		text         string
		wantErr      string
	}{
		{name: "it fails on a broken model", real: pass, broken: fails, want: PBTStrong, text: "ok, line 3 of MODEL.bend: a condition is inverted"},
		{name: "it fails on the model", real: fails, broken: fails, want: PBTCounterexample, text: "Property failed"},
		{name: "it passes on each broken model", real: pass, broken: pass, want: PBTWeak, text: "also passes on all 2 broken models"},
		{name: "too few inputs", real: few, broken: fails, want: PBTWeak, text: "tried 999 inputs, and it needs 1000"},
		{name: "too few inputs reach the condition", real: rare, broken: fails, want: PBTWeak, text: "only 99 of 1000 inputs reach the condition"},
		{name: "a fault in the script", real: PBTResult{Error: "boom"}, broken: fails, want: PBTWeak, text: "boom"},
		{name: "too many inputs skipped", real: PBTResult{Runs: []PBTRun{{Failed: true, Counterexample: json.RawMessage("null")}}}, broken: fails, want: PBTWeak, text: "skips too many inputs"},
		{name: "Bend refuses each broken model", real: pass, brokenErr: refused, want: PBTWeak, text: "no part of ok can be broken"},
		{name: "a crash of a broken model is no catch", real: pass, broken: crash, want: PBTWeak, text: "no part of ok can be broken"},
		{name: "the check cannot run", realErr: errors.New("no fast-check"), wantErr: "no fast-check"},
		{name: "the check of a broken model cannot run", real: pass, brokenErr: errors.New("no node"), wantErr: "no node"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := Checker{PBTRuns: 1000, PBT: func(_, _, model string) (PBTResult, error) {
				if model == "" {
					return tt.real, tt.realErr
				}
				return tt.broken, tt.brokenErr
			}}
			v, err := c.JudgePBT(pbtLaw(t, ""), "cap", []string{"ok"})
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || v.Result != tt.want || !strings.Contains(v.Caught+v.Reason, tt.text) {
				t.Fatalf("verdict = %+v, err = %v, want %s with %q", v, err, tt.want, tt.text)
			}
		})
	}
}
