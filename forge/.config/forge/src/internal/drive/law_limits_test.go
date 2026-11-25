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
		fmt.Fprintf(&b, "- law-%d | Law number %d | R1\n", i, i)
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

// TestNewLawsFileWithThreeLawsPasses checks that a run with no laws before may write 3 laws.
func TestNewLawsFileWithThreeLawsPasses(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExplore()
	e.snapshotLaws()
	e.writeLaws(lawsN(3), slugsN(3)...)
	if problem := checkLawsNow(e); problem != "" {
		t.Fatalf("problem = %q, want none", problem)
	}
}

// TestNewLawsFileWithFourLawsFails checks that a run with no laws before may not write 4 laws.
func TestNewLawsFileWithFourLawsFails(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExplore()
	e.snapshotLaws()
	e.writeLaws(lawsN(4), slugsN(4)...)
	if problem := checkLawsNow(e); !strings.Contains(problem, "the spec has 4 laws, the limit is 3") {
		t.Fatalf("problem = %q, want the 3 law limit", problem)
	}
}

// TestOldRunKeepsFiveLawsButAddsNoSixth checks that a run with 5 laws before keeps them, and may not add a sixth.
func TestOldRunKeepsFiveLawsButAddsNoSixth(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExplore()
	e.writeLaws(lawsN(5), slugsN(5)...)
	e.snapshotLaws()
	if problem := checkLawsNow(e); problem != "" {
		t.Fatalf("five kept laws: problem = %q, want none", problem)
	}
	e.writeLaws(lawsN(6), slugsN(6)...)
	if problem := checkLawsNow(e); !strings.Contains(problem, "the spec has 6 laws, the limit is 5") {
		t.Fatalf("six laws: problem = %q, want the limit of 5", problem)
	}
}

// TestModelWithThirteenEventsFails checks the limit of 12 events, and that 12 events pass.
func TestModelWithThirteenEventsFails(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExplore()
	e.writeLaws(lawsN(1), "law-1")
	e.snapshotLaws()
	e.setModel(modelText(13, 20))
	if problem := checkLawsNow(e); !strings.Contains(problem, "the model is too big: 13 events (limit 12)") {
		t.Fatalf("13 events: problem = %q", problem)
	}
	e.setModel(modelText(12, 20))
	if problem := checkLawsNow(e); problem != "" {
		t.Fatalf("12 events: problem = %q, want none", problem)
	}
}

// TestModelWith251LinesFails checks the limit of 250 lines, and that 250 lines pass.
func TestModelWith251LinesFails(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExplore()
	e.writeLaws(lawsN(1), "law-1")
	e.snapshotLaws()
	e.setModel(modelText(1, 251))
	if problem := checkLawsNow(e); !strings.Contains(problem, "251 lines (limit 250)") {
		t.Fatalf("251 lines: problem = %q", problem)
	}
	e.setModel(modelText(1, 250))
	if problem := checkLawsNow(e); problem != "" {
		t.Fatalf("250 lines: problem = %q, want none", problem)
	}
}

// TestOldModelOf300LinesStaysAt300 checks that a model of 300 lines before the try may stay at 300 and may not grow.
func TestOldModelOf300LinesStaysAt300(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExplore()
	e.writeLaws(lawsN(1), "law-1")
	e.setModel(modelText(2, 300))
	e.snapshotLaws()
	if problem := checkLawsNow(e); problem != "" {
		t.Fatalf("300 lines kept: problem = %q, want none", problem)
	}
	e.setModel(modelText(2, 320))
	if problem := checkLawsNow(e); !strings.Contains(problem, "320 lines (limit 300)") {
		t.Fatalf("320 lines: problem = %q, want the limit of 300", problem)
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

// TestRoundWithoutLimitsRecordPasses checks that a round with no record of its earlier laws is not checked against
// any limit: 5 laws and a 300-line model pass, and one notice says so.
func TestRoundWithoutLimitsRecordPasses(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExplore()
	e.writeLaws(lawsN(5), slugsN(5)...)
	e.setModel(modelText(2, 300))
	if problem := checkLawsNow(e); problem != "" {
		t.Fatalf("problem = %q, want none for a round with no record", problem)
	}
	found := false
	for _, l := range e.logLines("notice") {
		if l.Text == "the law limits are not checked: this round has no record of the laws before this run" {
			found = true
		}
	}
	if !found {
		t.Fatalf("the notice that the limits are not checked is missing")
	}
}

// TestLawsNodeStartWritesMissingRecordFromDisk checks that a laws node that starts with no record of its limits
// saves them from the files on disk. Its try is then checked against the laws and the model that were there.
func TestLawsNodeStartWritesMissingRecordFromDisk(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExplore()
	e.writeLaws(lawsN(5), slugsN(5)...)
	e.setModel(modelText(2, 300))
	if err := ensureLawsLimitsBefore(e.run, e.latest().N); err != nil {
		t.Fatal(err)
	}
	if problem := checkLawsNow(e); problem != "" {
		t.Fatalf("five laws and a 300-line model: problem = %q, want none", problem)
	}
	e.setModel(modelText(2, 320))
	if problem := checkLawsNow(e); !strings.Contains(problem, "320 lines (limit 300)") {
		t.Fatalf("320 lines: problem = %q, want the limit of 300", problem)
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
