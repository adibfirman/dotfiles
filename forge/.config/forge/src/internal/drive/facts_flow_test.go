package drive

import (
	"strings"
	"testing"

	"forge/internal/judge"
	"forge/internal/store"
)

// ownFactLine is the fact of specText. The code of the run shows it.
const ownFactLine = "- F1: The app has a readme. REF: README.md:1"

// outsideFactLine is a fact that only a page outside the code of the run shows.
const outsideFactLine = "- F2: The server drops a second row. REF: https://example.com/api"

// riskLawsText has no law, and it has the risk about the outside fact.
const riskLawsText = noLawsText + "\n## Risks\n- F2 | The server keeps both rows, and the user sees the row twice.\n"

// specWithFacts returns specText with other fact lines.
func specWithFacts(t *testing.T, lines ...string) string {
	t.Helper()
	if !strings.Contains(specText, ownFactLine) {
		t.Fatalf("specText has no line %q", ownFactLine)
	}
	return strings.Replace(specText, ownFactLine, strings.Join(lines, "\n"), 1)
}

// toLawsWithFacts runs round 1 up to the laws node, with a spec that has these fact lines.
func (e *env) toLawsWithFacts(lines ...string) {
	e.t.Helper()
	e.toExplore()
	e.writeSpec(specWithFacts(e.t, lines...))
	e.out("explore", "STATUS: done\n")
	e.tick()
	e.modelDone()
	if got := e.node("laws").Status; got != store.NodeRunning {
		e.t.Fatalf("laws status = %s, want running", got)
	}
}

// TestExploreRefusesAFactWithNoSource checks that a spec with a fact that has no REF fails the try, that the error says
// how to write a source, and that no label is saved. The next try with a source passes and saves the label.
func TestExploreRefusesAFactWithNoSource(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExplore()
	e.writeSpec(specWithFacts(t, "- F1: The app has a readme. Source: `README.md:1`"))
	e.out("explore", "STATUS: done\n")
	e.tick()
	if got := e.node("explore").LastError; !strings.Contains(got, "fact F1 has no REF") || !strings.Contains(got, judge.FactSourceForms) {
		t.Fatalf("explore error = %q, want the fact and the forms of a source", got)
	}
	if _, known, err := loadFactLabels(e.run); err != nil || known {
		t.Fatalf("labels known = %v, err = %v, want none after a refused spec", known, err)
	}
	e.tick()
	if task := e.lastStart("explore").Task; !strings.Contains(task, "## Facts to repair\n") || !strings.Contains(task, "- fact F1 has no REF\n") {
		t.Fatalf("the next explore task does not name the fact to repair:\n%s", task)
	}
	e.writeSpec(specText)
	e.out("explore", "STATUS: done\n")
	e.tick()
	labels, known, err := loadFactLabels(e.run)
	if err != nil || !known || labels["F1"].Label != judge.LabelOwn {
		t.Fatalf("labels = %+v, known = %v, err = %v, want F1 own", labels, known, err)
	}
}

// TestCheckFactRefusesASourceThatIsNotThere checks that the fact node fails when its file does not exist.
func TestCheckFactRefusesASourceThatIsNotThere(t *testing.T) {
	e := newEnv(t, "auto")
	writeTo(t, e.run.FactPath(1, 1), "ANSWER: x\nREF: app/none.go:1\n")
	if got, err := checkFact(e.run, "fact-r1-q1"); err != nil || !strings.Contains(got, "app/none.go is not there") {
		t.Fatalf("problem = %q, err = %v, want the missing file", got, err)
	}
	writeTo(t, e.run.FactPath(1, 1), "ANSWER: x\nREF: README.md:1\n")
	if got, err := checkFact(e.run, "fact-r1-q1"); err != nil || got != "" {
		t.Fatalf("problem = %q, err = %v, want none", got, err)
	}
}

// TestLawsTryNeedsALineForAnOutsideFact checks that the laws task names the fact, and that a try with no line for it
// fails.
func TestLawsTryNeedsALineForAnOutsideFact(t *testing.T) {
	e := newEnv(t, "auto")
	e.toLawsWithFacts(ownFactLine, outsideFactLine)
	if task := e.lastStart("laws").Task; !strings.Contains(task, "- Label outside: F2. ") {
		t.Fatalf("the laws task does not name F2:\n%s", task)
	}
	e.writeLaws(noLawsText)
	e.out("laws", "STATUS: done\n")
	e.tick()
	if got := e.node("laws").LastError; !strings.Contains(got, "fact F2 comes from outside and has no line") || strings.Contains(got, "F1") {
		t.Fatalf("laws error = %q, want only the outside fact", got)
	}
}

// TestARiskWaitsForTheApproval checks that a risk stops the round also with no law, that the proposal shows it, and
// that the approval writes it into the spec. After that, the round goes on and does not stop for the same risk.
func TestARiskWaitsForTheApproval(t *testing.T) {
	e := newEnv(t, "auto")
	e.toLawsWithFacts(ownFactLine, outsideFactLine)
	e.writeLaws(riskLawsText)
	e.out("laws", "STATUS: done\n")
	e.tick()
	r := e.latest()
	if !WaitsForApproval(r) || !strings.Contains(r.StopReason, "1 risks are not accepted yet") {
		t.Fatalf("round = %s %q, want a stop for the open risk", r.Status, r.StopReason)
	}
	proposal := readFile(t, ProposalPath(e.run))
	for _, want := range []string{
		"| outside: the code of the run cannot show it | 1 | F2 |",
		"## Risks that you accept with your approval: 1\n\n- F2 | The server keeps both rows, and the user sees the row twice.\n",
	} {
		if !strings.Contains(proposal, want) {
			t.Errorf("the proposal lacks %q:\n%s", want, proposal)
		}
	}
	if strings.Contains(readFile(t, e.run.SpecPath()), "Accepted risks") {
		t.Fatal("the spec has the risk before the approval")
	}
	if _, err := Approve(e.run); err != nil {
		t.Fatal(err)
	}
	if spec := readFile(t, e.run.SpecPath()); !strings.Contains(spec, "## Accepted risks\n\n- F2: The server keeps both rows, and the user sees the row twice.\n") {
		t.Fatalf("the spec lacks the accepted risk:\n%s", spec)
	}
	e.tick()
	if r := e.latest(); r.Status != store.RoundRunning || r.Node("plan") == nil {
		t.Fatalf("round = %s %q, want running with a plan node after the approval", r.Status, r.StopReason)
	}
}

// TestOnlyTheUserAcceptsARisk checks that a laws agent that writes the accepted risk into the spec itself does not
// get past the approval.
func TestOnlyTheUserAcceptsARisk(t *testing.T) {
	e := newEnv(t, "auto")
	e.toLawsWithFacts(ownFactLine, outsideFactLine)
	e.writeLaws(riskLawsText)
	spec := readFile(t, e.run.SpecPath())
	e.writeSpec(judge.WithAcceptedRisks(spec, []judge.Item{{ID: "F2", Text: "The server keeps both rows, and the user sees the row twice."}}))
	e.out("laws", "STATUS: done\n")
	e.tick()
	if r := e.latest(); !WaitsForApproval(r) || !strings.Contains(r.StopReason, "1 risks are not accepted yet") {
		t.Fatalf("round = %s %q, want a stop for the risk that the user did not accept", r.Status, r.StopReason)
	}
	if got := readFile(t, e.run.SpecPath()); strings.Contains(got, "Accepted risks") {
		t.Fatalf("the spec kept the text of the agent:\n%s", got)
	}
}

// TestExploreKeepsTheAcceptedRisks checks that a new spec without the section gets the accepted risk back, and that
// the risk goes away with its fact.
func TestExploreKeepsTheAcceptedRisks(t *testing.T) {
	e := newEnv(t, "auto")
	both := specWithFacts(t, ownFactLine, outsideFactLine)
	r := store.Round{N: 1}
	writeTo(t, specBeforePath(e.run, 1), judge.WithAcceptedRisks(both, []judge.Item{{ID: "F2", Text: "Two rows show."}}))
	e.writeSpec(both)
	if got, err := checkExplore(e.run, r); err != nil || got != "" {
		t.Fatalf("problem = %q, err = %v, want none", got, err)
	}
	if spec := readFile(t, e.run.SpecPath()); !strings.Contains(spec, "- F2: Two rows show.\n") {
		t.Fatalf("the new spec lost the accepted risk:\n%s", spec)
	}
	e.writeSpec(specText)
	if got, err := checkExplore(e.run, r); err != nil || got != "" {
		t.Fatalf("problem = %q, err = %v, want none", got, err)
	}
	if spec := readFile(t, e.run.SpecPath()); strings.Contains(spec, "Accepted risks") {
		t.Fatalf("the spec kept a risk of a fact that it does not have:\n%s", spec)
	}
}

// TestTheAuditRaisesAFact checks that the audit must judge the own facts, that a raised fact is outside for the laws
// node, and that a later spec with the same source does not lower the label.
func TestTheAuditRaisesAFact(t *testing.T) {
	e := newEnv(t, "auto")
	e.toAudit()
	if task := e.lastStart("audit").Task; !strings.Contains(task, "## Facts with the label own\nF1\n") {
		t.Fatalf("the audit task does not list the own facts:\n%s", task)
	}
	e.out("audit", "## Findings\n- none\n\nSUMMARY: no finding\nSTATUS: done\n")
	e.tick()
	if got := e.node("audit").LastError; !strings.Contains(got, "no ## Raised facts section") {
		t.Fatalf("audit error = %q, want the missing section", got)
	}
	e.tick()
	e.out("audit", "## Findings\n- none\n\n## Raised facts\n- F1 | the web server sends the readme\n\nSUMMARY: one raise\nSTATUS: done\n")
	e.tick()
	if task := e.lastStart("laws").Task; !strings.Contains(task, "- Label outside: F1. ") {
		t.Fatalf("the laws task does not name the raised fact:\n%s", task)
	}
	if got, err := checkExplore(e.run, e.latest()); err != nil || got != "" {
		t.Fatalf("problem = %q, err = %v, want none", got, err)
	}
	labels, _, err := loadFactLabels(e.run)
	want := factRecord{Label: judge.LabelOutside, Raised: "the audit: the web server sends the readme"}
	if err != nil || labels["F1"] != want {
		t.Fatalf("F1 = %+v, err = %v, want %+v", labels["F1"], err, want)
	}
}

// TestRaiseFactsRunsTheLawsAgain checks the raise of the user at the approval: a wrong id changes nothing, and a raised
// fact runs the model node and the laws node again with a note that names it.
func TestRaiseFactsRunsTheLawsAgain(t *testing.T) {
	e := newEnv(t, "auto")
	toApprovalStop(t, e)
	if err := RaiseFacts(e.run, []string{"F1", "F9"}, ""); err == nil || !strings.Contains(err.Error(), "no fact F9") {
		t.Fatalf("err = %v, want the id that is not in the spec", err)
	}
	if r := e.latest(); !WaitsForApproval(r) {
		t.Fatalf("round = %s %q, want the stop to stay after a refused raise", r.Status, r.StopReason)
	}
	if err := RaiseFacts(e.run, []string{"F1"}, "keep the law"); err != nil {
		t.Fatal(err)
	}
	e.tick()
	if task := e.lastStart("model").Task; !strings.Contains(task, "keep the law\nThe user raised the label of F1 to outside") {
		t.Fatalf("the model task lacks the note:\n%s", task)
	}
	labels, _, err := loadFactLabels(e.run)
	if err != nil || labels["F1"] != (factRecord{Label: judge.LabelOutside, Raised: "the user"}) {
		t.Fatalf("F1 = %+v, err = %v, want outside, raised by the user", labels["F1"], err)
	}
	if err := RaiseFacts(e.run, []string{"F1"}, ""); err == nil || !strings.Contains(err.Error(), "already has the label outside") {
		t.Fatalf("err = %v, want a refusal of a second raise", err)
	}
}
