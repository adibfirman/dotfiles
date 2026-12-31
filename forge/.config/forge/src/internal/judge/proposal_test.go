package judge

import (
	"strings"
	"testing"
)

// TestParseLawNote checks the three lines of a note, and one problem for each line that is missing or empty.
func TestParseLawNote(t *testing.T) {
	note, problems := ParseLawNote("Intent: a second cancel changes nothing.\nWhy: a retry or a double click must not change the order again.\nDefs: cancel, `M.confirm`, leave_end.go,\n")
	if len(problems) != 0 || strings.Join(note.Defs, " ") != "cancel confirm leave_end.go" || note.Intent != "a second cancel changes nothing." || note.Why != "a retry or a double click must not change the order again." {
		t.Fatalf("note = %+v, problems = %v", note, problems)
	}
	cases := []struct{ name, text, want string }{
		{"no file", "", "no Intent line and no Why line and no Defs line"},
		{"no why", "Intent: x\nDefs: a\n", "no Why line"},
		{"an empty intent", "Intent:\nWhy: y\nDefs: a\n", "no Intent line"},
		{"no name of a def", "Intent: x\nWhy: y\nDefs: ,\n", "no Defs line"},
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

// TestProposal checks the parts of the proposal: the count of the laws that wait, full entries (without Bend
// code) for new and changed laws, compact 1-line lists for model-changed and already-approved laws, the logic
// rules with no law, and the parts of the model that are left out or come from a rule.
func TestProposal(t *testing.T) {
	laws := []ProposalLaw{
		{
			Law:   Law{Slug: "cancel-idempotent", Title: "A second cancel changes nothing", Rules: []string{"R2", "R3"}, Class: "RACE"},
			Note:  LawNote{Intent: "Cancel can run many times with the same result.", Why: "A retry must not change the order again."},
			State: "new",
		},
		{
			Law:   Law{Slug: "tenant-isolation", Title: "A tenant never reads another tenant's data", Rules: []string{"R5"}, Sec: true},
			Note:  LawNote{Intent: "One tenant, one data set.", Why: "A leak is a breach."},
			State: "approved",
		},
		{
			Law:   Law{Slug: "cancel-stays", Title: "A cancelled order stays cancelled", Rules: []string{"R4"}},
			Note:  LawNote{Intent: "A confirm cannot bring a cancelled order back.", Why: "A late event must not open the order again."},
			State: "changed",
		},
		{
			Law:   Law{Slug: "quota-cap", Title: "Quota never goes negative", Rules: []string{"R6"}, Class: "STATE"},
			Note:  LawNote{Intent: "Balance stays non-negative.", Why: "Negative quota lets a user overspend."},
			State: "model-changed",
		},
	}
	tests := []TestLine{
		{Rule: "R7", Text: "The title of the window is \"Orders\" (screen text)"},
		{Rule: "R9", Text: "payment_canceled carries the order ref no (not in the model: the payment intent cache)"},
	}
	mm, _ := ParseModelMap(goodMap)
	mm.LeftOut = append(mm.LeftOut, MapLine{Name: "badge", Source: "a.ts:9", Reason: UnusedReason}, MapLine{Name: "logo", Source: "a.ts:12", Reason: UnusedReason})
	text := Proposal(laws, tests, mm)
	for _, want := range []string{
		"# Proposed laws: 3 of 4 wait for your approval",
		"## 1. A second cancel changes nothing",
		"- Slug: `cancel-idempotent`. Rules: R2, R3. Class: RACE.\n",
		"- State: new\n",
		"- Intent: Cancel can run many times with the same result.\n",
		"- Why it matters: A retry must not change the order again.\n",
		"- File: `laws/cancel-idempotent/LAWS.bend`\n",
		"## 2. A cancelled order stays cancelled",
		"- State: changed since your last approval\n",
		"- File: `laws/cancel-stays/LAWS.bend`\n",
		"## Laws whose file did not change (model changed): 1\n\n- `quota-cap` (STATE, R6) — Quota never goes negative\n",
		"## Already approved (unchanged): 1\n\n- `tenant-isolation` (SEC, R5) — A tenant never reads another tenant's data\n",
		"## Rules about logic that have no law\n\n- R9 | payment_canceled carries the order ref no (not in the model: the payment intent cache)\n",
		"- The model has 3 defs and 1 states.",
		"  - Status.Archived | src/types.ts:15 | no rule of the spec touches it\n- Taken out by the program, because no law uses them (2): badge, logo\n",
		"- In the model from a rule, not from the code:\n  - refund | R3\n",
		"2 rules have a test line and no law.",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("the proposal lacks %q:\n%s", want, text)
		}
	}
	for _, forbid := range []string{"```", "One tenant, one data set.", "Balance stays non-negative."} {
		if strings.Contains(text, forbid) {
			t.Fatalf("the proposal must not contain %q:\n%s", forbid, text)
		}
	}
	if strings.Contains(text, "- R7 |") {
		t.Fatalf("the proposal lists a screen text rule as a logic rule with no law:\n%s", text)
	}
}

// TestPBTSection checks the table of the random tests, the use case of a law that is false for an input, and that only
// a weak test with no decision asks for one.
func TestPBTSection(t *testing.T) {
	tests := []ProposalPBT{
		{Law: Law{Slug: "a", Title: "A cancel can run again"}, Result: "strong", Runs: 20000, Hits: 500},
		{Law: Law{Slug: "b", Title: "One window is open"}, Result: "weak", Reason: "only 3 inputs reach the condition.", Runs: 20000, Hits: 3},
		{Law: Law{Slug: "c", Title: "A refund runs once"}, Result: "weak", Reason: "old", Accepted: true},
		{Law: Law{Slug: "d", Title: "The cap holds"}, Result: "counterexample", UseCase: "Rule R2 breaks: two calls pass the cap.\n"},
	}
	text := PBTSection(tests)
	for _, want := range []string{
		"the test fails on a model with a mistake | 1 | a |\n",
		"| weak: the test shows too little | 2 | b, c |\n",
		"| counterexample: the law is false for an input | 1 | d |\n",
		"### Laws that are false for an input: 1\n",
		"#### The cap holds (`d`)\n\nRule R2 breaks: two calls pass the cap.\n",
		"### Weak tests that you accept with your approval: 1\n",
		"- `b` | only 3 inputs reach the condition. 20000 inputs, 3 reach the condition of the law\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the section lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "- `c` |") {
		t.Errorf("the section asks again for the accepted weak test c:\n%s", text)
	}
	if got := PBTSection(nil); got != "" {
		t.Errorf("the section with no test = %q, want no text", got)
	}
}

// TestFactsSection checks the count and the ids for each label, a raised fact, and the risks of the approval.
func TestFactsSection(t *testing.T) {
	facts := []ProposalFact{
		{ID: "F1", Label: LabelOwn},
		{ID: "F2", Label: LabelOutside, Raised: "the audit: it is about the push server"},
		{ID: "F3", Label: LabelOwn},
	}
	text := FactsSection(facts, []Item{{ID: "F2", Text: "The list shows the older status"}})
	for _, want := range []string{
		"| own: the code of the run shows it | 2 | F1, F3 |\n",
		"| outside: the code of the run cannot show it | 1 | F2 |\n",
		"| unknown: it has no source | 0 | - |\n",
		"- F2 was raised to outside by the audit: it is about the push server\n",
		"## Risks that you accept with your approval: 1\n\n- F2 | The list shows the older status\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the section lacks %q:\n%s", want, text)
		}
	}
	if got := FactsSection(facts, nil); strings.Contains(got, "Risks that you accept") {
		t.Errorf("the section has a risk part with no risk:\n%s", got)
	}
	if got := FactsSection(nil, nil); got != "" {
		t.Errorf("the section of a run with no fact = %q, want no text", got)
	}
}
