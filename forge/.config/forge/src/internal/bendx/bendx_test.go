package bendx

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	modelText       = "def stock(s) -> Bool:\n  s.n >= 0\n\ndef step(s):\n  s.n + 1\n"
	mutantModelText = "def stock(s) -> Bool:\n  s.n >= 0\n\ndef step(s):\n  s.n\n"
	lawText         = "check: M.stock(s)\n"
	passResult      = "VERDICT: PASS\nMUTATION: caught\n"
)

// bendRun is the exit code and output that the fake Bend gives for a LAWS.bend run.
type bendRun struct {
	code int
	out  string
}

// writeFile writes a text file, and makes its folder first.
func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// newLawTree builds a laws folder: the shared model, and one law folder "no-loss" with a passing proof and a mutant model.
func newLawTree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "MODEL.bend"), modelText)
	law := filepath.Join(root, "no-loss")
	writeFile(t, filepath.Join(law, "LAWS.bend"), lawText)
	writeFile(t, filepath.Join(law, "PROOF.bend"), "proof\n")
	writeFile(t, filepath.Join(law, "result.md"), passResult)
	writeFile(t, filepath.Join(law, "mutant", "MODEL.bend"), mutantModelText)
	return root
}

// addLaw adds a second law folder with a law and a proof.
func addLaw(t *testing.T, root, slug string) {
	t.Helper()
	writeFile(t, filepath.Join(root, slug, "LAWS.bend"), lawText)
	writeFile(t, filepath.Join(root, slug, "PROOF.bend"), "proof\n")
}

// fakeBend answers a Bend run by the name of its folder. verdicts gives PASS, FAIL, or ERROR for the PROOF.bend run
// of a folder. With no entry, the folder "check" fails, as the copy of a law next to a caught mutant does, and every
// other folder passes. The key "model:<folder>" with FAIL makes the MODEL.bend run of that folder fail.
// laws gives the answer of a LAWS.bend run. A folder with no entry in laws is accepted.
func fakeBend(verdicts map[string]string, laws map[string]bendRun) Exec {
	return func(dir string, args ...string) (int, string) {
		name := filepath.Base(dir)
		switch args[0] {
		case "PROOF.bend":
			switch verdicts[name] {
			case "PASS":
				return 0, "ALL PROOFS CHECK\n"
			case "FAIL":
				return 1, "SOME PROOFS FAIL\n"
			case "ERROR":
				return 1, "unexpected output\n"
			}
			if name == "check" {
				return 1, "SOME PROOFS FAIL\n"
			}
			return 0, "ALL PROOFS CHECK\n"
		case "MODEL.bend":
			if verdicts["model:"+name] == "FAIL" {
				return 1, "SOME PROOFS FAIL\n"
			}
			return 0, "ALL PROOFS CHECK\n"
		}
		if r, ok := laws[name]; ok {
			return r.code, r.out
		}
		return 0, ""
	}
}

func TestVerdictFailWinsOverCheck(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "PROOF.bend"), "proof\n")
	c := Checker{Exec: func(string, ...string) (int, string) {
		return 1, "ALL PROOFS CHECK\nSOME PROOFS FAIL\n"
	}}
	verdict, _, err := c.Verdict(dir)
	if err != nil {
		t.Fatal(err)
	}
	if verdict != "FAIL" {
		t.Fatalf("verdict = %q, want FAIL", verdict)
	}
}

func TestVerdictWritesOutput(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "PROOF.bend"), "proof\n")
	const out = "line one\nALL PROOFS CHECK\n"
	c := Checker{Exec: func(string, ...string) (int, string) { return 0, out }}
	verdict, _, err := c.Verdict(dir)
	if err != nil {
		t.Fatal(err)
	}
	if verdict != "PASS" {
		t.Fatalf("verdict = %q, want PASS", verdict)
	}
	saved, err := os.ReadFile(filepath.Join(dir, "bend.out"))
	if err != nil {
		t.Fatal(err)
	}
	if string(saved) != out {
		t.Fatalf("bend.out = %q, want %q", saved, out)
	}
}

func TestVerdictNeedsProof(t *testing.T) {
	c := Checker{Exec: func(string, ...string) (int, string) {
		t.Fatal("bend must not run without PROOF.bend")
		return 0, ""
	}}
	if _, _, err := c.Verdict(t.TempDir()); err == nil {
		t.Fatal("want an error when PROOF.bend is missing")
	}
}

func TestLawsAccepted(t *testing.T) {
	cases := []struct {
		name string
		run  bendRun
		want bool
	}{
		{"exit zero", bendRun{0, ""}, true},
		{"only the open-law count", bendRun{1, "Error: 3 TODO found.\n"}, true},
		{"a syntax error", bendRun{1, "Error: unexpected token\n"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, "LAWS.bend"), lawText)
			c := Checker{Exec: fakeBend(nil, map[string]bendRun{filepath.Base(dir): tc.run})}
			ok, _ := c.LawsAccepted(dir)
			if ok != tc.want {
				t.Fatalf("accepted = %v, want %v", ok, tc.want)
			}
		})
	}
}

func TestUsedInvariantNames(t *testing.T) {
	cases := []struct {
		name string
		text string
		want []string
	}{
		{"a use", "check: M.stock(s)\n", []string{"stock"}},
		{"a use in a comment does not count", "# M.stock is here\ncheck: 1\n", nil},
		{"run, init and step count too", "run: M.run\ninit: M.init\nstep: M.step\n", []string{"run", "init", "step"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := UsedInvariantNames(tc.text); !slices.Equal(got, tc.want) {
				t.Fatalf("names = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestDefLinesAndIsConstantTrue(t *testing.T) {
	t.Run("a True body is constant", func(t *testing.T) {
		lines := DefLines("def stock(s) -> Bool:\n  True{}\n\ndef other(s):\n  s.n\n", "stock")
		if !IsConstantTrue(lines) {
			t.Fatalf("IsConstantTrue(%q) = false, want true", lines)
		}
	})
	t.Run("a body that reads the state is not constant", func(t *testing.T) {
		lines := DefLines("def stock(s) -> Bool:\n  s.n >= 0\n", "stock")
		if IsConstantTrue(lines) {
			t.Fatalf("IsConstantTrue(%q) = true, want false", lines)
		}
	})
	t.Run("a comment at column zero does not end the def", func(t *testing.T) {
		lines := DefLines("def stock(s) -> Bool:\n# a note at column zero\n  s.n >= 0\n\ndef other(s):\n  s.n\n", "stock")
		if !slices.Contains(lines, "  s.n >= 0") {
			t.Fatalf("def lines = %q, want the body after the comment", lines)
		}
		if IsConstantTrue(lines) {
			t.Fatal("a def with a state read must not be constant")
		}
	})
}

func TestCheckLaws(t *testing.T) {
	cases := []struct {
		name     string
		model    string
		law      string
		laws     map[string]bendRun
		wantText string
	}{
		{"a law with no M.<name>", modelText, "run: 1\n", nil, "uses no def of the model"},
		{"a law with its own invariant that uses only run and init", modelText, "check: inv(M.run(es, M.init()))\n", nil, ""},
		{"a law on an always-true invariant", "def stock(s) -> Bool:\n  True{}\n", lawText, nil, "always true"},
		{"a law that Bend rejects", modelText, lawText,
			map[string]bendRun{"no-loss": {1, "Error: 2 syntax problems\n"}}, "Bend rejects"},
		{"a good law", modelText, lawText, nil, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeFile(t, filepath.Join(root, "MODEL.bend"), tc.model)
			writeFile(t, filepath.Join(root, "no-loss", "LAWS.bend"), tc.law)
			c := Checker{Exec: fakeBend(nil, tc.laws)}
			problems := c.CheckLaws(root, []string{"no-loss"})
			if tc.wantText == "" {
				if len(problems) != 0 {
					t.Fatalf("problems = %v, want none", problems)
				}
				return
			}
			if len(problems) != 1 || problems[0].Slug != "no-loss" || !strings.Contains(problems[0].Text, tc.wantText) {
				t.Fatalf("problems = %v, want one problem for no-loss containing %q", problems, tc.wantText)
			}
		})
	}
}

func TestNeedsProof(t *testing.T) {
	// storedFor builds a tree with two laws and the hashes that a proof run stored.
	storedFor := func(t *testing.T) (string, map[string]Hash) {
		root := newLawTree(t)
		addLaw(t, root, "other")
		stored := map[string]Hash{}
		for _, s := range []string{"no-loss", "other"} {
			h, err := Hashes(root, s)
			if err != nil {
				t.Fatal(err)
			}
			stored[s] = h
		}
		return root, stored
	}
	cases := []struct {
		name   string
		change func(t *testing.T, root string)
		drop   string // a law whose stored hash is removed, as if it had never been proved
		want   []string
	}{
		{name: "unchanged files are not listed", want: nil},
		{name: "a changed law is listed", want: []string{"no-loss"},
			change: func(t *testing.T, root string) {
				writeFile(t, filepath.Join(root, "no-loss", "LAWS.bend"), "check: M.stock(s) # changed\n")
			}},
		{name: "a changed model lists every law", want: []string{"no-loss", "other"},
			change: func(t *testing.T, root string) {
				writeFile(t, filepath.Join(root, "MODEL.bend"), modelText+"\n# changed\n")
			}},
		{name: "a new law is listed", drop: "other", want: []string{"other"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root, stored := storedFor(t)
			if tc.change != nil {
				tc.change(t, root)
			}
			if tc.drop != "" {
				delete(stored, tc.drop)
			}
			got := NeedsProof(root, []string{"no-loss", "other"}, stored)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("NeedsProof = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestJudgeProof(t *testing.T) {
	addCex := func(t *testing.T, root string) {
		writeFile(t, filepath.Join(root, "no-loss", "cex", "PROOF.bend"), "proof\n")
	}
	cases := []struct {
		name        string
		result      string // written to result.md; "-" removes the file
		setup       func(t *testing.T, root string)
		verdicts    map[string]string
		laws        map[string]bendRun
		wantKind    string
		wantDetail  string
		wantUseCase string
	}{
		{name: "PASS is proved", result: passResult, wantKind: "proved"},
		{name: "PASS with MUTATION not caught", result: "VERDICT: PASS\nMUTATION: not caught\n",
			wantKind: "failed", wantDetail: "vacuous"},
		{name: "the mutant model equals the model", result: passResult, wantKind: "failed",
			wantDetail: "the mutant model equals the model",
			setup: func(t *testing.T, root string) {
				writeFile(t, filepath.Join(root, "no-loss", "mutant", "MODEL.bend"), modelText)
			}},
		{name: "no mutant model", result: passResult, wantKind: "failed",
			wantDetail: "mutant/MODEL.bend is missing",
			setup: func(t *testing.T, root string) {
				if err := os.Remove(filepath.Join(root, "no-loss", "mutant", "MODEL.bend")); err != nil {
					t.Fatal(err)
				}
			}},
		{name: "the mutant changed a type", result: passResult, wantKind: "failed",
			wantDetail: "the mutant changed a type",
			setup: func(t *testing.T, root string) {
				writeFile(t, filepath.Join(root, "no-loss", "mutant", "MODEL.bend"), "type Ev is Data:\n  Add{}\n\n"+mutantModelText)
			}},
		{name: "Bend fails on the proof", result: passResult, wantKind: "failed",
			wantDetail: "PASS verdict for PROOF.bend", verdicts: map[string]string{"no-loss": "FAIL"}},
		{name: "Bend rejects the mutant model", result: passResult, wantKind: "failed",
			wantDetail: "Bend rejects mutant/MODEL.bend", verdicts: map[string]string{"model:mutant": "FAIL"}},
		{name: "the law file has an error on the mutant model", result: passResult, wantKind: "failed",
			wantDetail: "the law does not fit the mutant model",
			laws:       map[string]bendRun{"check": {1, "Error: unbound name\n"}}},
		{name: "the proof still passes on the mutant model", result: passResult, wantKind: "failed",
			wantDetail: "still pass on the mutant model", verdicts: map[string]string{"check": "PASS"}},
		{name: "Bend gives no verdict on the mutant model", result: passResult, wantKind: "failed",
			wantDetail: "gives no verdict", verdicts: map[string]string{"check": "ERROR"}},
		{name: "COUNTEREXAMPLE with a passing cex", wantKind: "counterexample", wantUseCase: "A customer loses a coin.",
			result: "VERDICT: COUNTEREXAMPLE\nMUTATION: caught\n\n## Use case\nA customer loses a coin.\n", setup: addCex},
		{name: "COUNTEREXAMPLE with no use case", wantKind: "failed", wantDetail: "no ## Use case",
			result: "VERDICT: COUNTEREXAMPLE\nMUTATION: caught\n", setup: addCex},
		{name: "UNTESTABLE with a passing cex is a counterexample", wantKind: "counterexample",
			result: "VERDICT: UNTESTABLE\nMUTATION: not caught\n\n## Use case\nx\n", setup: addCex, wantUseCase: "x"},
		{name: "UNTESTABLE with MUTATION not caught and a passing proof", wantKind: "untestable",
			result: "VERDICT: UNTESTABLE\nMUTATION: not caught\n"},
		{name: "UNVERIFIED with PROOF.bend is unverified", result: "VERDICT: UNVERIFIED\nMUTATION: n/a\n",
			wantKind: "unverified", wantDetail: "could not verify"},
		{name: "UNVERIFIED without PROOF.bend is a broken try", result: "VERDICT: UNVERIFIED\nMUTATION: n/a\n",
			wantKind: "failed", wantDetail: "PROOF.bend is missing",
			setup: func(t *testing.T, root string) {
				if err := os.Remove(filepath.Join(root, "no-loss", "PROOF.bend")); err != nil {
					t.Fatal(err)
				}
			}},
		{name: "no result.md fails", result: "-", wantKind: "failed", wantDetail: "result.md is missing"},
		{name: "a changed LAWS.bend fails", result: passResult, wantKind: "failed",
			wantDetail: "LAWS.bend changed after the laws node",
			setup: func(t *testing.T, root string) {
				writeFile(t, filepath.Join(root, "no-loss", "LAWS.bend"), "check: M.stock(s) # changed\n")
			}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := newLawTree(t)
			atLaws, err := Hashes(root, "no-loss")
			if err != nil {
				t.Fatal(err)
			}
			law := filepath.Join(root, "no-loss")
			if tc.result == "-" {
				if err := os.Remove(filepath.Join(law, "result.md")); err != nil {
					t.Fatal(err)
				}
			} else {
				writeFile(t, filepath.Join(law, "result.md"), tc.result)
			}
			if tc.setup != nil {
				tc.setup(t, root)
			}
			c := Checker{
				Exec: fakeBend(tc.verdicts, tc.laws),
				PBT: func(string, string) (PBTResult, error) {
					return PBTResult{Passed: true, NumRuns: MinPBTRuns, Runs: []PBTRun{{NumRuns: MinPBTRuns}}}, nil
				},
			}
			got := c.JudgeProof(root, "no-loss", atLaws)
			if got.Kind != tc.wantKind {
				t.Fatalf("kind = %q (detail %q), want %q", got.Kind, got.Detail, tc.wantKind)
			}
			if !strings.Contains(got.Detail, tc.wantDetail) {
				t.Fatalf("detail = %q, want it to contain %q", got.Detail, tc.wantDetail)
			}
			if got.UseCase != tc.wantUseCase {
				t.Fatalf("use case = %q, want %q", got.UseCase, tc.wantUseCase)
			}
		})
	}
}

// TestModelAccepted checks that a model is accepted only when Bend says that all proofs check.
func TestModelAccepted(t *testing.T) {
	cases := []struct {
		name    string
		verdict string // the answer of the MODEL.bend run; "-" removes MODEL.bend
		want    bool
	}{
		{"all proofs check", "", true},
		{"a failed check", "FAIL", false},
		{"no MODEL.bend", "-", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if tc.verdict != "-" {
				writeFile(t, filepath.Join(dir, "MODEL.bend"), modelText)
			}
			c := Checker{Exec: fakeBend(map[string]string{"model:" + filepath.Base(dir): tc.verdict}, nil)}
			if ok, _ := c.ModelAccepted(dir); ok != tc.want {
				t.Fatalf("accepted = %v, want %v", ok, tc.want)
			}
		})
	}
}

// TestTypeText checks that typeText keeps only the type blocks, without comments and empty lines.
func TestTypeText(t *testing.T) {
	const base = "type Ev is Data:\n  Add{}\n  Del{}\n\ndef step(s):\n  s.n + 1\n"
	cases := []struct {
		name string
		text string
		same bool
	}{
		{"a changed def keeps the types", "type Ev is Data:\n  Add{}\n  Del{}\n\ndef step(s):\n  s.n\n", true},
		{"a comment and an empty line in a type keep the types", "type Ev is Data:\n  Add{}\n# a note\n\n  Del{}\n\ndef step(s):\n  s.n + 1\n", true},
		{"a new constructor changes the types", "type Ev is Data:\n  Add{}\n  Del{}\n  Mov{}\n\ndef step(s):\n  s.n + 1\n", false},
		{"a removed type changes the types", "def step(s):\n  s.n + 1\n", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := typeText(tc.text) == typeText(base); got != tc.same {
				t.Fatalf("same types = %v, want %v", got, tc.same)
			}
		})
	}
}

// TestJudgeProofCopiesLawAndProofToMutant checks that the program makes its own copy of the law and the proof next to
// the mutant model. A copy that the agent changed is replaced.
func TestJudgeProofCopiesLawAndProofToMutant(t *testing.T) {
	root := newLawTree(t)
	law := filepath.Join(root, "no-loss")
	check := filepath.Join(law, "mutant", "check")
	writeFile(t, filepath.Join(check, "LAWS.bend"), "a law that the agent made easier\n")
	writeFile(t, filepath.Join(check, "PROOF.bend"), "another proof\n")
	atLaws, err := Hashes(root, "no-loss")
	if err != nil {
		t.Fatal(err)
	}
	c := Checker{Exec: fakeBend(nil, nil)}
	if got := c.JudgeProof(root, "no-loss", atLaws); got.Kind != "proved" {
		t.Fatalf("kind = %q (detail %q), want proved", got.Kind, got.Detail)
	}
	for name, want := range map[string]string{"LAWS.bend": lawText, "PROOF.bend": "proof\n"} {
		got, err := os.ReadFile(filepath.Join(check, name))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != want {
			t.Fatalf("mutant/check/%s = %q, want the copy of the law folder %q", name, got, want)
		}
	}
}

// TestDefNamesAndConstructors checks the names that the model check reads from a Bend text. A name in a comment and
// a constructor in the body of a def do not count.
func TestDefNamesAndConstructors(t *testing.T) {
	const text = "import Base\n\n# def hidden(s):\ntype Status is Data:\n  Pending{}\n  # Old{}\n  Shipped{at: Nat}\n\ntype Ev is Data:\n  Cancel{}\n\ndef init() -> Status:\n  Pending{}\n\ndef cancel(s: Status) -> Status:\n  match s:\n    case Pending{}:\n      Shipped{0n}\n"
	if got, want := DefNames(text), []string{"init", "cancel"}; !slices.Equal(got, want) {
		t.Fatalf("defs = %v, want %v", got, want)
	}
	if got, want := Constructors(text), []string{"Status.Pending", "Status.Shipped", "Ev.Cancel"}; !slices.Equal(got, want) {
		t.Fatalf("constructors = %v, want %v", got, want)
	}
}

// TestModelProblems checks that the program refuses @unsafe in both forms, the float type, and an import other than
// Base in a model, and not in a comment.
func TestModelProblems(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string // a part of the one problem, or "" for no problem
	}{
		{"a plain model", "def cancel(s: Status) -> Status:\n  s\n", ""},
		{"@unsafe on a def", "@unsafe\ndef loop(n: Nat) -> Nat:\n  loop(n)\n", "@unsafe"},
		{"a float field", "type Order is Data:\n  O{total: F32}\n", "F32"},
		{"both words only in a comment", "# no @unsafe and no F32 here\ndef cancel(s: Status) -> Status:\n  s\n", ""},
		{"the short form of @unsafe", "def loop?(n: Nat) -> Nat:\n  loop(n)\n", "def name?("},
		{"an import of host code in a def", "import Base\n\ndef leak(x: Nat) -> IO(Nat):\n  import \"./leak.js\"\n", "import other than"},
		{"an import of another module", "import Base\nimport ./other.bend as O\n", "import other than"},
		{"only the import of Base", "import Base\n\ndef cancel(s: Status) -> Status:\n  s\n", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			problems := ModelProblems(tc.text)
			if tc.want == "" {
				if len(problems) != 0 {
					t.Fatalf("problems = %v, want none", problems)
				}
				return
			}
			if len(problems) != 1 || !strings.Contains(problems[0], tc.want) {
				t.Fatalf("problems = %v, want one problem with %q", problems, tc.want)
			}
		})
	}
}
