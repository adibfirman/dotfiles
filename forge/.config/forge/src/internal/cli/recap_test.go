package cli

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

// recVault is a vault remote that records the file writes, or fails each write with a fixed error.
type recVault struct {
	writes [][3]string
	err    error
}

// WriteFile records the machine, the file, and the content, or returns the fixed error.
func (r *recVault) WriteFile(machine, file, content string) error {
	if r.err != nil {
		return r.err
	}
	r.writes = append(r.writes, [3]string{machine, file, content})
	return nil
}

// Exec does nothing: forge recap lists no folders.
func (r *recVault) Exec(string, ...string) (string, error) { return "", nil }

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

	writeFile(t, filepath.Join(dir, "SPEC.md"), "# Pay once\n\n## Rules\nR1: one order has one charge.\n")
	code, _, errOut = runCmd(e, "recap", "--run", dir)
	if code != exitRefused || !strings.Contains(errOut, "no vault note: the spec has no text under ## Vault note") {
		t.Errorf("no section: exit %d, stderr %q", code, errOut)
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
