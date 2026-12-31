package drive

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"forge/internal/store"
)

// lawsN returns laws.md with n laws, named law-1 to law-n, and one test line.
func lawsN(n int) string {
	var b strings.Builder
	b.WriteString("## Laws\n")
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "- law-%d | Law number %d | R1 | STATE\n", i, i)
	}
	b.WriteString("\n## Tests\n- R2 | the name shows\n")
	return b.String()
}

// slugsN returns the slugs of lawsN(n).
func slugsN(n int) []string {
	var out []string
	for i := 1; i <= n; i++ {
		out = append(out, fmt.Sprintf("law-%d", i))
	}
	return out
}

// modelText returns a MODEL.bend with the given number of events, and the given number of lines that are not
// blank and not a comment. The lines must be at least events + 1.
func modelText(events, lines int) string {
	var b strings.Builder
	b.WriteString("type Ev is Data:\n")
	for i := 0; i < events; i++ {
		fmt.Fprintf(&b, "  E%d{}\n", i)
	}
	b.WriteString("\n")
	for i := 0; i < lines-1-events; i++ {
		fmt.Fprintf(&b, "v%d = %d\n", i, i)
	}
	return b.String()
}

// checkLawsNow runs the laws check on the newest round and returns its problem text.
func checkLawsNow(e *env) string {
	e.t.Helper()
	problem, err := checkLaws(e.run, e.d, e.latest())
	if err != nil {
		e.t.Fatalf("checkLaws: %v", err)
	}
	return problem
}

// setModel writes MODEL.bend of the run.
func (e *env) setModel(text string) {
	writeTo(e.t, filepath.Join(e.run.LawsDir(), "MODEL.bend"), text)
}

// snapshotLaws saves the laws of the newest round as the laws node starts with them.
func (e *env) snapshotLaws() {
	e.t.Helper()
	if err := writeLawsBefore(e.run, e.latest().N); err != nil {
		e.t.Fatal(err)
	}
}

// TestNewLawRequiresClassTag checks that a new law without a 4th-field class tag fails checkLaws,
// while an existing law from lawsBefore or proved.json without a tag still passes.
func TestNewLawRequiresClassTag(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExplore()
	e.snapshotLaws()
	e.writeLaws("## Laws\n- fresh-law | Fresh law without tag | R1\n\n## Tests\n- R2 | the name shows\n", "fresh-law")
	if problem := checkLawsNow(e); !strings.Contains(problem, "law fresh-law has no class tag") {
		t.Fatalf("problem = %q, want missing class tag error", problem)
	}

	// An existing law recorded in lawsBefore keeps passing without a class tag (legacy run compatibility).
	e.snapshotLaws()
	if problem := checkLawsNow(e); problem != "" {
		t.Fatalf("problem = %q, want none for a legacy law in lawsBefore", problem)
	}
}

// TestProvedLegacyLawWithoutClassTagPasses checks that a proved law from an older run passes without a class tag.
func TestProvedLegacyLawWithoutClassTagPasses(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExplore()
	e.snapshotLaws()
	e.writeLaws("## Laws\n- old-law | Old law without tag | R1\n\n## Tests\n- R2 | the name shows\n", "old-law")
	if err := store.SaveProved(e.run, map[string]store.Proved{"old-law": {Round: 1}}); err != nil {
		t.Fatal(err)
	}
	if problem := checkLawsNow(e); problem != "" {
		t.Fatalf("problem = %q, want none for a proved legacy law", problem)
	}
}

// TestLawsAndModelHaveNoLimit checks that the number of laws and the size of the model have no limit:
// 10 laws, and a model of 20 events and 400 lines, pass.
func TestLawsAndModelHaveNoLimit(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExplore()
	e.snapshotLaws()
	e.setModel(testModel + "\n" + modelText(20, 400))
	e.writeLaws(lawsN(10), slugsN(10)...)
	if problem := checkLawsNow(e); problem != "" {
		t.Fatalf("problem = %q, want none: the laws and the model have no limit", problem)
	}
}

// TestUnprovedLawMovedToTestLineIsNoIssue checks that an unproved law whose rules are now test lines may leave laws.md.
func TestUnprovedLawMovedToTestLineIsNoIssue(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExplore()
	e.writeLaws(oneLawText, "draft-keeps-row")
	e.snapshotLaws()
	e.writeLaws("## Laws\n\n## Tests\n- R1 | the draft keeps its row\n- R2 | the name shows\n")
	if problem := checkLawsNow(e); problem != "" {
		t.Fatalf("problem = %q, want none for an unproved law that is now a test line", problem)
	}
}

// TestUnprovedLawDeletedWithoutTestLineIsIssue checks that an unproved law that leaves laws.md with no test line is an issue.
func TestUnprovedLawDeletedWithoutTestLineIsIssue(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExplore()
	e.writeLaws(oneLawText, "draft-keeps-row")
	e.snapshotLaws()
	e.writeLaws("## Laws\n\n## Tests\n- R2 | the name shows\n")
	if problem := checkLawsNow(e); !strings.Contains(problem, "law draft-keeps-row was deleted") {
		t.Fatalf("problem = %q, want the deleted law", problem)
	}
}

// TestProvedLawDeletedIsIssue checks that a proved law that leaves laws.md is an issue, even with its rules as test lines.
func TestProvedLawDeletedIsIssue(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExplore()
	e.writeLaws(oneLawText, "draft-keeps-row")
	e.snapshotLaws()
	if err := store.SaveProved(e.run, map[string]store.Proved{"draft-keeps-row": {Round: 1}}); err != nil {
		t.Fatal(err)
	}
	e.writeLaws("## Laws\n\n## Tests\n- R1 | the draft keeps its row\n- R2 | the name shows\n")
	if problem := checkLawsNow(e); !strings.Contains(problem, "law draft-keeps-row was proved and is now deleted") {
		t.Fatalf("problem = %q, want the proved law issue", problem)
	}
}

// TestRoundWithoutLawsRecordPasses checks that a round with no record of its earlier laws passes the laws check,
// and one notice says that the rules of a deleted law are not checked.
func TestRoundWithoutLawsRecordPasses(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExplore()
	e.writeLaws(lawsN(5), slugsN(5)...)
	if problem := checkLawsNow(e); problem != "" {
		t.Fatalf("problem = %q, want none for a round with no record", problem)
	}
	found := false
	for _, l := range e.logLines("notice") {
		if l.Text == "the rules of a deleted law are not checked: this round has no record of the laws before this run" {
			found = true
		}
	}
	if !found {
		t.Fatalf("the notice that the rules of a deleted law are not checked is missing")
	}
}

// TestLawsNodeStartWritesMissingRecordFromDisk checks that a laws node that starts with no record of the rules of
// its laws saves them from the files on disk. An unproved law that then leaves laws.md with no test line is an issue.
func TestLawsNodeStartWritesMissingRecordFromDisk(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExplore()
	e.writeLaws(oneLawText, "draft-keeps-row")
	if err := writeJSON(lawsBeforePath(e.run, e.latest().N), []string{"draft-keeps-row"}); err != nil {
		t.Fatal(err)
	}
	if err := ensureLawsRecord(e.run, e.latest().N); err != nil {
		t.Fatal(err)
	}
	e.writeLaws("## Laws\n\n## Tests\n- R2 | the name shows\n")
	if problem := checkLawsNow(e); !strings.Contains(problem, "law draft-keeps-row was deleted") {
		t.Fatalf("problem = %q, want the deleted law: the record from disk has its rules", problem)
	}
}

// startProofNow makes the proof of draft-keeps-row run, with the clock at the start of the try.
func startProofNow(t *testing.T, e *env) {
	t.Helper()
	proofToRunning(t, e)
	if e.node("proof-draft-keeps-row").Started == "" {
		t.Fatalf("the running proof has no start time")
	}
}

// TestProofSevenMinutesIsLeftAlone checks that a proof that ran 7 minutes is not cut.
func TestProofSevenMinutesIsLeftAlone(t *testing.T) {
	e := newEnv(t, "auto")
	startProofNow(t, e)
	e.clock = e.clock.Add(7 * time.Minute)
	e.tick()

	p := e.node("proof-draft-keeps-row")
	if p.Status != store.NodeRunning || p.Gap {
		t.Fatalf("proof status = %s, gap = %v, want running and no gap at 7 minutes", p.Status, p.Gap)
	}
	if contains(e.ag.closed, "proof-draft-keeps-row") {
		t.Fatalf("the proof agent was closed at 7 minutes: %v", e.ag.closed)
	}
}

// TestProofEightMinutesBecomesTimeLimitGap checks that a proof that ran 8 minutes is cut at once as a proof gap, with
// no failed line, no coordinator call, and the plan starting.
func TestProofEightMinutesBecomesTimeLimitGap(t *testing.T) {
	e := newEnv(t, "auto")
	startProofNow(t, e)
	e.clock = e.clock.Add(8 * time.Minute)
	e.tick()

	p := e.node("proof-draft-keeps-row")
	if p.Status != store.NodeDone || !p.Gap {
		t.Fatalf("proof status = %s, gap = %v, want done and a gap", p.Status, p.Gap)
	}
	if p.Summary != "proof gap: time limit, no result after 8 minutes" {
		t.Fatalf("proof summary = %q", p.Summary)
	}
	if got := e.logLines("failed"); len(got) != 0 {
		t.Fatalf("a time limit cut gets a failed line: %s", got[0].Text)
	}
	if n := len(e.co.inputs) + len(e.co.stopInputs); n != 0 {
		t.Fatalf("the coordinator was called %d times for a time limit", n)
	}
	if !contains(e.ag.closed, "proof-draft-keeps-row") {
		t.Fatalf("the proof agent was not closed: %v", e.ag.closed)
	}
	if e.node("plan").Status != store.NodeRunning {
		t.Fatalf("plan status = %s, want running: no other proof is open", e.node("plan").Status)
	}
}

// TestProofCompleteResultAtEightMinutesIsJudged checks that a proof whose result is complete at 8 minutes is judged,
// and is not cut as a time limit gap.
func TestProofCompleteResultAtEightMinutesIsJudged(t *testing.T) {
	e := newEnv(t, "auto")
	startProofNow(t, e)
	e.clock = e.clock.Add(8 * time.Minute)
	e.writeProof("draft-keeps-row", "VERDICT: COUNTEREXAMPLE\nMUTATION: n/a\n## Use case\nA draft with two rows.\nSTATUS: done\n")
	e.tick()

	p := e.node("proof-draft-keeps-row")
	if p.Gap || p.Status == store.NodeRunning {
		t.Fatalf("proof gap = %v, status = %s: a complete result must be judged, not cut", p.Gap, p.Status)
	}
	for _, l := range e.logLines("notice") {
		if strings.Contains(l.Text, "time limit") {
			t.Fatalf("a complete result got the time limit notice: %s", l.Text)
		}
	}
}
