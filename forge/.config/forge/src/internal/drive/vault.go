package drive

import (
	"forge/internal/store"
	"forge/internal/tasks"
	"forge/internal/vault"
)

// sendVaultNote sends the vault note of the run when round n is done. A note that is not sent never fails the
// round: the result is one line of kind "vault" in the log. Only a fault of the log itself comes back. With no
// vault remote it does nothing.
func sendVaultNote(run *store.Run, d *Deps, n int) error {
	if d.Vault == nil {
		return nil
	}
	res, err := vault.Send(d.Home, d.Vault, *run, d.now())
	text := "the vault note was not sent: " + res.Why
	switch {
	case err != nil:
		text = "the vault note was not sent: " + err.Error()
	case res.Sent:
		text = "the vault note is sent: " + res.Machine + ":" + res.Path
	}
	return logLine(run, d, n, "", "vault", text)
}

// vaultRef returns the vault block of a spec task: the folders of the vault. It is nil when the vault is off.
// When the folders cannot be read, the block says so, and the agent still writes the note.
func vaultRef(d *Deps) *tasks.VaultRef {
	if d.Vault == nil {
		return nil
	}
	folders, on, err := vault.Folders(d.Home, d.Vault)
	switch {
	case err != nil:
		return &tasks.VaultRef{Unknown: true}
	case !on:
		return nil
	}
	return &tasks.VaultRef{Folders: folders}
}

// vaultOldNotes returns the block of a task that reads the old notes of the vault: the machine, the folder, and
// the notes. It is nil when the vault is off. When the notes cannot be read, the block says so, and the agent
// goes on without them.
func vaultOldNotes(d *Deps) *tasks.OldNotes {
	if d.Vault == nil {
		return nil
	}
	cfg, on, err := vault.ReadConfig(d.Home)
	if err != nil || !on {
		return nil
	}
	notes, _, err := vault.Notes(d.Home, d.Vault)
	if err != nil {
		return &tasks.OldNotes{Machine: cfg.Machine, Dir: cfg.Dir, Unknown: true}
	}
	return &tasks.OldNotes{Machine: cfg.Machine, Dir: cfg.Dir, Notes: notes}
}
