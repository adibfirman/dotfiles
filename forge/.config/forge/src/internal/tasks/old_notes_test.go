package tasks

import (
	"strings"
	"testing"
)

// TestExploreOldNotesBlock checks that the explore task tells how to read the old notes only when the vault has
// notes, and that it says so when the notes cannot be read.
func TestExploreOldNotesBlock(t *testing.T) {
	base := ExploreInput{
		Mode: "auto", RequestPath: "/run/request.md", SpecPath: "/run/SPEC.md",
		OutputPath: "/run/out.md", Worktree: "/ws/wt/app",
	}
	if got := Explore(base); strings.Contains(got, "Old decisions") {
		t.Errorf("the task names the old notes with the vault off:\n%s", got)
	}
	tests := []struct {
		name   string
		notes  OldNotes
		want   []string
		unwant string
	}{
		{
			"notes",
			OldNotes{Machine: "homelab", Dir: "vault", Notes: []string{"__WORK__/auth/2026-12-01-login.md", "__WORK__/payment/2026-12-29-pay-once.md"}},
			[]string{
				"Old decisions: the decision vault of the user has notes of earlier work.",
				"Read one note with: hc file read --on homelab vault/<note>\n",
				"Notes that exist:\n- __WORK__/auth/2026-12-01-login.md\n- __WORK__/payment/2026-12-29-pay-once.md\n",
			},
			"could not read",
		},
		{"no note yet", OldNotes{Machine: "homelab", Dir: "vault"}, nil, "Old decisions"},
		{
			"notes not read",
			OldNotes{Machine: "homelab", Dir: "vault", Unknown: true},
			[]string{"Old decisions: the program could not read the notes of the decision vault. Go on without them, and say so under `## Assumptions`."},
			"Notes that exist",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := base
			in.OldNotes = &tt.notes
			got := Explore(in)
			assertContains(t, got, tt.want)
			if strings.Contains(got, tt.unwant) {
				t.Errorf("the task has %q:\n%s", tt.unwant, got)
			}
			if !strings.HasSuffix(got, endRule+"\n") {
				t.Errorf("the end rule is not the last line:\n%s", got)
			}
		})
	}
}
