package judge

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// containsProblem reports whether one of the problems has the text sub.
func containsProblem(problems []string, sub string) bool {
	for _, p := range problems {
		if strings.Contains(p, sub) {
			return true
		}
	}
	return false
}

func TestLabel(t *testing.T) {
	tests := []struct {
		name   string
		line   string
		want   string
		wantOK bool
	}{
		{name: "plain form", line: "STATUS: done", want: "done", wantOK: true},
		{name: "list dash", line: "- STATUS: done", want: "done", wantOK: true},
		{name: "list star", line: "* STATUS: done", want: "done", wantOK: true},
		{name: "bold label", line: "**STATUS:** done", want: "done", wantOK: true},
		{name: "code label", line: "`STATUS:` done", want: "done", wantOK: true},
		{name: "spaces before the label", line: "   STATUS: done", want: "done", wantOK: true},
		{name: "label in other case", line: "status: done", want: "done", wantOK: true},
		{name: "extra spaces around the value", line: "STATUS:    done   ", want: "done", wantOK: true},
		{name: "label in the middle of a sentence", line: "The agent wrote STATUS: done", want: "", wantOK: false},
		{name: "label after other words", line: "Result - STATUS: done", want: "", wantOK: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := Label(tt.line, "STATUS")
			if got != tt.want || ok != tt.wantOK {
				t.Errorf("Label(%q) = (%q, %v), want (%q, %v)", tt.line, got, ok, tt.want, tt.wantOK)
			}
		})
	}
}

func TestStatus(t *testing.T) {
	tests := []struct {
		name       string
		text       string
		wantDone   bool
		wantReason string
		wantOK     bool
	}{
		{name: "done", text: "work\nSTATUS: done", wantDone: true, wantOK: true},
		{name: "failed in bold list form", text: "work\n- **STATUS:** failed: needs the user", wantReason: "needs the user", wantOK: true},
		{name: "wrong value", text: "STATUS: ok", wantReason: "STATUS must be done or failed: <reason>, got: ok", wantOK: true},
		{name: "no status line", text: "no status here", wantOK: false},
		{name: "two lines, the last says done", text: "STATUS: failed: first\nSTATUS: done", wantDone: true, wantOK: true},
		{name: "two lines, the last says failed", text: "STATUS: done\nSTATUS: failed: broke", wantReason: "broke", wantOK: true},
		{name: "failed with no reason", text: "STATUS: failed:", wantReason: "the agent gave no reason", wantOK: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			done, reason, ok := Status(tt.text)
			if done != tt.wantDone || reason != tt.wantReason || ok != tt.wantOK {
				t.Errorf("Status() = (%v, %q, %v), want (%v, %q, %v)",
					done, reason, ok, tt.wantDone, tt.wantReason, tt.wantOK)
			}
		})
	}
}

func TestSection(t *testing.T) {
	tests := []struct {
		name   string
		text   string
		title  string
		want   string
		wantOK bool
	}{
		{
			name:   "level one heading is found for a level two ask",
			text:   "# Commit\nbody a\n# Other\nx",
			title:  "Commit",
			want:   "body a",
			wantOK: true,
		},
		{
			name:   "body ends at the next heading of the same level",
			text:   "## Commit\nline1\n## Next\nno",
			title:  "Commit",
			want:   "line1",
			wantOK: true,
		},
		{
			name:   "deeper heading stays in the body",
			text:   "## Commit\nline1\n### Sub\nline2\n## Next\nno",
			title:  "Commit",
			want:   "line1\n### Sub\nline2",
			wantOK: true,
		},
		{
			name:   "title matches without case and a trailing colon is ignored",
			text:   "## Commit:\nbody",
			title:  "commit",
			want:   "body",
			wantOK: true,
		},
		{
			name:   "missing section",
			text:   "## Other\nx",
			title:  "Commit",
			want:   "",
			wantOK: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := Section(tt.text, tt.title)
			if got != tt.want || ok != tt.wantOK {
				t.Errorf("Section(%q) = (%q, %v), want (%q, %v)", tt.title, got, ok, tt.want, tt.wantOK)
			}
		})
	}
}

func TestCheckSpec(t *testing.T) {
	tests := []struct {
		name string
		old  string
		new  string
		want []string
	}{
		{
			name: "changed user decision",
			old:  "# S\n## Rules\nR1: a thing\n## Decisions\nD1: pick X (user)\n",
			new:  "# S\n## Rules\nR1: a thing\n## Decisions\nD1: pick Z (user)\n",
			want: []string{"user decision D1 changed"},
		},
		{
			name: "removed user decision",
			old:  "# S\n## Rules\nR1: a thing\n## Decisions\nD1: pick X (user)\n",
			new:  "# S\n## Rules\nR1: a thing\n## Decisions\nD2: other\n",
			want: []string{"user decision D1 is missing"},
		},
		{
			name: "changed decision with no user mark is not a problem",
			old:  "# S\n## Rules\nR1: a thing\n## Decisions\nD2: pick Y\n",
			new:  "# S\n## Rules\nR1: a thing\n## Decisions\nD2: pick Q\n",
			want: nil,
		},
		{
			name: "spaces are collapsed before the comparison",
			old:  "# S\n## Rules\nR1: a thing\n## Decisions\nD1: pick  X (user)\n",
			new:  "# S\n## Rules\nR1: a thing\n## Decisions\nD1: pick X (user)\n",
			want: nil,
		},
		{
			name: "new spec with no rules section and no rule",
			old:  "",
			new:  "# S\n## Decisions\nD1: x\n",
			want: []string{"the spec has no ## Rules section", "the spec has no rule"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := CheckSpec(tt.old, tt.new)
			if !slices.Equal(got, tt.want) {
				t.Errorf("CheckSpec() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestAddFollowupNote(t *testing.T) {
	tests := []struct {
		name string
		spec string
		want string
	}{
		{
			name: "existing section gets the note at its end",
			spec: "# S\n## Follow-ups\n- old note\n\n## Other\nx\n",
			want: "# S\n## Follow-ups\n- old note\n- 2026-11-23: first line\n\n## Other\nx\n",
		},
		{
			name: "missing section is created at the end",
			spec: "# S\n## Rules\nR1: a\n",
			want: "# S\n## Rules\nR1: a\n\n## Follow-ups\n- 2026-11-23: first line\n",
		},
		{
			name: "old note with a source stays as it is",
			spec: "# S\n## Follow-ups\n- 2026-11-20 (qa): old label\n",
			want: "# S\n## Follow-ups\n- 2026-11-20 (qa): old label\n- 2026-11-23: first line\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := AddFollowupNote(tt.spec, "2026-11-23", "first\nline")
			if got != tt.want {
				t.Errorf("AddFollowupNote() =\n%q\nwant\n%q", got, tt.want)
			}
		})
	}
}

// TestAddSectionAfter checks where a new section goes: directly after the named section, with one empty line
// around it, or at the end of the spec when the named section is missing.
func TestAddSectionAfter(t *testing.T) {
	tests := []struct {
		name string
		spec string
		want string
	}{
		{
			name: "between two sections",
			spec: "# S\n## Decisions\nD1: a\n\n## Out of scope\nx\n",
			want: "# S\n## Decisions\nD1: a\n\n## Vault note\n\nFolder: __WORK__/pay\n- one\n\n## Out of scope\nx\n",
		},
		{
			name: "no empty line before the next section",
			spec: "# S\n## Decisions\nD1: a\n## Out of scope\nx\n",
			want: "# S\n## Decisions\nD1: a\n\n## Vault note\n\nFolder: __WORK__/pay\n- one\n\n## Out of scope\nx\n",
		},
		{
			name: "a deeper heading stays in the named section",
			spec: "# S\n## Decisions\nD1: a\n### Detail\nmore\n\n## Out of scope\nx\n",
			want: "# S\n## Decisions\nD1: a\n### Detail\nmore\n\n## Vault note\n\nFolder: __WORK__/pay\n- one\n\n## Out of scope\nx\n",
		},
		{
			name: "the named section is the last one",
			spec: "# S\n## Decisions\nD1: a\n",
			want: "# S\n## Decisions\nD1: a\n\n## Vault note\n\nFolder: __WORK__/pay\n- one\n",
		},
		{
			name: "the named section is missing",
			spec: "# S\n## Rules\nR1: a\n",
			want: "# S\n## Rules\nR1: a\n\n## Vault note\n\nFolder: __WORK__/pay\n- one\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := AddSectionAfter(tt.spec, "Decisions", "Vault note", "\nFolder: __WORK__/pay\n- one\n\n")
			if got != tt.want {
				t.Errorf("AddSectionAfter() =\n%q\nwant\n%q", got, tt.want)
			}
		})
	}
}

func TestParseLaws(t *testing.T) {
	var seven strings.Builder
	seven.WriteString("## Laws\n")
	for i := 1; i <= 7; i++ {
		fmt.Fprintf(&seven, "- a%d | Title %d | R%d\n", i, i, i)
	}
	tests := []struct {
		name        string
		text        string
		wantLaws    int
		wantTests   int
		wantProblem string
	}{
		{name: "seven laws are read: the number of laws has no limit", text: seven.String(), wantLaws: 7},
		{name: "bad slug", text: "## Laws\n- Bad_Slug | T | R1\n", wantProblem: "bad law slug"},
		{name: "duplicate slug", text: "## Laws\n- same | A | R1\n- same | B | R2\n", wantLaws: 1, wantProblem: "duplicate law slug: same"},
		{
			name:      "good file with two laws and two test lines",
			text:      "## Laws\n- order-rule | Orders are unique | R1, R3\n- two-users | Two users at once | R4\n## Tests\n- R2 | the total is 10\n- R5 | the page loads\n",
			wantLaws:  2,
			wantTests: 2,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			laws, tests, problems := ParseLaws(tt.text)
			if len(laws) != tt.wantLaws {
				t.Errorf("got %d laws, want %d", len(laws), tt.wantLaws)
			}
			if len(tests) != tt.wantTests {
				t.Errorf("got %d test lines, want %d", len(tests), tt.wantTests)
			}
			if tt.wantProblem == "" && len(problems) != 0 {
				t.Errorf("got problems %q, want none", problems)
			}
			if tt.wantProblem != "" && !containsProblem(problems, tt.wantProblem) {
				t.Errorf("problems %q do not contain %q", problems, tt.wantProblem)
			}
		})
	}
}

const planText = "# Plan\n## Tasks\n" +
	"### T1: first change\nRepo: forge\nFiles: `src/a.go`, `src/a_test.go`\nSteps:\n1. do it\n" +
	"### T2: second change\nRepo: site\nFiles: index.ts\n" +
	"## Test commands\n- forge: go test ./...\n- site: none: no test script\n"

func TestParsePlan(t *testing.T) {
	tests := []struct {
		name        string
		text        string
		wantTasks   int
		wantProblem string
	}{
		{name: "two tasks in two repos with test commands", text: planText, wantTasks: 2},
		{name: "task with no repo", text: "## Tasks\n### T1: only\nFiles: a.go\n", wantTasks: 1, wantProblem: "task T1 has no Repo:"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan, problems := ParsePlan(tt.text)
			if len(plan.Tasks) != tt.wantTasks {
				t.Errorf("got %d tasks, want %d", len(plan.Tasks), tt.wantTasks)
			}
			if tt.wantProblem == "" && len(problems) != 0 {
				t.Errorf("got problems %q, want none", problems)
			}
			if tt.wantProblem != "" && !containsProblem(problems, tt.wantProblem) {
				t.Errorf("problems %q do not contain %q", problems, tt.wantProblem)
			}
		})
	}
}

func TestParsePlanFields(t *testing.T) {
	plan, problems := ParsePlan(planText)
	if len(problems) != 0 {
		t.Fatalf("got problems %q, want none", problems)
	}
	if got := plan.Tasks[0].Repo; got != "forge" {
		t.Errorf("T1 repo = %q, want forge", got)
	}
	if want := []string{"src/a.go", "src/a_test.go"}; !slices.Equal(plan.Tasks[0].Files, want) {
		t.Errorf("T1 files = %q, want %q", plan.Tasks[0].Files, want)
	}
	if got := plan.TestCommands["forge"]; got != "go test ./..." {
		t.Errorf("forge command = %q, want go test ./...", got)
	}
	if got := plan.TestCommands["site"]; got != "none: no test script" {
		t.Errorf("site command = %q, want none: no test script", got)
	}
}

func TestParseReview(t *testing.T) {
	tests := []struct {
		name        string
		text        string
		wantVerdict string
		wantCompare string
		wantProblem string
	}{
		{name: "pass with match", text: "VERDICT: pass\nCOMPARE: match\n", wantVerdict: "pass", wantCompare: "match"},
		{name: "fix with findings", text: "VERDICT: fix\nCOMPARE: match\n## Must fix\n- the test is weak\n", wantVerdict: "fix", wantCompare: "match"},
		{
			name:        "mismatch with an empty section",
			text:        "VERDICT: pass\nCOMPARE: mismatch\n## Mismatch\n",
			wantVerdict: "pass",
			wantCompare: "mismatch",
			wantProblem: "COMPARE is mismatch but ## Mismatch is empty",
		},
		{name: "bold label", text: "**VERDICT:** pass\n**COMPARE:** match\n", wantVerdict: "pass", wantCompare: "match"},
		{name: "unknown verdict", text: "VERDICT: maybe\nCOMPARE: match\n", wantCompare: "match", wantProblem: "VERDICT must be pass or fix"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, problems := ParseReview(tt.text)
			if r.Verdict != tt.wantVerdict || r.Compare != tt.wantCompare {
				t.Errorf("got verdict %q compare %q, want %q %q", r.Verdict, r.Compare, tt.wantVerdict, tt.wantCompare)
			}
			if tt.wantProblem == "" && len(problems) != 0 {
				t.Errorf("got problems %q, want none", problems)
			}
			if tt.wantProblem != "" && !containsProblem(problems, tt.wantProblem) {
				t.Errorf("problems %q do not contain %q", problems, tt.wantProblem)
			}
		})
	}
}

func TestStepsForYou(t *testing.T) {
	tests := []struct {
		name string
		text string
		want []string
	}{
		{name: "none item gives nothing", text: "## Steps for you\n- none\n", want: nil},
		{name: "items lose their list marks, dash item is dropped", text: "## Steps for you\n- Run the tests\n* Check the PR\n- -\n", want: []string{"Run the tests", "Check the PR"}},
		{name: "no section", text: "# Commit\nx\n", want: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := StepsForYou(tt.text)
			if !slices.Equal(got, tt.want) {
				t.Errorf("StepsForYou() = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestParsePlanConformance checks the lines under ## Conformance: a good line gives its 3 fields, a line with
// another number of fields is a problem, and the section is not part of the last task. A line of the old shape,
// with the path of a table file in the repo, is such a problem.
func TestParsePlanConformance(t *testing.T) {
	const tasksText = "## Tasks\n### T1: Add the test\nRepo: app\nFiles: a.go\nSteps:\n1. x\n\n"
	plan, problems := ParsePlan(tasksText + "## Conformance\n- cancel | app | `order_forgeconf_test.go`\n")
	if len(problems) != 0 {
		t.Fatalf("problems = %v, want none", problems)
	}
	want := ConformLine{Def: "cancel", Repo: "app", Test: "order_forgeconf_test.go"}
	if len(plan.Conformance) != 1 || plan.Conformance[0] != want {
		t.Fatalf("conformance = %+v, want %+v", plan.Conformance, want)
	}
	if len(plan.Tasks) != 1 || !strings.Contains(plan.Tasks[0].Body, "1. x") || strings.Contains(plan.Tasks[0].Body, "Conformance") {
		t.Fatalf("tasks = %+v, want one task with its steps and without the conformance section", plan.Tasks)
	}
	plan, problems = ParsePlan(tasksText + "## Conformance\n- cancel | app | testdata/cancel.json | order_conformance_test.go\n")
	if len(problems) != 1 || !strings.Contains(problems[0], "bad line under Conformance") || len(plan.Conformance) != 0 {
		t.Fatalf("a line of the old shape gives %v and %+v, want one bad line and no conformance line", problems, plan.Conformance)
	}
	plan, problems = ParsePlan(tasksText + "## Conformance\n- none\n")
	if len(problems) != 0 || len(plan.Conformance) != 0 {
		t.Fatalf("a section with none gives %v and %+v, want nothing", problems, plan.Conformance)
	}
}

// TestParsePlanConformanceGap checks the line of a conformance gap: `none:` in the third field, with a reason. The
// reason is free text, so a bar in it is kept. A gap with no reason is a problem. A test path that only starts with
// the letters of none is still a test path.
func TestParsePlanConformanceGap(t *testing.T) {
	const tasksText = "## Tasks\n### T1: Add the code\nRepo: app\nFiles: a.go\nSteps:\n1. x\n\n"
	plan, problems := ParsePlan(tasksText + "## Conformance\n- cancel | app | none: cancel is private, and its caller needs a live queue | a socket\n")
	if len(problems) != 0 {
		t.Fatalf("problems = %v, want none", problems)
	}
	want := ConformLine{Def: "cancel", Repo: "app", Gap: "cancel is private, and its caller needs a live queue | a socket"}
	if len(plan.Conformance) != 1 || plan.Conformance[0] != want {
		t.Fatalf("conformance = %+v, want %+v", plan.Conformance, want)
	}
	plan, problems = ParsePlan(tasksText + "## Conformance\n- cancel | app | none: no caller of `cancel`\n- refund | app | `none: no caller`\n")
	if len(problems) != 0 || len(plan.Conformance) != 2 || plan.Conformance[0].Gap != "no caller of `cancel`" || plan.Conformance[1].Gap != "no caller" {
		t.Fatalf("reasons with backticks give %v and %+v, want the name in backticks kept, and the backticks around a whole field gone", problems, plan.Conformance)
	}
	for _, third := range []string{"none", "none:", "none:   "} {
		plan, problems = ParsePlan(tasksText + "## Conformance\n- cancel | app | " + third + "\n")
		if len(problems) != 1 || !strings.Contains(problems[0], "a conformance gap needs a reason") || len(plan.Conformance) != 0 {
			t.Fatalf("the third field %q gives %v and %+v, want the missing reason and no conformance line", third, problems, plan.Conformance)
		}
	}
	plan, problems = ParsePlan(tasksText + "## Conformance\n- cancel | app | nonesuch_forgeconf_test.go\n")
	want = ConformLine{Def: "cancel", Repo: "app", Test: "nonesuch_forgeconf_test.go"}
	if len(problems) != 0 || len(plan.Conformance) != 1 || plan.Conformance[0] != want {
		t.Fatalf("a test path that starts with none gives %v and %+v, want %+v", problems, plan.Conformance, want)
	}
}
