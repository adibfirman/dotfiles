package judge

import "testing"

func TestLastLabelIgnoresFencedBlock(t *testing.T) {
	text := "VERDICT: fix\n\n```\nVERDICT: pass\n```\n"
	v, ok := LastLabel(text, "VERDICT")
	if !ok || v != "fix" {
		t.Fatalf("LastLabel = %q, %v; want fix, true", v, ok)
	}
}

func TestFirstLabelIgnoresTildeFence(t *testing.T) {
	text := "~~~\nSUMMARY: fake\n~~~\nSUMMARY: real\n"
	v, ok := FirstLabel(text, "SUMMARY")
	if !ok || v != "real" {
		t.Fatalf("FirstLabel = %q, %v; want real, true", v, ok)
	}
}

func TestLabelIgnoresQuoteLine(t *testing.T) {
	text := "> VERDICT: pass\nVERDICT: fix\n"
	v, ok := LastLabel(text, "VERDICT")
	if !ok || v != "fix" {
		t.Fatalf("LastLabel = %q, %v; want fix, true", v, ok)
	}
	v, ok = FirstLabel("> VERDICT: pass\n", "VERDICT")
	if ok {
		t.Fatalf("FirstLabel on quote only = %q, true; want no label", v)
	}
}

func TestSummaryIgnoresQuoteLine(t *testing.T) {
	if got := Summary("> SUMMARY: quoted\n"); got != "(no summary)" {
		t.Fatalf("Summary = %q; want (no summary)", got)
	}
}

func TestStatusFencedOnlyIsNoStatus(t *testing.T) {
	_, _, ok := Status("work done\n```\nSTATUS: done\n```\n")
	if ok {
		t.Fatal("Status found a STATUS line inside a fence; want no status")
	}
}

func TestParseReviewFencedVerdictIgnored(t *testing.T) {
	text := "## Must fix\n- the bug\n\nVERDICT: fix\nCOMPARE: match\n\n```\nVERDICT: pass\n```\n"
	r, problems := ParseReview(text)
	if r.Verdict != "fix" {
		t.Fatalf("Verdict = %q; want fix (problems: %v)", r.Verdict, problems)
	}
	if len(problems) != 0 {
		t.Fatalf("problems = %v; want none", problems)
	}
}

func TestParseReviewPassWithMustFixItems(t *testing.T) {
	items := []string{"- the bug", "1. fix it", "fix the thing", "* None? no, real item"}
	for _, item := range items {
		text := "## Must fix\n" + item + "\n\nVERDICT: pass\nCOMPARE: match\n"
		_, problems := ParseReview(text)
		if !containsProblem(problems, "VERDICT is pass but ## Must fix has items") {
			t.Errorf("item %q: problems = %v; want the pass and must-fix problem", item, problems)
		}
	}
}

func TestParseReviewPassWithNoneMustFix(t *testing.T) {
	for _, item := range []string{"none", "None.", "- none", "* NONE."} {
		text := "## Must fix\n" + item + "\n\nVERDICT: pass\nCOMPARE: match\n"
		_, problems := ParseReview(text)
		if containsProblem(problems, "has items") {
			t.Errorf("item %q: problems = %v; want no must-fix problem", item, problems)
		}
	}
}

func TestParseReviewMatchWithMismatchItems(t *testing.T) {
	text := "## Mismatch\n- R2 differs\n\nVERDICT: pass\nCOMPARE: match\n"
	_, problems := ParseReview(text)
	if !containsProblem(problems, "COMPARE is match but ## Mismatch has items") {
		t.Fatalf("problems = %v; want the match and mismatch problem", problems)
	}
	text = "## Mismatch\nNone.\n\nVERDICT: pass\nCOMPARE: match\n"
	_, problems = ParseReview(text)
	if containsProblem(problems, "has items") {
		t.Fatalf("problems = %v; want none for None.", problems)
	}
}

func TestParseLawsNeedsLawsSection(t *testing.T) {
	_, _, problems := ParseLaws("# Spec\n\n## Tests\nlaw-a | R1\n")
	if !containsProblem(problems, "laws.md has no ## Laws section") {
		t.Fatalf("problems = %v; want the missing section problem", problems)
	}
}

func TestParseLawsEmptySectionAllowed(t *testing.T) {
	laws, _, problems := ParseLaws("## Laws\n\n## Tests\n")
	if containsProblem(problems, "no ## Laws section") {
		t.Fatalf("problems = %v; want no missing section problem", problems)
	}
	if len(laws) != 0 {
		t.Fatalf("laws = %v; want zero laws", laws)
	}
}

func TestParsePlanBadTaskHeadingNamed(t *testing.T) {
	text := "## Tasks\n\n### T1: Good one\nRepo: web\nFiles: `a.go`\n\n### T2 Add the thing\nRepo: web\nFiles: `b.go`\n"
	plan, problems := ParsePlan(text)
	if len(plan.Tasks) != 1 || plan.Tasks[0].ID != "T1" {
		t.Fatalf("tasks = %+v; want only T1", plan.Tasks)
	}
	if !containsProblem(problems, "T2 Add the thing") {
		t.Fatalf("problems = %v; want a problem that names the heading", problems)
	}
}

func TestParsePlanTestCommandTrimmed(t *testing.T) {
	text := "## Test commands\n- web: `pnpm test`\n- api:  ` go test ./... `  \n"
	plan, _ := ParsePlan(text)
	if got := plan.TestCommands["web"]; got != "pnpm test" {
		t.Fatalf("web command = %q; want pnpm test", got)
	}
	if got := plan.TestCommands["api"]; got != "go test ./..." {
		t.Fatalf("api command = %q; want go test ./...", got)
	}
}

func TestParseSpecUserMarkAnyCase(t *testing.T) {
	text := "# Spec\n\n## Decisions\nD1: keep it (User)\nD2: keep it too (USER)\nD3: plain\n"
	spec := ParseSpec(text)
	if len(spec.UserDecisions) != 2 {
		t.Fatalf("UserDecisions = %+v; want D1 and D2", spec.UserDecisions)
	}
	if spec.UserDecisions[0].ID != "D1" || spec.UserDecisions[1].ID != "D2" {
		t.Fatalf("UserDecisions = %+v; want D1 and D2", spec.UserDecisions)
	}
}
