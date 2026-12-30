package cli

import (
	"fmt"
	"io"
	"time"

	"forge/internal/hc"
	"forge/internal/vault"
)

// cmdRecap prints the vault note of a run, then sends it to the decision vault when the vault is on.
// The note is the section "Vault note" of SPEC.md, with the frontmatter that the program adds.
// A run with no note is a refusal. A vault that is off prints the note and says that it was not sent.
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
