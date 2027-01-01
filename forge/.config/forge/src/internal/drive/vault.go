package drive

import (
	"fmt"
	"path/filepath"
	"time"

	"forge/internal/store"
	"forge/internal/tasks"
	"forge/internal/vault"
)

const (
	// vaultStop is the start of the stop reason of a round whose vault does not answer.
	vaultStop = "the homelab is down"
	// vaultTries is how often checkVault asks the vault before the round stops.
	vaultTries = 2
	// vaultPause is the wait between two of these tries.
	vaultPause = 5 * time.Second
)

// checkVault checks that the vault answers, because the agents read their skills there. It does so one time for each
// round, and again after each start of the driver. It keeps the lessons of the workspace for the tasks of the
// round. It returns why the round cannot go on, or "". With the vault off, and with a vault file that has a
// fault, it checks nothing.
func checkVault(run store.Run, d *Deps, n int) string {
	if d.Vault == nil || d.checked == n {
		return ""
	}
	if _, on, err := vault.ReadConfig(d.Home); err != nil || !on {
		return ""
	}
	var last error
	for try := 1; try <= vaultTries; try++ {
		if try > 1 {
			d.sleep(vaultPause)
		}
		lessons, err := vault.Lessons(d.Home, d.Vault, filepath.Base(run.Main))
		if err == nil {
			d.checked, d.lessons = n, lessons
			return ""
		}
		last = err
	}
	return fmt.Sprintf("%s, and the agents read their skills there: %v. Run forge resume when it answers again", vaultStop, last)
}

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
