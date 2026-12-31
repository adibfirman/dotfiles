package drive

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"forge/internal/hc"
	"forge/internal/store"
)

// TestResumeAfterDecisionsRunsTheReview checks that a plain resume after a decisions stop runs the tests and the
// review of the other fixes, and does not run the same fix again.
func TestResumeAfterDecisionsRunsTheReview(t *testing.T) {
	e := newEnv(t, "auto")
	e.config("true")
	e.toReview()
	e.out("review", "SKILLS: technical, code-review\n## Risks\n- none\nVERDICT: fix\nCOMPARE: match\n## Must fix\n- x.txt: change it\nSTATUS: done\n")
	e.tick()
	writeTo(e.t, filepath.Join(e.run.Worktree, "x.txt"), "row fixed\n")
	e.out("fix-review", "## Changes\n- x.txt: fixed\n\n## Notes\n- Cannot fix: the laws must change: a model row.\n\nSUMMARY: partly\nSTATUS: done\n")
	e.tick()
	if r := e.latest(); r.Status != store.RoundStopped {
		t.Fatalf("round = %s, want stopped for decisions", r.Status)
	}
	run, err := store.LoadRun(e.run.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := Resume(run); err != nil {
		t.Fatalf("resume: %v", err)
	}
	e.tick()
	if last := e.ag.starts[len(e.ag.starts)-1]; last.Node != "review" {
		t.Fatalf("after resume, the last start = %s, want review", last.Node)
	}
}

// TestLimitScreenTooLongGetsReminder checks that a limit screen that stays longer than limitWait is handled as idle.
func TestLimitScreenTooLongGetsReminder(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExplore()
	e.ag.nodeState["explore"] = hc.Limited
	e.tick()
	e.clock = e.clock.Add(limitWait + time.Minute)
	e.tick()
	if len(e.ag.nudged) != 1 {
		t.Fatalf("reminders = %d, want 1 after the limit wait", len(e.ag.nudged))
	}
}

// TestDecisionsStopKeepsTheConformanceTestOfTheFix checks that a fix that edits a conformance test and stops the
// round for decisions keeps its edit in the run folder.
func TestDecisionsStopKeepsTheConformanceTestOfTheFix(t *testing.T) {
	e := newEnv(t, "auto")
	e.config("true")
	e.toCodeWithTable(conformPlan)
	e.codeDoneWithTest()
	e.out("review", "SKILLS: technical, code-review\n## Risks\n- none\nVERDICT: fix\nCOMPARE: match\n## Must fix\n- x.txt: change it\nSTATUS: done\n")
	e.tick()
	writeTo(e.t, e.conformTest(), conformTestText+"\n// fixed by the review fix\n")
	e.out("fix-review", "## Changes\n- the conformance test\n\n## Notes\n- Cannot fix: the laws must change: a model row.\n\nSUMMARY: partly\nSTATUS: done\n")
	e.tick()
	if r := e.latest(); r.Status != store.RoundStopped {
		t.Fatalf("round = %s (%s), want stopped for decisions", r.Status, r.StopReason)
	}
	data, err := os.ReadFile(e.conformCopy())
	if err != nil || !strings.Contains(string(data), "fixed by the review fix") {
		t.Fatalf("the run folder copy lacks the edit of the fix: %q, %v", data, err)
	}
}
