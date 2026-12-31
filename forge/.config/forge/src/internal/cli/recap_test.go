package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"forge/internal/store"
)

// recVault is a vault remote that records the file writes, or fails each write with a fixed error. It lists no
// folders, or it fails the folder read with a fixed error.
type recVault struct {
	writes  [][3]string
	err     error
	execErr error
}

// WriteFile records the machine, the file, and the content, or returns the fixed error.
func (r *recVault) WriteFile(machine, file, content string) error {
	if r.err != nil {
		return r.err
	}
	r.writes = append(r.writes, [3]string{machine, file, content})
	return nil
}

// Exec returns no folders, or the fixed error of the folder read.
func (r *recVault) Exec(string, ...string) (string, error) { return "", r.execErr }

// recapSpec is a spec with a vault note.
const recapSpec = "# Pay once\n\n## Rules\nR1: one order has one charge.\n\n## Vault note\nFolder: __WORK__/payment\n- One charge per order, because a double tap made two.\n"

// recapVaultFile is a vault setting file that turns the vault on.
const recapVaultFile = `{"machine":"homelab","dir":"vault"}`

// recapRun starts a run in a new repo and returns the env and the run folder. The run has no SPEC.md yet.
func recapRun(t *testing.T) (Env, string) {
	t.Helper()
	e, _ := testEnv(t, newRepo(t), nil)
	return e, startNoDrive(t, e, "pay once")
}

// TestRecapWithTheVaultOff checks that forge recap prints the note file and says that it was not sent, when the
// forge home has no vault file.
func TestRecapWithTheVaultOff(t *testing.T) {
	e, dir := recapRun(t)
	writeFile(t, filepath.Join(dir, "SPEC.md"), recapSpec)
	code, out, errOut := runCmd(e, "recap", "--run", dir)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	for _, want := range []string{"---\ndate: ", "source: forge\n", "tags: []\n---\n", "- One charge per order, because a double tap made two.\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("the output lacks %q:\n%s", want, out)
		}
	}
	if !strings.HasSuffix(out, "\nnot sent: the vault is off: no vault.json in the forge home\n") {
		t.Errorf("the output does not end with the reason:\n%s", out)
	}
	if strings.Contains(out, "Folder:") {
		t.Errorf("the output has the folder line:\n%s", out)
	}
}

// TestRecapSendsTheNote checks that forge recap writes the note file to the vault machine, in the folder of the
// spec, and prints the same text and the path.
func TestRecapSendsTheNote(t *testing.T) {
	e, dir := recapRun(t)
	writeFile(t, filepath.Join(dir, "SPEC.md"), recapSpec)
	writeFile(t, filepath.Join(e.Home, "vault.json"), recapVaultFile)
	v := &recVault{}
	e.Vault = v
	code, out, errOut := runCmd(e, "recap", "--run", dir)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if len(v.writes) != 1 {
		t.Fatalf("writes = %d, want 1: %q", len(v.writes), v.writes)
	}
	w := v.writes[0]
	run := loadRunFile(t, dir)
	if w[0] != "homelab" || !strings.HasPrefix(w[1], "vault/__WORK__/payment/") || !strings.HasSuffix(w[1], "-"+run.ID+".md") {
		t.Errorf("write to %s:%s, want homelab and a file of run %s in vault/__WORK__/payment/", w[0], w[1], run.ID)
	}
	if want := w[2] + "\nsent: homelab:" + w[1] + "\n"; out != want {
		t.Errorf("output =\n%s\nwant\n%s", out, want)
	}
}

// TestRecapRefusals checks the cases where forge recap sends nothing and exits with an error.
func TestRecapRefusals(t *testing.T) {
	e, dir := recapRun(t)
	v := &recVault{}
	e.Vault = v
	writeFile(t, filepath.Join(e.Home, "vault.json"), recapVaultFile)

	code, _, errOut := runCmd(e, "recap", "--run", dir)
	if code != exitRefused || !strings.Contains(errOut, "no vault note: the run has no SPEC.md") {
		t.Errorf("no spec: exit %d, stderr %q", code, errOut)
	}

	writeFile(t, filepath.Join(dir, "SPEC.md"), "# Pay once\n\n## Rules\nR1: one order has one charge.\n\n## Vault note\nFolder: __WORK__/payment\n")
	code, _, errOut = runCmd(e, "recap", "--run", dir)
	if code != exitRefused || !strings.Contains(errOut, "no vault note: the spec has no text under ## Vault note") {
		t.Errorf("a section with the folder line only: exit %d, stderr %q", code, errOut)
	}

	writeFile(t, filepath.Join(dir, "SPEC.md"), recapSpec)
	if code, _, _ := runCmd(e, "recap", "--run", dir, "extra"); code != exitUsage {
		t.Errorf("extra text: exit %d, want %d", code, exitUsage)
	}

	agent, _ := testEnv(t, e.Cwd, map[string]string{"FORGE_NODE": "explore"})
	agent.Vault = v
	code, _, errOut = runCmd(agent, "recap", "--run", dir)
	if code != exitRefused || !strings.Contains(errOut, "for the user, not for an agent") {
		t.Errorf("an agent: exit %d, stderr %q", code, errOut)
	}

	v.err = errors.New("unknown machine")
	code, out, errOut := runCmd(e, "recap", "--run", dir)
	if code != exitRefused || !strings.Contains(errOut, "the vault note was not sent: unknown machine") {
		t.Errorf("failed write: exit %d, stderr %q", code, errOut)
	}
	if !strings.Contains(out, "- One charge per order, because a double tap made two.\n") {
		t.Errorf("failed write: the output lacks the note:\n%s", out)
	}
	if len(v.writes) != 0 {
		t.Errorf("writes = %q, want none in this test", v.writes)
	}
}

// recapOldSpec is a spec that was written before the section "Vault note" existed.
const recapOldSpec = "# Pay once\n\n## Rules\nR1: one order has one charge.\n\n## Decisions\nD1: one charge per order. (user)\n\n## Out of scope\nnone\n"

// recapAgentNote is a valid note of the note agent.
const recapAgentNote = "Folder: __WORK__/payment\n\n- One charge per order, because a double tap made two.\n"

// TestRecapWritesTheNoteOfAnOldSpec checks that forge recap, for a spec with no section "Vault note", lets the
// note agent write the note, adds the section to SPEC.md after the decisions, and sends the note. A second forge
// recap does not start the agent again.
func TestRecapWritesTheNoteOfAnOldSpec(t *testing.T) {
	e, dir := recapRun(t)
	specFile := filepath.Join(dir, "SPEC.md")
	writeFile(t, specFile, recapOldSpec)
	writeFile(t, filepath.Join(e.Home, "vault.json"), recapVaultFile)
	v := &recVault{}
	e.Vault = v
	calls := 0
	var seenSpec string
	e.NoteRunner = func(_ store.Run, spec string, _ []string) (string, error) {
		calls++
		seenSpec = spec
		return recapAgentNote, nil
	}
	code, out, errOut := runCmd(e, "recap", "--run", dir)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if calls != 1 || seenSpec != recapOldSpec {
		t.Errorf("the note agent ran %d times with the spec %q, want 1 time with the old spec", calls, seenSpec)
	}
	want := "# Pay once\n\n## Rules\nR1: one order has one charge.\n\n## Decisions\nD1: one charge per order. (user)\n\n## Vault note\n\nFolder: __WORK__/payment\n\n- One charge per order, because a double tap made two.\n\n## Out of scope\nnone\n"
	if got, err := os.ReadFile(specFile); err != nil || string(got) != want {
		t.Errorf("SPEC.md =\n%s\nwant\n%s", got, want)
	}
	if len(v.writes) != 1 || !strings.HasPrefix(v.writes[0][1], "vault/__WORK__/payment/") || !strings.Contains(v.writes[0][2], "- One charge per order, because a double tap made two.\n") {
		t.Fatalf("writes = %q, want one note in vault/__WORK__/payment/", v.writes)
	}
	if !strings.HasSuffix(out, "\nsent: homelab:"+v.writes[0][1]+"\n") {
		t.Errorf("the output does not end with the sent line:\n%s", out)
	}

	code, _, errOut = runCmd(e, "recap", "--run", dir)
	if code != 0 || calls != 1 {
		t.Errorf("second recap: exit %d, the note agent ran %d times, want exit 0 and 1 time: %s", code, calls, errOut)
	}
}

// TestRecapStartsNoNoteAgent checks the cases where forge recap must not start the note agent: a vault that is
// off, a vault whose folders cannot be read, and a spec whose section has the folder line only. SPEC.md stays as
// it was, and nothing is sent.
func TestRecapStartsNoNoteAgent(t *testing.T) {
	e, dir := recapRun(t)
	specFile := filepath.Join(dir, "SPEC.md")
	calls := 0
	e.NoteRunner = func(store.Run, string, []string) (string, error) {
		calls++
		return recapAgentNote, nil
	}

	writeFile(t, specFile, recapOldSpec)
	code, _, errOut := runCmd(e, "recap", "--run", dir)
	if code != exitRefused || !strings.Contains(errOut, "no vault note: the spec has no text under ## Vault note") {
		t.Errorf("vault off: exit %d, stderr %q", code, errOut)
	}

	writeFile(t, filepath.Join(e.Home, "vault.json"), recapVaultFile)
	v := &recVault{execErr: errors.New("unknown machine")}
	e.Vault = v
	code, _, errOut = runCmd(e, "recap", "--run", dir)
	if code != exitRefused || !strings.Contains(errOut, "the folders of the vault cannot be read: unknown machine") {
		t.Errorf("folders that cannot be read: exit %d, stderr %q", code, errOut)
	}
	if got, err := os.ReadFile(specFile); err != nil || string(got) != recapOldSpec {
		t.Errorf("SPEC.md changed with no note agent:\n%s", got)
	}

	v.execErr = nil
	folderOnly := recapOldSpec + "\n## Vault note\nFolder: __WORK__/payment\n"
	writeFile(t, specFile, folderOnly)
	code, _, errOut = runCmd(e, "recap", "--run", dir)
	if code != exitRefused || !strings.Contains(errOut, "no vault note: the spec has no text under ## Vault note") {
		t.Errorf("a section with the folder line only: exit %d, stderr %q", code, errOut)
	}
	if got, err := os.ReadFile(specFile); err != nil || string(got) != folderOnly {
		t.Errorf("SPEC.md with the folder line only changed:\n%s", got)
	}

	if calls != 0 {
		t.Errorf("the note agent ran %d times, want 0", calls)
	}
	if len(v.writes) != 0 {
		t.Errorf("writes = %q, want none", v.writes)
	}
}

// TestRecapRefusesABadNoteOfTheAgent checks that a note of the agent that is not valid changes nothing: forge
// recap is refused, SPEC.md stays as it was, and nothing is sent.
func TestRecapRefusesABadNoteOfTheAgent(t *testing.T) {
	e, dir := recapRun(t)
	specFile := filepath.Join(dir, "SPEC.md")
	writeFile(t, specFile, recapOldSpec)
	writeFile(t, filepath.Join(e.Home, "vault.json"), recapVaultFile)
	v := &recVault{}
	e.Vault = v
	e.NoteRunner = func(store.Run, string, []string) (string, error) {
		return "- One charge per order, with no folder line.\n", nil
	}
	code, _, errOut := runCmd(e, "recap", "--run", dir)
	if code != exitRefused || !strings.Contains(errOut, "the vault note of the agent is not valid") || !strings.Contains(errOut, "SPEC.md is not changed") {
		t.Errorf("exit %d, stderr %q, want a refusal that names the note of the agent", code, errOut)
	}
	if got, err := os.ReadFile(specFile); err != nil || string(got) != recapOldSpec {
		t.Errorf("SPEC.md changed:\n%s", got)
	}
	if len(v.writes) != 0 {
		t.Errorf("writes = %q, want none", v.writes)
	}
}

// TestRecapKeepsANoteWithNoDecision checks a note of the agent that has the folder line only: the section goes
// into SPEC.md, nothing is sent, and the next forge recap does not start the agent again.
func TestRecapKeepsANoteWithNoDecision(t *testing.T) {
	e, dir := recapRun(t)
	specFile := filepath.Join(dir, "SPEC.md")
	writeFile(t, specFile, recapOldSpec)
	writeFile(t, filepath.Join(e.Home, "vault.json"), recapVaultFile)
	v := &recVault{}
	e.Vault = v
	calls := 0
	e.NoteRunner = func(store.Run, string, []string) (string, error) {
		calls++
		return "Folder: __WORK__/payment\n", nil
	}
	for i := 1; i <= 2; i++ {
		code, _, errOut := runCmd(e, "recap", "--run", dir)
		if code != exitRefused || !strings.Contains(errOut, "no vault note: the spec has no text under ## Vault note") {
			t.Errorf("recap %d: exit %d, stderr %q", i, code, errOut)
		}
	}
	if calls != 1 {
		t.Errorf("the note agent ran %d times, want 1", calls)
	}
	got, err := os.ReadFile(specFile)
	if err != nil || !strings.Contains(string(got), "\n## Vault note\n\nFolder: __WORK__/payment\n\n## Out of scope\n") {
		t.Errorf("SPEC.md lacks the section with the folder line only:\n%s", got)
	}
	if len(v.writes) != 0 {
		t.Errorf("writes = %q, want none", v.writes)
	}
}

// TestRecapKeepsASpecThatChanged checks that forge recap does not write over a SPEC.md that changed while the
// agent wrote the note.
func TestRecapKeepsASpecThatChanged(t *testing.T) {
	e, dir := recapRun(t)
	specFile := filepath.Join(dir, "SPEC.md")
	writeFile(t, specFile, recapOldSpec)
	writeFile(t, filepath.Join(e.Home, "vault.json"), recapVaultFile)
	v := &recVault{}
	e.Vault = v
	changed := recapOldSpec + "\n## Follow-ups\n- 2026-12-30: a note of another round\n"
	e.NoteRunner = func(store.Run, string, []string) (string, error) {
		writeFile(t, specFile, changed)
		return recapAgentNote, nil
	}
	code, _, errOut := runCmd(e, "recap", "--run", dir)
	if code != exitRefused || !strings.Contains(errOut, "SPEC.md changed while the agent wrote the note") {
		t.Errorf("exit %d, stderr %q, want a refusal that names the changed spec", code, errOut)
	}
	if got, err := os.ReadFile(specFile); err != nil || string(got) != changed {
		t.Errorf("SPEC.md is not the changed text:\n%s", got)
	}
	if len(v.writes) != 0 {
		t.Errorf("writes = %q, want none", v.writes)
	}
}
