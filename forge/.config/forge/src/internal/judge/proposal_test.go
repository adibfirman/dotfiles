package judge

import (
	"strings"
	"testing"
)

// TestParseLawNote checks the two lines of a note, and one problem for each line that is missing or empty.
func TestParseLawNote(t *testing.T) {
	note, problems := ParseLawNote("Intent: a second cancel changes nothing.\nWhy: a retry or a double click must not change the order again.\n")
	if len(problems) != 0 || note.Intent != "a second cancel changes nothing." || note.Why != "a retry or a double click must not change the order again." {
		t.Fatalf("note = %+v, problems = %v", note, problems)
	}
	cases := []struct{ name, text, want string }{
		{"no file", "", "no Intent line and no Why line"},
		{"no why", "Intent: x\n", "no Why line"},
		{"an empty intent", "Intent:\nWhy: y\n", "no Intent line"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, problems := ParseLawNote(tc.text)
			if got := strings.Join(problems, " and "); got != tc.want {
				t.Fatalf("problems = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestProposal checks the parts of the proposal: the count of the laws that wait, each law with its state, its
// note, and its Bend text with no import line, the logic rules with no law, and the parts of the model that are
// left out or come from a rule.
func TestProposal(t *testing.T) {
	laws := []ProposalLaw{
		{
			Law:   Law{Slug: "cancel-idempotent", Title: "A second cancel changes nothing", Rules: []string{"R2", "R3"}, Class: "RACE"},
			Note:  LawNote{Intent: "Cancel can run many times with the same result.", Why: "A retry must not change the order again."},
			Text:  "import Base\nimport ../MODEL.bend as M\n\n# Law: a second cancel changes nothing.\nlaw cancel_idempotent:\n  for s: M.Status\n  {M.cancel(M.cancel(s)) == M.cancel(s) : M.Status}\n",
			State: "new",
		},
		{
			Law:   Law{Slug: "tenant-isolation", Title: "A tenant never reads another tenant's data", Rules: []string{"R5"}, Sec: true},
			Note:  LawNote{Intent: "One tenant, one data set.", Why: "A leak is a breach."},
			Text:  "import Base\n\nlaw tenant_isolation:\n  {1n == 1n : Nat}\n",
			State: "approved",
		},
		{
			Law:   Law{Slug: "cancel-stays", Title: "A cancelled order stays cancelled", Rules: []string{"R4"}},
			Note:  LawNote{Intent: "A confirm cannot bring a cancelled order back.", Why: "A late event must not open the order again."},
			Text:  "import Base\nimport ../MODEL.bend as M\n\nlaw cancel_stays:\n  for s: M.Status\n  {M.confirm(M.cancel(s)) == M.cancel(s) : M.Status}\n",
			State: "changed",
		},
	}
	tests := []TestLine{
		{Rule: "R7", Text: "The title of the window is \"Orders\" (screen text)"},
		{Rule: "R9", Text: "payment_canceled carries the order ref no (not in the model: the payment intent cache)"},
	}
	mm, _ := ParseModelMap(goodMap)
	text := Proposal(laws, tests, mm)
	for _, want := range []string{
		"# Proposed laws: 2 of 3 wait for your approval",
		"## 3. A cancelled order stays cancelled",
		"- State: changed since your last approval\n",
		"## 1. A second cancel changes nothing",
		"- Slug: `cancel-idempotent`. Rules: R2, R3. Class: RACE.\n",
		"- State: new\n",
		"- Intent: Cancel can run many times with the same result.\n",
		"- Why it matters: A retry must not change the order again.\n",
		"```\n# Law: a second cancel changes nothing.\nlaw cancel_idempotent:\n  for s: M.Status\n  {M.cancel(M.cancel(s)) == M.cancel(s) : M.Status}\n```",
		"- Slug: `tenant-isolation`. Rules: R5. Access law (SEC).\n",
		"- State: approved before, and not changed\n",
		"## Rules about logic that have no law\n\n- R9 | payment_canceled carries the order ref no (not in the model: the payment intent cache)\n",
		"- The model has 3 defs and 1 states.",
		"  - Status.Archived | src/types.ts:15 | no rule of the spec touches it\n",
		"- In the model from a rule, not from the code:\n  - refund | R3\n",
		"2 rules have a test line and no law.",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("the proposal lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "import ") {
		t.Fatalf("the proposal shows an import line:\n%s", text)
	}
	if strings.Contains(text, "- R7 |") {
		t.Fatalf("the proposal lists a screen text rule as a logic rule with no law:\n%s", text)
	}
}
