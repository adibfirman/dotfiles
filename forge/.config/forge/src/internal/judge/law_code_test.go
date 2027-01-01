package judge

import (
	"reflect"
	"strings"
	"testing"
)

// TestParseLawsSecMark checks the 4th field of a law line: SEC, RACE, SYNC, STATE, or USER are accepted, old 3-field
// lines parse with empty Class, and any other 4th field is a problem.
func TestParseLawsSecMark(t *testing.T) {
	tests := []struct {
		name        string
		text        string
		wantLaws    int
		wantClass   string
		wantSec     bool
		wantProblem string
	}{
		{name: "SEC field", text: "## Laws\n- tenant-isolation | A tenant never reads another tenant's data | R5 | SEC\n", wantLaws: 1, wantClass: "SEC", wantSec: true},
		{name: "RACE field", text: "## Laws\n- detached-ignored | Detached stream never changes open chat | R1 | RACE\n", wantLaws: 1, wantClass: "RACE"},
		{name: "SYNC field", text: "## Laws\n- copies-agree | Two copies of consent agree | R1 | SYNC\n", wantLaws: 1, wantClass: "SYNC"},
		{name: "STATE field", text: "## Laws\n- no-double-refund | Order refunded at most once | R1 | STATE\n", wantLaws: 1, wantClass: "STATE"},
		{name: "USER field", text: "## Laws\n- custom-check | Explicit user law | R1 | USER\n", wantLaws: 1, wantClass: "USER"},
		{name: "three fields", text: "## Laws\n- one-window | At most one window is open | R1\n", wantLaws: 1},
		{name: "SEC in another case", text: "## Laws\n- one-window | At most one window is open | R1 |  sec \n", wantLaws: 1, wantClass: "SEC", wantSec: true},
		{name: "other 4th field", text: "## Laws\n- one-window | At most one window is open | R1 | ACCESS\n", wantProblem: "bad law class, the 4th field must be SEC, RACE, SYNC, STATE, or USER"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			laws, _, problems := ParseLaws(tt.text)
			if len(laws) != tt.wantLaws {
				t.Fatalf("got %d laws, want %d", len(laws), tt.wantLaws)
			}
			if tt.wantLaws == 1 && laws[0].Class != tt.wantClass {
				t.Errorf("Class = %q, want %q", laws[0].Class, tt.wantClass)
			}
			if tt.wantLaws == 1 && laws[0].Sec != tt.wantSec {
				t.Errorf("Sec = %v, want %v", laws[0].Sec, tt.wantSec)
			}
			if tt.wantLaws == 1 && len(laws[0].Rules) != 1 {
				t.Errorf("rules = %q, want one rule without the mark", laws[0].Rules)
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

// TestParseReviewLawsSection checks the lines of ## Laws in the code: a file with a line, or none.
func TestParseReviewLawsSection(t *testing.T) {
	text := "VERDICT: fix\nCOMPARE: match\n## Must fix\n- x.go:1: fix it\n## Laws in the code\n" +
		"- one-window: app/cart.go:40 (the lock)\n- no-double: none\n## Comments\n- none\nSUMMARY: ok\nSTATUS: done\n"
	r, problems := ParseReview(text)
	if len(problems) != 0 {
		t.Fatalf("got problems %q, want none", problems)
	}
	if !r.HasLaws {
		t.Fatal("HasLaws = false, want true")
	}
	if got := r.Laws["one-window"]; got.File != "app/cart.go" || got.Line != 40 || got.None || len(got.KeptBy) != 0 {
		t.Errorf("one-window = %+v, want app/cart.go:40", got)
	}
	if !r.Laws["no-double"].None {
		t.Errorf("no-double = %+v, want None", r.Laws["no-double"])
	}
}

// TestParseReviewLawsSectionRange checks that a line range such as x.go:28-56 counts as its first line.
func TestParseReviewLawsSectionRange(t *testing.T) {
	text := "VERDICT: pass\nCOMPARE: match\n## Laws in the code\n- one-window: app/cart.go:28-56 (the lock)\n"
	r, problems := ParseReview(text)
	if containsProblem(problems, "bad line under ## Laws in the code") {
		t.Fatalf("got problems %q, want no bad line", problems)
	}
	if got := r.Laws["one-window"]; got.File != "app/cart.go" || got.Line != 28 {
		t.Errorf("one-window = %+v, want app/cart.go:28", got)
	}
}

// TestParseReviewLawsSectionProblems checks the bad forms of a line under ## Laws in the code.
func TestParseReviewLawsSectionProblems(t *testing.T) {
	tests := []struct {
		name        string
		line        string
		wantProblem string
	}{
		{name: "no line number", line: "- one-window: cart.go", wantProblem: "bad line under ## Laws in the code"},
		{name: "line zero", line: "- one-window: cart.go:0 (x)", wantProblem: "bad line under ## Laws in the code"},
		{name: "range from line zero", line: "- one-window: cart.go:0-5 (x)", wantProblem: "bad line under ## Laws in the code"},
		{name: "range with no first line", line: "- one-window: cart.go:-5 (x)", wantProblem: "bad line under ## Laws in the code"},
		{name: "two lines for one law", line: "- one-window: cart.go:1 (x)\n- one-window: cart.go:2 (y)", wantProblem: "has two lines for law one-window"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, problems := ParseReview("VERDICT: pass\nCOMPARE: match\n## Laws in the code\n" + tt.line + "\n")
			if !containsProblem(problems, tt.wantProblem) {
				t.Errorf("problems %q do not contain %q", problems, tt.wantProblem)
			}
		})
	}
}

// TestCheckLawLines checks the section against the laws of laws.md.
func TestCheckLawLines(t *testing.T) {
	tests := []struct {
		name        string
		text        string
		slugs       []string
		wantProblem string
	}{
		{name: "no law and no section", text: "VERDICT: pass\nCOMPARE: match\n", slugs: nil},
		{name: "no law and a line", text: "VERDICT: pass\nCOMPARE: match\n## Laws in the code\n- ghost: x.go:1 (x)\n", slugs: nil, wantProblem: "names a law that is not in laws.md: ghost"},
		{name: "law and no section", text: "VERDICT: pass\nCOMPARE: match\n", slugs: []string{"one-window"}, wantProblem: "the review has no ## Laws in the code section"},
		{name: "law without a line", text: "VERDICT: pass\nCOMPARE: match\n## Laws in the code\n- other: x.go:1 (x)\n", slugs: []string{"one-window"}, wantProblem: "has no line for law one-window"},
		{name: "unknown slug", text: "VERDICT: pass\nCOMPARE: match\n## Laws in the code\n- one-window: x.go:1 (x)\n- ghost: x.go:1 (x)\n", slugs: []string{"one-window"}, wantProblem: "names a law that is not in laws.md: ghost"},
		{name: "none with verdict pass", text: "VERDICT: pass\nCOMPARE: match\n## Laws in the code\n- one-window: none\n", slugs: []string{"one-window"}, wantProblem: "a law has no code, so the verdict must be fix"},
		{name: "none with verdict fix", text: "VERDICT: fix\nCOMPARE: match\n## Must fix\n- laws.md:1: no code keeps the law one-window\n## Laws in the code\n- one-window: none\n", slugs: []string{"one-window"}},
		{name: "code with verdict pass", text: "VERDICT: pass\nCOMPARE: match\n## Laws in the code\n- one-window: x.go:1 (x)\n", slugs: []string{"one-window"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, _ := ParseReview(tt.text)
			problems := CheckLawLines(r, tt.slugs)
			if tt.wantProblem == "" && len(problems) != 0 {
				t.Errorf("got problems %q, want none", problems)
			}
			if tt.wantProblem != "" && !containsProblem(problems, tt.wantProblem) {
				t.Errorf("problems %q do not contain %q", problems, tt.wantProblem)
			}
		})
	}
}

// TestParseReviewSummaryAfterLawsSection checks that the SUMMARY and STATUS lines after the section are not a bad line.
func TestParseReviewSummaryAfterLawsSection(t *testing.T) {
	_, problems := ParseReview("VERDICT: pass\nCOMPARE: match\n## Laws in the code\n- one-window: x.go:1 (x)\nSUMMARY: ok\nSTATUS: done\n")
	if strings.Contains(strings.Join(problems, ";"), "bad line") {
		t.Errorf("SUMMARY or STATUS read as a law line: %q", problems)
	}
}

// TestParseReviewLawsSectionKeepsPathMarks checks that a law line keeps "_" in its file path,
// and that markdown marks around the slug, the path, or none are still read.
func TestParseReviewLawsSectionKeepsPathMarks(t *testing.T) {
	tests := []struct {
		name string
		line string
		want LawSite
	}{
		{name: "underscore in the file name", line: "- secret-not-in-log: service/OrderService/event_publish.go:101 (the log call)", want: LawSite{File: "service/OrderService/event_publish.go", Line: 101}},
		{name: "test file in backticks", line: "- secret-not-in-log: `packages/ga4/client_test.go:12` (x)", want: LawSite{File: "packages/ga4/client_test.go", Line: 12}},
		{name: "bold slug", line: "- **secret-not-in-log**: app/my_cart.go:3 (x)", want: LawSite{File: "app/my_cart.go", Line: 3}},
		{name: "bold slug with the colon inside", line: "- **secret-not-in-log:** app/my_cart.go:3 (x)", want: LawSite{File: "app/my_cart.go", Line: 3}},
		{name: "bold none", line: "- secret-not-in-log: **none**", want: LawSite{None: true}},
		{name: "italic none", line: "- secret-not-in-log: _none_", want: LawSite{None: true}},
		{name: "bold decision id", line: "- secret-not-in-log: none, kept by **D7**", want: LawSite{None: true, KeptBy: []string{"D7"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, problems := ParseReview("VERDICT: pass\nCOMPARE: match\n## Laws in the code\n" + tt.line + "\n")
			if len(problems) != 0 {
				t.Fatalf("got problems %q, want none", problems)
			}
			if got := r.Laws["secret-not-in-log"]; !reflect.DeepEqual(got, tt.want) {
				t.Errorf("secret-not-in-log = %+v, want %+v", got, tt.want)
			}
		})
	}
}
