package cli

import (
	"fmt"
	"io"
	"os"
	"time"

	"forge/internal/hc"
	"forge/internal/store"
	"forge/internal/vault"
)

// cmdRecap prints the vault note of a run, then sends it to the decision vault when the vault is on.
// The note is the section "Vault note" of SPEC.md, with the frontmatter that the program adds.
// A spec with no such section gets it first: see writeMissingNote. A section with no note is a refusal.
// A vault that is off prints the note and says that it was not sent.
func cmdRecap(e Env, args []string, out io.Writer) error {
	f, err := parseArgs(args, []string{"run"}, nil)
	if err != nil {
		return err
	}
	if len(f.pos) > 0 {
		return usagef("forge recap takes no text: forge recap [--run <dir>]")
	}
	run, old, err := e.findRun(f.get("run"))
	if err != nil {
		return err
	}
	if old {
		return refusef("an old run has no vault note: forge recap works on a run of the new format")
	}
	if err := e.writeMissingNote(run, out); err != nil {
		return err
	}
	res, sendErr := vault.Send(e.Home, e.vaultRemote(), run, time.Now())
	if res.Text == "" {
		if sendErr != nil {
			return refusef("%v", sendErr)
		}
		return refusef("no vault note: %s", res.Why)
	}
	fmt.Fprint(out, res.Text)
	switch {
	case sendErr != nil:
		return refusef("the vault note was not sent: %v", sendErr)
	case res.Sent:
		fmt.Fprintf(out, "\nsent: %s:%s\n", res.Machine, res.Path)
	default:
		fmt.Fprintf(out, "\nnot sent: %s\n", res.Why)
	}
	return nil
}

// writeMissingNote adds the section "Vault note" to the spec of a run that was written before that section
// existed. One agent with the spec role writes the note from a copy of the spec, and the program adds it to
// SPEC.md. It does nothing when the run has no spec, when the spec has the section, or when the vault is off:
// vault.Send then says why there is no note. It refuses before the agent starts when the folders of the vault
// cannot be read, because the agent picks the folder of the note from them.
func (e Env) writeMissingNote(run store.Run, out io.Writer) error {
	data, err := os.ReadFile(run.SpecPath())
	if err != nil {
		// vault.Send reports a spec that is missing or that cannot be read.
		return nil
	}
	spec := string(data)
	if vault.HasSection(spec) {
		return nil
	}
	folders, on, err := vault.Folders(e.Home, e.vaultRemote())
	if err != nil {
		return refusef("the spec has no vault note, and the folders of the vault cannot be read: %v. Nothing was written: run forge recap again later", err)
	}
	if !on {
		return nil
	}
	fmt.Fprintf(out, "the spec has no vault note: one agent writes it now. This can take up to %d minutes.\n\n", int(noteTimeout.Minutes()))
	runner := e.NoteRunner
	if runner == nil {
		runner = e.runNoteAgent
	}
	note, err := runner(run, spec, folders)
	if err != nil {
		return err
	}
	next, err := vault.AddSection(spec, note)
	if err != nil {
		return refusef("the vault note of the agent is not valid: %v. SPEC.md is not changed", err)
	}
	if now, err := os.ReadFile(run.SpecPath()); err != nil || string(now) != spec {
		return refusef("SPEC.md changed while the agent wrote the note. Nothing was written: run forge recap again")
	}
	if err := os.WriteFile(run.SpecPath(), []byte(next), 0o644); err != nil {
		return fmt.Errorf("write the spec: %w", err)
	}
	return nil
}

// vaultRemote returns the remote that writes the vault note: Env.Vault, or the real hc binary when it is nil.
func (e Env) vaultRemote() vault.Remote {
	if e.Vault != nil {
		return e.Vault
	}
	return hc.NewRemote(nil)
}

// vaultSetting returns the vault setting of a forge home as one text: `<machine>:<dir>`, `off` when the home has
// no vault file, or the fault of the file.
func vaultSetting(home string) string {
	cfg, on, err := vault.ReadConfig(home)
	switch {
	case err != nil:
		return "not valid: " + err.Error()
	case !on:
		return "off"
	}
	return cfg.Machine + ":" + cfg.Dir
}
