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
