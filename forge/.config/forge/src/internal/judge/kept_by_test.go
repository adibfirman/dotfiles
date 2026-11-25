package judge

import (
	"reflect"
	"strings"
	"testing"
)

// TestParseReviewKeptByLines checks the 3 forms of a law line: code, plain none, and none kept by decisions.
func TestParseReviewKeptByLines(t *testing.T) {
	text := "VERDICT: pass\nCOMPARE: match\n## Laws in the code\n" +
		"- a: none, kept by D7 and D8\n" +
		"- b: none, kept by d7\n" +
		"- c: none\n" +
		"- d: none, kept by\n" +
		"- e: none. Kept by D3 (a process rule)\n" +
		"- f: x.go:4 (the lock)\n## Comments\n- none\n"
	r, problems := ParseReview(text)
	if len(problems) != 0 {
		t.Fatalf("got problems %q, want none", problems)
	}
	want := map[string]LawSite{
		"a": {None: true, KeptBy: []string{"D7", "D8"}},
		"b": {None: true, KeptBy: []string{"D7"}},
		"c": {None: true},
		"d": {None: true},
		"e": {None: true, KeptBy: []string{"D3"}},
		"f": {File: "x.go", Line: 4},
	}
	for slug, site := range want {
		if got := r.Laws[slug]; !reflect.DeepEqual(got, site) {
			t.Errorf("%s = %+v, want %+v", slug, got, site)
		}
	}
}

// TestCheckLawLinesKeptByNeedsNoFix checks that a law kept by a decision does not need the verdict fix,
// and that a plain none still does.
func TestCheckLawLinesKeptByNeedsNoFix(t *testing.T) {
	kept, _ := ParseReview("VERDICT: pass\nCOMPARE: match\n## Laws in the code\n- one-window: none, kept by D2\n## Comments\n- none\n")
	if problems := CheckLawLines(kept, []string{"one-window"}); len(problems) != 0 {
		t.Fatalf("kept by a decision with verdict pass: got problems %q, want none", problems)
	}
	plain, _ := ParseReview("VERDICT: pass\nCOMPARE: match\n## Laws in the code\n- one-window: none\n## Comments\n- none\n")
	problems := CheckLawLines(plain, []string{"one-window"})
	if len(problems) != 1 || !strings.Contains(problems[0], "a law has no code, so the verdict must be fix") {
		t.Fatalf("plain none with verdict pass: got problems %q, want the verdict problem", problems)
	}
}
