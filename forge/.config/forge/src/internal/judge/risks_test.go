package judge

import (
	"reflect"
	"strings"
	"testing"
)

// TestParseReviewRisks checks the risks of a review: each one needs its place, its question, and its steps.
func TestParseReviewRisks(t *testing.T) {
	good := "- app/src/push.ts:40-52: the push fails and no one sees it | Question: 1 | Steps: turn the network off; save | then look at the log\n"
	want := []ReviewRisk{{Path: "app/src/push.ts:40", What: "the push fails and no one sees it", Question: 1, Steps: "turn the network off; save | then look at the log"}}
	tests := []struct {
		name, text string
		risks      []ReviewRisk
		known      []KnownRisk
		problem    string
	}{
		{name: "one risk, then the last lines of the output", text: "## Risks\n" + good + "SUMMARY: one risk: see above\nSTATUS: done\n", risks: want},
		{name: "none", text: "## Risks\n- none\n"},
		{name: "no section", text: "VERDICT: pass\n", problem: "no ## Risks section"},
		{name: "no place", text: "## Risks\n- the push fails | Question: 1 | Steps: a\n", problem: "no <path>:<line>"},
		{name: "no steps", text: "## Risks\n- a.ts:1: it fails | Question: 1\n", problem: "needs `| Question"},
		{name: "steps none", text: "## Risks\n- a.ts:1: it fails | Question: 2 | Steps: none.\n", problem: "no concrete steps"},
		{name: "question 4", text: "## Risks\n- a.ts:1: it fails | Question: 4 | Steps: do it\n", problem: "not 1, 2, or 3"},
		{
			name: "accepted risks", text: "## Risks\n- none\n\n## Accepted risks\n- A2: `a.ts:9`: two rows show\n- D4: b.ts:1: no retry\n",
			known: []KnownRisk{{ID: "A2", Path: "a.ts:9", What: "two rows show"}, {ID: "D4", Path: "b.ts:1", What: "no retry"}},
		},
		{name: "accepted risk with a rule id", text: "## Risks\n- none\n## Accepted risks\n- R2: a.ts:9: two rows\n", problem: "bad line under ## Accepted risks"},
		{name: "accepted risk with no place", text: "## Risks\n- none\n## Accepted risks\n- A2: two rows\n", problem: "has no <path>:<line>"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			risks, known, problems := ParseReviewRisks(tt.text)
			if !reflect.DeepEqual(risks, tt.risks) || !reflect.DeepEqual(known, tt.known) {
				t.Errorf("got risks %+v, known %+v, want %+v, %+v", risks, known, tt.risks, tt.known)
			}
			got := strings.Join(problems, "; ")
			if tt.problem == "" && got != "" || !strings.Contains(got, tt.problem) {
				t.Errorf("problems = %q, want %q", got, tt.problem)
			}
		})
	}
}

// TestAcceptReviewRisks checks that an accepted risk of a review gets the next free id, and that the risks about facts
// in the same section stay.
func TestAcceptReviewRisks(t *testing.T) {
	spec := "# T\n## Decisions\n- D1: x\n\n## Accepted risks\n\n- F2: two rows show\n- A3: a.ts:1: old risk\n\n## Out of scope\nnone\n"
	got := AcceptReviewRisks(spec, []ReviewRisk{{Path: "b.ts:7", What: "no retry", Question: 2, Steps: "stop the server"}})
	want := []string{"F2: two rows show", "A3: a.ts:1: old risk", "A4: b.ts:7: no retry. Steps: stop the server"}
	if lines := AcceptedRiskLines(got); !reflect.DeepEqual(lines, want) {
		t.Errorf("lines = %q, want %q", lines, want)
	}
	if !strings.Contains(got, "## Out of scope\nnone") {
		t.Errorf("the next section changed:\n%s", got)
	}
	if again := WithAcceptedRisks(got, AcceptedRisks(got)); !reflect.DeepEqual(ReviewRisksOf(again), ReviewRisksOf(got)) {
		t.Errorf("writing the risks about facts changed the risks of the reviews:\n%s", again)
	}
	if fresh := AcceptReviewRisks("# T\n## Decisions\n- D1: x\n", []ReviewRisk{{Path: "b.ts:7", What: "no retry!", Steps: "s"}}); !strings.Contains(fresh, "## Accepted risks\n\n- A1: b.ts:7: no retry! Steps: s") {
		t.Errorf("a spec with no section: got\n%s", fresh)
	}
}

// TestHasUserMark checks that the mark (user) counts only when it belongs to the decision itself.
func TestHasUserMark(t *testing.T) {
	tests := []struct {
		line string
		want bool
	}{
		{"D1 (user): keep the row.", true},
		{"D1. (user) keep the row, as D4 says", true},
		{"D1: keep the row. (user)", true},
		{"D1: keep the row **(user)**.", true},
		{"D1: no retry.", false},
		{"D1: Replaced by D96 (user) and D119: the header is sent.", false},
		{"D1: Replaced by D96 (user)", false},
		{"D1: Replaced by D96 **(user)**", false},
		{"D1: the event keeps its name. Reason: D63 (user) says so.", false},
	}
	for _, tt := range tests {
		decisions := ParseSpec("# T\n## Decisions\n- " + tt.line + "\n").Decisions
		if len(decisions) != 1 {
			t.Fatalf("ParseSpec(%q) gives %d decisions, want 1", tt.line, len(decisions))
		}
		if got := HasUserMark(decisions[0]); got != tt.want {
			t.Errorf("HasUserMark(%q) = %v, want %v", tt.line, got, tt.want)
		}
	}
}
