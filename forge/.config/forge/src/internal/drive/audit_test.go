package drive

import (
	"strings"
	"testing"

	"forge/internal/judge"
	"forge/internal/store"
)

// auditOneFinding is the output of an audit with one finding. README.md has one line in the repo of the tests.
const auditOneFinding = "## Findings\n- copy | stored profile | README.md:1 | draft_keeps\n\n## Raised facts\n- none\n\nSUMMARY: one finding\nSTATUS: done\n"

// toAudit runs round 1 up to the audit node: the model node is done, and the audit node runs.
func (e *env) toAudit() {
	e.t.Helper()
	e.toExplore()
	e.writeSpec(specText)
	e.out("explore", "STATUS: done\n")
	e.tick()
	e.writeModel(testModel, testModelMap)
	e.out("model", "SUMMARY: model written\nSTATUS: done\n")
	e.tick()
	if got := e.node("audit").Status; got != store.NodeRunning {
		e.t.Fatalf("audit status = %s, want running after the model node", got)
	}
}

// TestAuditWithAFindingRunsTheModelAgain checks the loop of the model and the audit: a finding sends the model node
// back with the finding in its task, the second audit names the earlier finding, and an audit with no finding
// starts the laws node.
func TestAuditWithAFindingRunsTheModelAgain(t *testing.T) {
	e := newEnv(t, "auto")
	e.toAudit()
	if role := e.lastStart("audit").Role; role != "audit" {
		t.Fatalf("the audit node started with the role %q, want audit", role)
	}
	if task := e.lastStart("audit").Task; !strings.Contains(task, "This is audit pass 1 of 2 in this round.") {
		t.Fatalf("the audit task lacks the pass line:\n%s", task)
	}
	e.out("audit", auditOneFinding)
	e.tick()

	r := e.latest()
	if r.Node("laws") != nil {
		t.Fatal("the laws node exists, want none while the audit has a finding below the limit")
	}
	if got := e.node("model").Status; got != store.NodeRunning {
		t.Fatalf("model status = %s, want running again after the finding", got)
	}
	if a := e.node("audit"); a.Status != store.NodeWaiting || a.Passes != 1 {
		t.Fatalf("audit status = %s, passes = %d, want waiting with 1 pass", a.Status, a.Passes)
	}
	want := "## Findings of the audit\n- copy | stored profile | README.md:1 | draft_keeps\n"
	if task := e.lastStart("model").Task; !strings.Contains(task, want) {
		t.Fatalf("the model task lacks %q:\n%s", want, task)
	}

	// The model agent puts the part under Left out: the map changes, so the audit runs again.
	e.writeModel(testModel, testModelMap+"- stored profile | README.md:1 | not a part of this change\n")
	e.out("model", "SUMMARY: model written\nSTATUS: done\n")
	e.tick()
	task := e.lastStart("audit").Task
	if !strings.Contains(task, "This is audit pass 2 of 2 in this round.") || !strings.Contains(task, "## Findings of the audit before this one\n- copy | stored profile | README.md:1 | draft_keeps\n") {
		t.Fatalf("the second audit task lacks the pass line or the earlier finding:\n%s", task)
	}
	e.out("audit", auditNone)
	e.tick()
	laws := e.node("laws")
	if laws.Status != store.NodeRunning || !contains(laws.Deps, "audit") {
		t.Fatalf("laws status = %s, deps = %v, want running with the dep audit", laws.Status, laws.Deps)
	}
	rec, err := loadAudit(e.run)
	if err != nil || len(rec.Findings) != 0 {
		t.Fatalf("audit record = %+v, %v; want no open finding", rec, err)
	}
}

// TestAuditAtTheLimitGoesOnWithOpenFindings checks that with a limit of 1 pass a finding does not send the model
// node back: the laws node starts, and the record and the proposal keep the finding.
func TestAuditAtTheLimitGoesOnWithOpenFindings(t *testing.T) {
	e := newEnv(t, "auto")
	e.setLoops(`{"audit":{"rounds":1}}`)
	e.toAudit()
	e.out("audit", auditOneFinding)
	e.tick()

	if got := e.node("model").Status; got != store.NodeDone {
		t.Fatalf("model status = %s, want done: the limit of 1 pass is reached", got)
	}
	if got := e.node("laws").Status; got != store.NodeRunning {
		t.Fatalf("laws status = %s, want running", got)
	}
	rec, err := loadAudit(e.run)
	if err != nil || len(rec.Findings) != 1 || rec.Findings[0] != "copy | stored profile | README.md:1 | draft_keeps" {
		t.Fatalf("audit record = %+v, %v; want the one open finding", rec, err)
	}
	section := judge.AuditSection(rec.Findings)
	if !strings.Contains(section, "## Open findings of the audit") || !strings.Contains(section, "- copy | stored profile | README.md:1 | draft_keeps\n") {
		t.Fatalf("the proposal section lacks the heading or the finding:\n%s", section)
	}
}

// TestAuditRefusesAFindingWhoseLineIsNotThere checks that a finding must name a place in the code that exists: the
// try fails, and no laws node is added.
func TestAuditRefusesAFindingWhoseLineIsNotThere(t *testing.T) {
	e := newEnv(t, "auto")
	e.toAudit()
	e.out("audit", "## Findings\n- copy | stored profile | nofile.go:3 | draft_keeps\n\nSUMMARY: one finding\nSTATUS: done\n")
	e.tick()

	if got := e.node("audit").LastError; !strings.Contains(got, "stored profile names nofile.go") {
		t.Fatalf("audit error = %q, want the problem of the file that is not there", got)
	}
	r := e.latest()
	if r.Node("laws") != nil {
		t.Fatal("the laws node exists after an audit that the program refused")
	}
	if rec, err := loadAudit(e.run); err != nil || rec.Model != "" {
		t.Fatalf("audit record = %+v, %v; want no record for a refused audit", rec, err)
	}
}

// TestAuditStartsNoAgentWhenTheModelDidNotChange checks that an audit node that starts again for the same model and
// map is done with no agent, and that a changed map needs an audit again.
// A round that starts on another commit is audited again, also with the same model.
// A round that starts on another commit is audited again, also with the same model.
func TestAuditStartsNoAgentWhenTheModelDidNotChange(t *testing.T) {
	e := newEnv(t, "auto")
	e.toAudit()
	e.out("audit", auditNone)
	e.tick()

	starts := len(e.ag.starts)
	r := e.latest()
	r.Node("audit").Status = store.NodeWaiting
	if err := startAgentNode(&e.run, e.d, &r, "audit"); err != nil {
		t.Fatal(err)
	}
	a := r.Node("audit")
	if a.Status != store.NodeDone || len(e.ag.starts) != starts || a.Summary != "the model did not change since the last audit" {
		t.Fatalf("audit status = %s, summary = %q, agent starts = %d (before: %d); want done with no new agent", a.Status, a.Summary, len(e.ag.starts), starts)
	}

	if same, err := auditUpToDate(e.run, r); err != nil || !same {
		t.Fatalf("auditUpToDate = %v, %v for the same model in the same round; want true", same, err)
	}
	next := r
	next.BaseCommits = map[string]string{"app": "0123abc"}
	if same, err := auditUpToDate(e.run, next); err != nil || same {
		t.Fatalf("auditUpToDate = %v, %v for a round that starts on another commit; want false", same, err)
	}

	e.writeModel(testModel, testModelMap+"- stored profile | README.md:1 | not a part of this change\n")
	if same, err := auditUpToDate(e.run, r); err != nil || same {
		t.Fatalf("auditUpToDate = %v, %v after a change of the map; want false", same, err)
	}
}
