package judge

import (
	"slices"
	"strings"
	"testing"
)

// TestParseAuditReadsTheFindings checks that each list line of ## Findings becomes one finding, and that the lines
// after the list, such as SUMMARY and STATUS, are not read as findings.
func TestParseAuditReadsTheFindings(t *testing.T) {
	text := "## Findings\n- copy | stored profile | src/use-user.ts:102 | S.server\n- state | retry count | src/api.ts:7 | none\n\nSUMMARY: two findings\nSTATUS: done\n"
	got, problems := ParseAudit(text)
	if len(problems) != 0 {
		t.Fatalf("problems = %v, want none", problems)
	}
	want := []Finding{
		{Kind: "copy", Name: "stored profile", File: "src/use-user.ts", Line: 102, Value: "S.server"},
		{Kind: "state", Name: "retry count", File: "src/api.ts", Line: 7, Value: "none"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("findings = %+v, want %+v", got, want)
	}
	if line := got[0].Text(); line != "copy | stored profile | src/use-user.ts:102 | S.server" {
		t.Fatalf("Text = %q", line)
	}
}

// TestParseAuditTakesNoneAsNoFinding checks that the one line none is a good answer with no finding.
func TestParseAuditTakesNoneAsNoFinding(t *testing.T) {
	got, problems := ParseAudit("## Findings\n- none\n\nSUMMARY: no finding\nSTATUS: done\n")
	if len(got) != 0 || len(problems) != 0 {
		t.Fatalf("findings = %+v, problems = %v, want neither", got, problems)
	}
}

// TestParseAuditRefusesABadOutput checks each output that the program refuses.
func TestParseAuditRefusesABadOutput(t *testing.T) {
	cases := []struct {
		name string
		text string
		want string
	}{
		{"no section", "SUMMARY: done\nSTATUS: done\n", "no ## Findings section"},
		{"a section with no line", "## Findings\n\nSUMMARY: done\nSTATUS: done\n", "## Findings has no line"},
		{"a kind that does not exist", "## Findings\n- bug | stored profile | a.ts:1 | none\n", "bad line under Findings: bug | stored profile"},
		{"a rule id and no place in the code", "## Findings\n- copy | stored profile | R3 | none\n", "bad line under Findings: copy | stored profile | R3"},
		{"three fields", "## Findings\n- copy | stored profile | a.ts:1\n", "bad line under Findings: copy | stored profile | a.ts:1"},
		{"no value", "## Findings\n- copy | stored profile | a.ts:1 |\n", "bad line under Findings"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, problems := ParseAudit(tc.text)
			if len(got) != 0 || len(problems) != 1 || !strings.Contains(problems[0], tc.want) {
				t.Fatalf("findings = %+v, problems = %v, want no finding and one problem with %q", got, problems, tc.want)
			}
		})
	}
}
