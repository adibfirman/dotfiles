package bendx

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPBTScriptProblems(t *testing.T) {
	cases := []struct {
		name        string
		script      string
		wantProblem string
	}{
		{
			name:   "valid script calling model def",
			script: "import * as fc from \"fast-check\";\nimport M from \"./model.mjs\";\nawait fc.assert(fc.property(fc.boolean(), (b) => M.toggle(b) !== b), { numRuns: 1000 });\n",
		},
		{
			name:        "missing model import",
			script:      "import * as fc from \"fast-check\";\nawait fc.assert(fc.property(fc.boolean(), () => true), { numRuns: 1000 });\n",
			wantProblem: `import the compiled model from "./model.mjs"`,
		},
		{
			name:        "imports model but never calls it",
			script:      "import * as fc from \"fast-check\";\nimport M from \"./model.mjs\";\n// M.fake()\nawait fc.assert(fc.property(fc.boolean(), () => true), { numRuns: 1000 });\n",
			wantProblem: "never calls a def of it",
		},
		{
			name:        "disables global plugins",
			script:      "import * as fc from \"fast-check\";\nimport M from \"./model.mjs\";\nawait fc.assert(fc.property(fc.boolean(), (b) => M.toggle(b) !== b), { numRuns: 1000, noGlobalPlugins: true });\n",
			wantProblem: "must not set noGlobalPlugins",
		},
		{
			name:        "constructs Bool as tagged object",
			script:      "import * as fc from \"fast-check\";\nimport M from \"./model.mjs\";\nawait fc.assert(fc.property(fc.constant({ $: \"True\" }), (b) => M.toggle(b) === false), { numRuns: 1000 });\n",
			wantProblem: "Bend compiles Bool to JS true/false",
		},
		{
			name:        "compares Bool via dollar tag",
			script:      "import * as fc from \"fast-check\";\nimport M from \"./model.mjs\";\nawait fc.assert(fc.property(fc.boolean(), (b) => M.toggle(b).$ === \"True\"), { numRuns: 1000 });\n",
			wantProblem: "Bend compiles Bool to JS true/false",
		},
		{
			name:        "compares Bool via optional chaining dollar tag",
			script:      "import * as fc from \"fast-check\";\nimport M from \"./model.mjs\";\nawait fc.assert(fc.property(fc.boolean(), (b) => M.toggle(b)?.$ !== 'False'), { numRuns: 1000 });\n",
			wantProblem: "Bend compiles Bool to JS true/false",
		},
		{
			name:   "allows non-Bool tagged constructors and comments",
			script: "import * as fc from \"fast-check\";\nimport M from \"./model.mjs\";\n// never use {$: \"True\"}\nawait fc.assert(fc.property(fc.constant({ $: \"Ok\" }), (x) => M.check(x).$ === \"Ok\"), { numRuns: 1000 });\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			problems := PBTScriptProblems(tc.script)
			got := strings.Join(problems, "; ")
			if tc.wantProblem == "" && got != "" {
				t.Fatalf("got problems %q, want none", got)
			}
			if tc.wantProblem != "" && !strings.Contains(got, tc.wantProblem) {
				t.Fatalf("problems = %q, want it to contain %q", got, tc.wantProblem)
			}
		})
	}
}

func TestRunPBTWithRealFastCheck(t *testing.T) {
	root, _, err := FindFastCheck(os.Getenv("PATH"))
	if err != nil {
		t.Skipf("fast-check not installed on this machine: %v", err)
	}
	lawsDir := t.TempDir()
	writeFile(t, filepath.Join(lawsDir, "MODEL.bend"), "import Base\ndef ok(n: U32) -> Bool:\n  True{}\n")

	// Fake Bend compiler that emits a real ES module when called with -o <out>.
	fakeCompile := func(dir string, args ...string) (int, string) {
		for i := 0; i+1 < len(args); i++ {
			if args[i] == "-o" {
				js := "export default { ok: (n) => n < 5, alwaysOk: (n) => n === n };\n"
				if err := os.WriteFile(args[i+1], []byte(js), 0o644); err != nil {
					return 1, err.Error()
				}
				return 0, ""
			}
		}
		return 0, "ALL PROOFS CHECK\n"
	}

	c := Checker{Exec: fakeCompile, FastCheckRoot: root, NodePath: os.Getenv("PATH")}

	t.Run("passing property runs 1000 times", func(t *testing.T) {
		slug := "always-ok"
		writeFile(t, filepath.Join(lawsDir, slug, "pbt.mjs"), `
import * as fc from "fast-check";
import M from "./model.mjs";
await fc.assert(fc.property(fc.integer({ min: 0, max: 100 }), (n) => M.alwaysOk(n)), { numRuns: 1000 });
`)
		res, err := c.RunPBT(lawsDir, slug, os.Getenv("PATH"))
		if err != nil {
			t.Fatalf("RunPBT: %v", err)
		}
		if !res.Passed || res.NumRuns != 1000 {
			t.Fatalf("res = %+v, want Passed=true NumRuns=1000", res)
		}
	})

	t.Run("failing property returns shrunk counterexample and seed", func(t *testing.T) {
		slug := "breaks-at-five"
		writeFile(t, filepath.Join(lawsDir, slug, "pbt.mjs"), `
import * as fc from "fast-check";
import M from "./model.mjs";
await fc.assert(fc.property(fc.integer({ min: 0, max: 100 }), (n) => M.ok(n)), { numRuns: 1000 });
`)
		res, err := c.RunPBT(lawsDir, slug, os.Getenv("PATH"))
		if err != nil {
			t.Fatalf("RunPBT: %v", err)
		}
		if res.Passed {
			t.Fatalf("res = %+v, want Passed=false", res)
		}
		if len(res.Runs) != 1 || !res.Runs[0].Failed {
			t.Fatalf("runs = %+v, want 1 failed run", res.Runs)
		}
		if res.Runs[0].CounterexamplePath == "" || string(res.Runs[0].Counterexample) != "[5]" {
			t.Fatalf("counterexample = %s path = %q, want [5] and non-empty path", string(res.Runs[0].Counterexample), res.Runs[0].CounterexamplePath)
		}
	})
}

func TestJudgeProofUnverifiedRequiresPBT(t *testing.T) {
	cases := []struct {
		name       string
		pbt        func(string, string) (PBTResult, error)
		wantKind   string
		wantDetail string
		wantRuns   int
	}{
		{
			name:       "missing pbt script fails",
			pbt:        func(string, string) (PBTResult, error) { return PBTResult{}, errors.New("pbt.mjs is missing") },
			wantKind:   "failed",
			wantDetail: "pbt check failed before UNVERIFIED",
		},
		{
			name: "counterexample from pbt fails with counterexample instruction",
			pbt: func(string, string) (PBTResult, error) {
				return PBTResult{
					Passed: false,
					Runs:   []PBTRun{{Failed: true, Seed: 42, CounterexamplePath: "0:1"}},
				}, nil
			},
			wantKind:   "failed",
			wantDetail: "VERDICT: COUNTEREXAMPLE",
		},
		{
			name: "fewer than 1000 runs fails",
			pbt: func(string, string) (PBTResult, error) {
				return PBTResult{Passed: true, NumRuns: 500, Runs: []PBTRun{{NumRuns: 500}}}, nil
			},
			wantKind:   "failed",
			wantDetail: "need at least 1000 passing runs",
		},
		{
			name: "1000 passing runs returns unverified with run count",
			pbt: func(string, string) (PBTResult, error) {
				return PBTResult{Passed: true, NumRuns: 1000, Runs: []PBTRun{{NumRuns: 1000}}}, nil
			},
			wantKind:   "unverified",
			wantDetail: "could not verify",
			wantRuns:   1000,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := newLawTree(t)
			atLaws, err := Hashes(root, "no-loss")
			if err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(root, "no-loss", "result.md"), "VERDICT: UNVERIFIED\nMUTATION: n/a\n")
			c := Checker{Exec: fakeBend(nil, nil), PBT: tc.pbt}
			got := c.JudgeProof(root, "no-loss", atLaws)
			if got.Kind != tc.wantKind {
				t.Fatalf("kind = %q (detail %q), want %q", got.Kind, got.Detail, tc.wantKind)
			}
			if !strings.Contains(got.Detail, tc.wantDetail) {
				t.Fatalf("detail = %q, want it to contain %q", got.Detail, tc.wantDetail)
			}
			if got.PBTRuns != tc.wantRuns {
				t.Fatalf("PBTRuns = %d, want %d", got.PBTRuns, tc.wantRuns)
			}
		})
	}
}
