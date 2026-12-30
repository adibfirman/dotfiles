package tasks

import (
	"strings"
	"testing"
)

// TestQuestionsOldNotesBlock checks that the questions task tells how to read the old notes only when the vault
// has notes.
func TestQuestionsOldNotesBlock(t *testing.T) {
	base := QuestionsInput{
		Mode: "auto", RequestPath: "/run/request.md", Worktree: "/ws/wt/app",
		QuestionsPath: "/run/explore/questions-r1.md", OutputPath: "/run/out.md",
	}
	if got := Questions(base); strings.Contains(got, "Old decisions") {
		t.Errorf("the task names the old notes with the vault off:\n%s", got)
	}
	in := base
	in.OldNotes = &OldNotes{Machine: "homelab", Dir: "vault", Notes: []string{"__WORK__/payment/2026-12-29-pay-once.md"}}
	got := Questions(in)
	assertContains(t, got, []string{
		"Read one note with: hc file read --on homelab vault/<note>\n",
		"Notes that exist:\n- __WORK__/payment/2026-12-29-pay-once.md\n",
	})
	if !strings.HasSuffix(got, endRule+"\n") {
		t.Errorf("the end rule is not the last line:\n%s", got)
	}
}
