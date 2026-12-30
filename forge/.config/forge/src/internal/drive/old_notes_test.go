package drive

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// TestVaultOldNotes checks the block of the old notes: nil with the vault off, the machine, the folder, and the
// notes with the vault on, and the mark for notes that cannot be read.
func TestVaultOldNotes(t *testing.T) {
	e := newEnv(t, "auto")
	vaultOn(e, false)
	if got := vaultOldNotes(e.d); got != nil {
		t.Errorf("the vault off: block = %+v, want nil", got)
	}
	rec := vaultOn(e, true)
	rec.folders = "vault/__WORK__/drafts/2026-12-01-keep-rows.md\nvault/notes/idea.md\n"
	got := vaultOldNotes(e.d)
	if got == nil || got.Machine != "homelab" || got.Dir != "vault" || got.Unknown ||
		!slices.Equal(got.Notes, []string{"__WORK__/drafts/2026-12-01-keep-rows.md"}) {
		t.Errorf("the vault on: block = %+v", got)
	}
	rec.err = errors.New("no answer")
	got = vaultOldNotes(e.d)
	if got == nil || !got.Unknown || got.Machine != "homelab" || len(got.Notes) != 0 {
		t.Errorf("a machine that does not answer: block = %+v, want the unknown mark", got)
	}
}

// TestTheTasksListTheOldNotes checks that the questions task and the explore task list the old notes of the vault
// when the vault is on.
func TestTheTasksListTheOldNotes(t *testing.T) {
	e := newEnv(t, "auto")
	rec := vaultOn(e, true)
	rec.folders = "vault/__WORK__/drafts/2026-12-01-keep-rows.md\n"
	e.toExplore()
	for _, node := range []string{"questions", "explore"} {
		task := e.lastStart(node).Task
		if !strings.Contains(task, "Notes that exist:\n- __WORK__/drafts/2026-12-01-keep-rows.md\n") {
			t.Errorf("the %s task does not list the old notes:\n%s", node, task)
		}
	}
}
