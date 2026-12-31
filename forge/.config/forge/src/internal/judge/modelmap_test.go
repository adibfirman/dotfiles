package judge

import (
	"strings"
	"testing"
)

const goodMap = "## Defs\n- cancel | src/order.ts:42\n- refund | R3\n- step | model\n\n## States\n- Status.Pending | src/types.ts:10\n\n## Left out\n- Status.Archived | src/types.ts:15 | no rule of the spec touches it\n"

// TestParseModelMap checks the three sections of the map, and one problem for each missing section and bad line.
func TestParseModelMap(t *testing.T) {
	t.Run("a good map", func(t *testing.T) {
		mm, problems := ParseModelMap(goodMap)
		if len(problems) != 0 {
			t.Fatalf("problems = %v, want none", problems)
		}
		if len(mm.Defs) != 3 || len(mm.States) != 1 || len(mm.LeftOut) != 1 {
			t.Fatalf("map = %+v, want 3 defs, 1 state, and 1 left out line", mm)
		}
		if mm.Defs[0] != (MapLine{Name: "cancel", Source: "src/order.ts:42"}) {
			t.Fatalf("first def = %+v", mm.Defs[0])
		}
		if mm.LeftOut[0].Reason != "no rule of the spec touches it" {
			t.Fatalf("reason = %q", mm.LeftOut[0].Reason)
		}
	})
	cases := []struct {
		name string
		text string
		want string
	}{
		{"no States section", "## Defs\n- cancel | R1\n\n## Left out\n", "model.md has no ## States section"},
		{"a def line with no source", "## Defs\n- cancel\n\n## States\n\n## Left out\n", "bad map line under Defs"},
		{"a source that is no file, rule, or model", "## Defs\n- cancel | somewhere\n\n## States\n\n## Left out\n", "bad map line under Defs"},
		{"a left out line with no reason", "## Defs\n\n## States\n\n## Left out\n- Status.Old | a.go:3\n", "bad map line under Left out"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, problems := ParseModelMap(tc.text)
			if len(problems) != 1 || !strings.Contains(problems[0], tc.want) {
				t.Fatalf("problems = %v, want one problem with %q", problems, tc.want)
			}
		})
	}
}

// TestMapSource checks the three kinds of a source, and that any other text has no kind.
func TestMapSource(t *testing.T) {
	cases := []struct {
		source string
		kind   string
		file   string
		line   int
	}{
		{"R12", "rule", "", 0},
		{"model", "model", "", 0},
		{"src/order.ts:42", "code", "src/order.ts", 42},
		{"src/order.ts", "", "", 0},
		{"src/order.ts:0", "", "", 0},
		{"r1", "", "", 0},
	}
	for _, tc := range cases {
		kind, file, line := MapSource(tc.source)
		if kind != tc.kind || file != tc.file || line != tc.line {
			t.Fatalf("MapSource(%q) = %q, %q, %d, want %q, %q, %d", tc.source, kind, file, line, tc.kind, tc.file, tc.line)
		}
	}
}

// TestMapCoverProblems checks that each def and each state of the model needs a line, and that a line must name a
// def or a state of the model.
func TestMapCoverProblems(t *testing.T) {
	mm, _ := ParseModelMap(goodMap)
	cases := []struct {
		name         string
		defs         []string
		constructors []string
		want         string // a part of the one problem, or "" for no problem
	}{
		{"the map covers the model", []string{"cancel", "refund", "step"}, []string{"Status.Pending"}, ""},
		{"a def of the model has no line", []string{"cancel", "refund", "step", "confirm"}, []string{"Status.Pending"}, "no line under Defs for the def confirm"},
		{"a state of the model has no line", []string{"cancel", "refund", "step"}, []string{"Status.Pending", "Status.Shipped"}, "no line under States for the state Status.Shipped"},
		{"the map names a def that the model does not have", []string{"cancel", "step"}, []string{"Status.Pending"}, "names the def refund under Defs, and the model has none"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			problems := MapCoverProblems(mm, tc.defs, tc.constructors)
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

// TestBadMapLineNamesTheForm checks that the problem of a bad line names the form that the line must have: two
// fields under Defs, and three fields under Left out.
func TestBadMapLineNamesTheForm(t *testing.T) {
	_, problems := ParseModelMap("## Defs\n- cancel: the cancel operation\n\n## States\n\n## Left out\n- Status.Old | a.go:3\n")
	if len(problems) != 2 {
		t.Fatalf("problems = %v, want 2", problems)
	}
	if !strings.Contains(problems[0], "bad map line under Defs") || !strings.Contains(problems[0], "write it as `- name | source`,") {
		t.Fatalf("the Defs problem does not name the form: %s", problems[0])
	}
	if !strings.Contains(problems[1], "bad map line under Left out") || !strings.Contains(problems[1], "write it as `- name | source | reason`,") {
		t.Fatalf("the Left out problem does not name the form: %s", problems[1])
	}
}

// TestParseModelMapValues checks the optional section Values: a good line gives the numbers by def and parameter,
// a map with no such section has no values, and a bad line is a problem.
func TestParseModelMapValues(t *testing.T) {
	const base = "## Defs\n- add_fee | R1\n\n## States\n\n## Left out\n"
	mm, problems := ParseModelMap(base + "\n## Values\n- add_fee.total | 0, 1, 100\n")
	got := mm.Values["add_fee.total"]
	if len(problems) != 0 || len(got) != 3 || got[0] != 0 || got[1] != 1 || got[2] != 100 {
		t.Fatalf("values = %v, problems = %v, want 0, 1, 100 and no problem", mm.Values, problems)
	}
	if len(mm.LeftOut) != 0 || len(mm.Defs) != 1 {
		t.Fatalf("map = %+v, want 1 def and no left out line: the Values section is not part of Left out", mm)
	}
	if mm, problems := ParseModelMap(base); len(problems) != 0 || mm.Values != nil {
		t.Fatalf("a map with no Values section gives %v and %v, want nothing", mm.Values, problems)
	}
	for _, line := range []string{"- add_fee | 0, 1", "- add_fee.total | 0, x", "- add_fee.total | -1", "- add_fee.total"} {
		_, problems := ParseModelMap(base + "\n## Values\n" + line + "\n")
		if len(problems) != 1 || !strings.Contains(problems[0], "bad map line under Values") {
			t.Fatalf("line %q gives the problems %v, want one bad line", line, problems)
		}
	}
}

// TestAStateWithTheModelSourceIsRefused checks that the word model is a source only for a def: a state or an event
// with that source is one problem, and the line stays in the map, so that the cover check reports nothing more.
func TestAStateWithTheModelSourceIsRefused(t *testing.T) {
	mm, problems := ParseModelMap("## Defs\n- step | model\n\n## States\n- Ev.ProfileEnd | model\n- Ev.Cancel | R2\n\n## Left out\n")
	if len(problems) != 1 || !strings.Contains(problems[0], "model.md: Ev.ProfileEnd has the source model under States") {
		t.Fatalf("problems = %v, want one problem for Ev.ProfileEnd", problems)
	}
	if len(mm.Defs) != 1 || len(mm.States) != 2 {
		t.Fatalf("map = %+v, want 1 def and 2 states: the refused line stays in the map", mm)
	}
}

// TestDropMapDefs checks the 3 changes of the map: the lines of the def leave, a def of the code gets a line under Left
// out, and a helper of the model gets none.
func TestDropMapDefs(t *testing.T) {
	text := "# Map\n\n## Defs\n- cancel | a.ts:4\n- badge | a.ts:9\n- badge.go | model\n\n## States\n- S.A | R1\n\n## Values\n- cancel.n | 0, 1\n- badge.n | 0, 2\n- badge.go.n | 3\n\n## Left out\n- S.B | a.ts:2 | no rule\n"
	want := "# Map\n\n## Defs\n- cancel | a.ts:4\n\n## States\n- S.A | R1\n\n## Values\n- cancel.n | 0, 1\n\n## Left out\n- S.B | a.ts:2 | no rule\n- badge | a.ts:9 | " + UnusedReason + "\n"
	got := DropMapDefs(text, []string{"badge", "badge.go"})
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	mm, problems := ParseModelMap(got)
	if len(problems) != 0 || len(mm.LeftOut) != 2 || mm.LeftOut[0].Unused() || !mm.LeftOut[1].Unused() {
		t.Errorf("the new map: problems %q, left out %+v", problems, mm.LeftOut)
	}
	values := "## Defs\n- a | a.ts:1\n- a.go | model\n\n## Values\n- a.n | 1\n- a.go.n | 2\n\n## Left out\n"
	if got := DropMapDefs(values, []string{"a.go"}); got != "## Defs\n- a | a.ts:1\n\n## Values\n- a.n | 1\n\n## Left out\n" {
		t.Errorf("a helper whose def stays: got\n%s", got)
	}
	if got := DropMapDefs("## Defs\n- badge | a.ts:9\n\n## States\n\n## Left out", []string{"badge"}); got != "## Defs\n\n## States\n\n## Left out\n- badge | a.ts:9 | "+UnusedReason {
		t.Errorf("an empty Left out section at the end: got\n%s", got)
	}
}
