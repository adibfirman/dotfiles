package drive

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"forge/internal/judge"
	"forge/internal/store"
)

// reviewRisks is a review with no must fix and with 2 risks.
const reviewRisks = "SKILLS: technical, code-review\nVERDICT: pass\nCOMPARE: match\n## Must fix\n- none\n\n## Risks\n" +
	"- x.txt:1: the write fails and no one sees it | Question: 1 | Steps: make the disk full, then save\n" +
	"- x.txt:2: the row stays when the second write fails | Question: 2 | Steps: stop the program between the writes\n\nSTATUS: done\n"

// toRisks runs round 1 with no law to the stop for the 2 risks of the review.
func (e *env) toRisks() {
	e.t.Helper()
	e.config("true")
	e.toReview()
	e.out("review", reviewRisks)
	e.tick()
	if r := e.latest(); !WaitsForRisks(r) {
		e.t.Fatalf("round = %s %q, want a stop for the risks", r.Status, r.StopReason)
	}
}

// spec returns the text of SPEC.md.
func (e *env) spec() string {
	e.t.Helper()
	text, err := readOptional(e.run.SpecPath())
	if err != nil {
		e.t.Fatal(err)
	}
	return text
}

// TestRisksOfTheReviewWaitForTheUser checks the stop: findings.md has each risk with its steps, nothing is committed, and
// only a decision on each risk goes on.
func TestRisksOfTheReviewWaitForTheUser(t *testing.T) {
	e := newEnv(t, "auto")
	e.toRisks()
	text, err := readOptional(FindingsPath(e.run, 1))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"## N1: the write fails and no one sees it", "- Where: x.txt:1", "- Kind: a failure becomes invisible", "- Steps: make the disk full, then save", "## N2: ", "--accept N1,N2"} {
		if !strings.Contains(text, want) {
			t.Errorf("findings.md lacks %q:\n%s", want, text)
		}
	}
	if r := e.latest(); r.Node("commit-app") != nil {
		t.Error("the round has a commit node before the decision of the user")
	}
	if _, err := ResumeUntil(e.run, ""); err == nil || !strings.Contains(err.Error(), "--accept") {
		t.Errorf("a plain resume: %v, want a refusal that names --accept", err)
	}
	if err := ResumeWithNote(e.run, "go on"); err == nil || !strings.Contains(err.Error(), "--accept") {
		t.Errorf("a resume with a note: %v, want a refusal that names --accept", err)
	}
	for _, tt := range []struct {
		name        string
		accept, fix []string
		note, want  string
	}{
		{name: "one risk has no decision", accept: []string{"N1"}, want: "no decision for N2"},
		{name: "two decisions for one risk", accept: []string{"N1", "N2"}, fix: []string{"N2"}, want: "N2 is there twice"},
		{name: "an unknown risk", accept: []string{"N1", "N2", "N7"}, want: "no risk N7"},
		{name: "a note with nothing to fix", accept: []string{"N1", "N2"}, note: "x", want: "a note is for the risks to fix"},
	} {
		if err := DecideRisks(e.run, tt.accept, tt.fix, tt.note); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: %v, want %q", tt.name, err, tt.want)
		}
	}
	if r := e.latest(); !WaitsForRisks(r) || strings.Contains(e.spec(), "Accepted risks") {
		t.Errorf("a refused decision changed the round (%s) or the spec:\n%s", r.Status, e.spec())
	}
}

// TestAcceptedRisksGoIntoTheSpecAndThePullRequest checks the decision to accept: the round goes on to the commit with no
// new review, and the commit agent gets the risks.
func TestAcceptedRisksGoIntoTheSpecAndThePullRequest(t *testing.T) {
	e := newEnv(t, "auto")
	e.toRisks()
	if err := DecideRisks(e.run, []string{"N2", "N1"}, nil, ""); err != nil {
		t.Fatal(err)
	}
	e.tick()
	if e.lastNode() != "commit-app" || e.reviewCount() != 1 {
		t.Fatalf("last start = %s, %d reviews, want the commit after 1 review", e.lastNode(), e.reviewCount())
	}
	line := "A1: x.txt:1: the write fails and no one sees it. Steps: make the disk full, then save"
	if !strings.Contains(e.spec(), "## Accepted risks\n\n- "+line+"\n- A2: x.txt:2: ") {
		t.Errorf("SPEC.md lacks the accepted risks:\n%s", e.spec())
	}
	if task := e.lastStart("commit-app").Task; !strings.Contains(task, "Accepted risks of the spec, for `## Accepted risks` of PR.md:\n- "+line) {
		t.Errorf("the commit task lacks the accepted risks:\n%s", task)
	}
	if report := buildReport(e.run, e.latest()); !strings.Contains(report, "## Accepted risks\n- "+line) {
		t.Errorf("the report lacks the accepted risks:\n%s", report)
	}
}

// TestARiskToFixBecomesARule follows the decision to fix: the model and the laws get the risk, the code gets a fix after
// them also when the laws agent does not ask for it, and the next review looks at the risk again.
func TestARiskToFixBecomesARule(t *testing.T) {
	e := newEnv(t, "auto")
	e.toRisks()
	if err := DecideRisks(e.run, []string{"N2"}, []string{"N1"}, "tell the user in the app"); err != nil {
		t.Fatal(err)
	}
	if spec := e.spec(); !strings.Contains(spec, "the user wants this risk of the review fixed: x.txt:1: the write fails") || !strings.Contains(spec, "- A1: x.txt:2: ") {
		t.Errorf("SPEC.md lacks the follow-up or the accepted risk:\n%s", spec)
	}
	e.tick()
	model := e.lastStart("model").Task
	for _, want := range []string{"when the model cannot show a risk, change it", "- x.txt:1: the write fails", "The words of the user: tell the user in the app"} {
		if !strings.Contains(model, want) {
			t.Errorf("the model task lacks %q:\n%s", want, model)
		}
	}
	if strings.Contains(model, "x.txt:2") {
		t.Errorf("the model task has the accepted risk:\n%s", model)
	}
	e.modelDone()
	e.tick()
	e.writeSpec(strings.Replace(e.spec(), "R2: the name is shown.", "R2: the name is shown.\nR3: a failed write shows a message.", 1))
	e.writeLaws("## Laws\n\n## Tests\n- R1, R2 | the row\n- R3 | a failed write shows a message\n")
	e.out("laws", "## Changes\n- R3: new\n\nSUMMARY: a new rule\nSTATUS: done\n")
	e.tick()
	if e.lastNode() != "fix-code" {
		t.Fatalf("last start = %s, want fix-code after the laws", e.lastNode())
	}
	task := e.lastStart("fix-code").Task
	if !strings.Contains(task, "## What to fix: risks of the review") || !strings.Contains(task, "- x.txt:1: the write fails and no one sees it Steps: make the disk full") || strings.Contains(task, "x.txt:2") {
		t.Errorf("the fix task must have the risk to fix and not the accepted one:\n%s", task)
	}
	e.fixWrites("fix-code", "row, and a message\n")
	if e.lastNode() != "review" {
		t.Fatalf("last start = %s, want review after the fix", e.lastNode())
	}
	if task := e.lastStart("review").Task; !strings.Contains(task, "## Risks of your last review") || !strings.Contains(task, "Steps: make the disk full, then save (the user wanted this risk fixed)") {
		t.Errorf("the review task lacks the risks of the last review:\n%s", task)
	}
	if left, err := risksToFix(e.run, 1); err != nil || len(left) != 0 {
		t.Errorf("risks to fix after the fix = %v %v, want none: a later laws run must not start the fix again", left, err)
	}
	e.out("review", reviewPass)
	e.tick()
	if e.lastNode() != "commit-app" {
		t.Fatalf("last start = %s, want the commit after a review with no risk", e.lastNode())
	}
}

// TestCodeThatChangedDuringTheStopIsReviewedAgain checks that an accepted risk does not commit code that no review read.
func TestCodeThatChangedDuringTheStopIsReviewedAgain(t *testing.T) {
	e := newEnv(t, "auto")
	e.toRisks()
	writeTo(t, filepath.Join(e.run.Worktree, "x.txt"), "an edit of the user\n")
	if err := DecideRisks(e.run, []string{"N1", "N2"}, nil, ""); err != nil {
		t.Fatal(err)
	}
	e.tick()
	if e.lastNode() != "review" || e.reviewCount() != 2 {
		t.Fatalf("last start = %s, %d reviews, want a second review", e.lastNode(), e.reviewCount())
	}
}

// TestAMustFixComesBeforeTheRisks checks a review with a must fix and a risk: the fix runs first, and the next review
// gets the risk, so it is not lost.
func TestAMustFixComesBeforeTheRisks(t *testing.T) {
	e := newEnv(t, "auto")
	e.config("true")
	e.toReview()
	e.out("review", strings.Replace(strings.Replace(reviewRisks, "VERDICT: pass", "VERDICT: fix", 1), "## Must fix\n- none", "## Must fix\n- x.txt:1: wrong row", 1))
	e.tick()
	if r := e.latest(); r.Status != store.RoundRunning || e.lastNode() != "fix-review" {
		t.Fatalf("round = %s, last start = %s, want the fix of the must fix first", r.Status, e.lastNode())
	}
	e.fixWrites("fix-review", "the right row\n")
	if task := e.lastStart("review").Task; !strings.Contains(task, "## Risks of your last review") || !strings.Contains(task, "- x.txt:2: the row stays") {
		t.Errorf("the next review task lacks the risks:\n%s", task)
	}
}

// TestOnlyTheUserChangesTheAcceptedRisksOfAReview checks that an agent that writes SPEC.md can not add or drop such a
// line, in the laws node and in the explore node of a follow-up.
func TestOnlyTheUserChangesTheAcceptedRisksOfAReview(t *testing.T) {
	e := newEnv(t, "auto")
	risk := judge.Item{ID: "A1", Text: "x.txt:1: no retry"}
	with := judge.WithReviewRisks(specText, []judge.Item{risk})
	keep := map[string]func() error{
		"laws":    func() error { return restoreAcceptedRisks(e.run, 1) },
		"explore": func() error { return keepAcceptedRisks(e.run, with, map[string]string{}) },
	}
	writeTo(t, specBeforeLawsPath(e.run, 1), with)
	for name, restore := range keep {
		for _, now := range []string{specText, judge.WithReviewRisks(specText, []judge.Item{{ID: "A1", Text: "nothing"}, {ID: "A2", Text: "more"}})} {
			e.writeSpec(now)
			if err := restore(); err != nil {
				t.Fatal(err)
			}
			if got := judge.ReviewRisksOf(e.spec()); !slices.Equal(got, []judge.Item{risk}) {
				t.Errorf("%s: accepted risks = %v, want only %v", name, got, risk)
			}
		}
	}
}

// reviewWithAcceptedRisk is a review that passes and that calls one risk accepted, with this id.
func reviewWithAcceptedRisk(id string) string {
	return strings.Replace(reviewPass, "## Risks\n- none\n", "## Risks\n- none\n\n## Accepted risks\n- "+id+": x.txt:1: no retry\n\n", 1)
}

// TestAnAcceptedRiskOfAReviewNeedsItsSpecLine checks that a review cannot call a risk accepted when the spec does not.
func TestAnAcceptedRiskOfAReviewNeedsItsSpecLine(t *testing.T) {
	e := newEnv(t, "auto")
	e.config("true")
	e.toReview()
	e.out("review", reviewWithAcceptedRisk("A9"))
	e.tick()
	if got := e.node("review").LastError; !strings.Contains(got, "names A9, and SPEC.md has no such") {
		t.Fatalf("review error = %q, want the unknown id", got)
	}
	e.tick()
	e.out("review", reviewWithAcceptedRisk("D1"))
	e.tick()
	if task := e.lastStart("commit-app").Task; !strings.Contains(task, "Where the review found accepted risks in the code:\n- D1: x.txt:1: no retry") {
		t.Errorf("the commit task lacks the place of the accepted risk:\n%s", task)
	}
}

// TestADecisionOfAnAgentAcceptsNoRisk checks that only a decision with its own mark (user) accepts a risk of a review.
func TestADecisionOfAnAgentAcceptsNoRisk(t *testing.T) {
	for name, decision := range map[string]string{
		"no mark":                      "D2: no retry.",
		"the mark of another decision": "D2: no retry. Reason: D1 (user) says it.",
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, "auto")
			e.config("true")
			e.toReview()
			e.writeSpec(strings.Replace(specText, "D1: keep the row. (user)\n", "D1: keep the row. (user)\n"+decision+"\n", 1))
			e.out("review", reviewWithAcceptedRisk("D2"))
			e.tick()
			if got := e.node("review").LastError; !strings.Contains(got, "names D2, and that decision has no (user) mark of its own") {
				t.Errorf("review error = %q, want a refusal of the decision of an agent", got)
			}
			if r := e.latest(); r.Node("commit-app") != nil {
				t.Error("the round went on to the commit with a risk that the user did not accept")
			}
		})
	}
}
