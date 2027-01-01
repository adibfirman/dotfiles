package drive

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"forge/internal/store"
)

// recRemote is a vault remote that records the file writes, and answers the folder list with a fixed text.
type recRemote struct {
	writes  [][3]string
	folders string
	err     error
	// down makes the files for the agents fail. lessons is the lessons file of workspace, when it is not empty.
	down               bool
	workspace, lessons string
}

// WriteFile records the machine, the file, and the content, or returns the fixed error.
func (r *recRemote) WriteFile(machine, file, content string) error {
	if r.err != nil {
		return r.err
	}
	r.writes = append(r.writes, [3]string{machine, file, content})
	return nil
}

// Exec returns the fixed folder list, or the fixed error. The files for the agents have their own answer.
func (r *recRemote) Exec(_ string, argv ...string) (string, error) {
	if len(argv) < 2 || !strings.HasPrefix(argv[1], "vault/agents") {
		return r.folders, r.err
	}
	switch {
	case r.down:
		return "", errors.New("no answer after 30s")
	case argv[0] == "cat":
		return r.lessons, nil
	case r.lessons != "":
		return "vault/agents/skills/upstream.json\nvault/agents/lessons/" + r.workspace + ".md\n", nil
	}
	return "vault/agents/skills/upstream.json\n", nil
}

// vaultSection is a vault note for the end of specText.
const vaultSection = "\n## Vault note\nFolder: __WORK__/drafts\n- Keep the row of a draft, because the user loses work without it.\n"

// vaultOn gives the env a recording remote, and puts the vault file in its forge home when withFile is true.
func vaultOn(e *env, withFile bool) *recRemote {
	rec := &recRemote{folders: "vault\nvault/__WORK__\nvault/__WORK__/drafts\n"}
	if withFile {
		writeTo(e.t, filepath.Join(e.d.Home, "vault.json"), `{"machine":"homelab","dir":"vault"}`)
	}
	e.d.Vault = rec
	return rec
}

// finishWithSpec runs round 1 with no law to its end, with the given spec text. It returns the task text of the
// explore node.
func finishWithSpec(e *env, spec string) string {
	e.t.Helper()
	e.toExplore()
	task := e.lastStart("explore").Task
	e.writeSpec(spec)
	e.out("explore", "SUMMARY: spec written\nSTATUS: done\n")
	e.tick()
	e.writeLaws(noLawsText)
	e.out("laws", "SUMMARY: laws written\nSTATUS: done\n")
	e.tick()
	writeTo(e.t, e.run.PlanPath(e.latest().N), planText)
	e.out("plan", "SUMMARY: plan written\nSTATUS: done\n")
	e.tick()
	e.writeCode()
	e.out("code-t1", "SUMMARY: code written\nSTATUS: done\n")
	e.tick()
	e.out("review", "SKILLS: technical, code-review\n## Risks\n- none\nSUMMARY: review passed\nVERDICT: pass\nCOMPARE: match\nSTATUS: done\n")
	e.tick()
	e.commitAll()
	e.out("commit-app", "SUMMARY: committed\nSTATUS: done\n")
	e.tick()
	if got := e.latest().Status; got != store.RoundDone {
		e.t.Fatalf("round = %s, want done", got)
	}
	return task
}

// vaultLines returns the text of the log lines of kind "vault" of the newest round.
func vaultLines(e *env) []string {
	var out []string
	for _, l := range e.logLines("vault") {
		out = append(out, l.Text)
	}
	return out
}

// TestRoundEndSendsTheVaultNote checks that a round that is done writes the note of the spec to the vault, with
// the path from the folder line, the start day, and the run id. It also checks the folder list in the explore task.
func TestRoundEndSendsTheVaultNote(t *testing.T) {
	e := newEnv(t, "auto")
	rec := vaultOn(e, true)
	task := finishWithSpec(e, specText+vaultSection)
	if !strings.Contains(task, "Folders that exist in the vault:\n- __WORK__/drafts\n") {
		t.Errorf("the explore task does not list the vault folders:\n%s", task)
	}
	date := "2026-11-23"
	if len(e.run.Created) >= 10 {
		date = e.run.Created[:10]
	}
	file := "vault/__WORK__/drafts/" + date + "-test-1.md"
	if len(rec.writes) != 1 {
		t.Fatalf("writes = %d, want 1: %q", len(rec.writes), rec.writes)
	}
	w := rec.writes[0]
	if w[0] != "homelab" || w[1] != file {
		t.Errorf("write to %s:%s, want homelab:%s", w[0], w[1], file)
	}
	for _, want := range []string{"source: forge\n", "ticket: TEST-1\n", "# Test run\n", "- Keep the row of a draft, because the user loses work without it.\n"} {
		if !strings.Contains(w[2], want) {
			t.Errorf("the note file lacks %q:\n%s", want, w[2])
		}
	}
	if strings.Contains(w[2], "Folder:") {
		t.Errorf("the note file has the folder line:\n%s", w[2])
	}
	if lines := vaultLines(e); len(lines) != 1 || lines[0] != "the vault note is sent: homelab:"+file {
		t.Errorf("vault log lines = %q", lines)
	}
}

// TestRoundEndWithAFailedVaultWrite checks that a vault machine that does not answer does not fail the round:
// the round is done, and the log has the reason.
func TestRoundEndWithAFailedVaultWrite(t *testing.T) {
	e := newEnv(t, "auto")
	rec := vaultOn(e, true)
	rec.err = errors.New("no answer after 30s")
	task := finishWithSpec(e, specText+vaultSection)
	if !strings.Contains(task, "The program could not read the folders of the vault.") {
		t.Errorf("the explore task does not say that the folders are unknown:\n%s", task)
	}
	lines := vaultLines(e)
	if len(lines) != 1 || lines[0] != "the vault note was not sent: no answer after 30s" {
		t.Errorf("vault log lines = %q", lines)
	}
}

// TestRoundEndWithTheVaultOff checks that a forge home with no vault file sends nothing, asks for no note, and
// says so in the log.
func TestRoundEndWithTheVaultOff(t *testing.T) {
	e := newEnv(t, "auto")
	rec := vaultOn(e, false)
	task := finishWithSpec(e, specText+vaultSection)
	if strings.Contains(task, "Vault note") {
		t.Errorf("the explore task asks for a vault note with the vault off:\n%s", task)
	}
	if len(rec.writes) != 0 {
		t.Errorf("writes = %q, want none", rec.writes)
	}
	lines := vaultLines(e)
	if len(lines) != 1 || lines[0] != "the vault note was not sent: the vault is off: no vault.json in the forge home" {
		t.Errorf("vault log lines = %q", lines)
	}
}

// TestRoundEndWithNoVaultRemote checks that a driver with no vault remote writes no vault line in the log.
func TestRoundEndWithNoVaultRemote(t *testing.T) {
	e := newEnv(t, "auto")
	e.finishSimple()
	if got := e.latest().Status; got != store.RoundDone {
		t.Fatalf("round = %s, want done", got)
	}
	if lines := vaultLines(e); len(lines) != 0 {
		t.Errorf("vault log lines = %q, want none", lines)
	}
}
