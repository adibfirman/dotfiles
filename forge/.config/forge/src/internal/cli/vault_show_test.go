package cli

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

// failVault is a vault remote on a machine that does not answer.
type failVault struct{}

// WriteFile fails.
func (failVault) WriteFile(string, string, string) error {
	return errors.New("the machine does not answer")
}

// Exec fails.
func (failVault) Exec(string, ...string) (string, error) {
	return "", errors.New("the machine does not answer")
}

// TestSettingsShowsTheVault checks the vault line of forge settings: off with no vault file, and the machine and
// the folder with one.
func TestSettingsShowsTheVault(t *testing.T) {
	e := modelsEnv(t)
	_, out, errOut := runCmd(e, "settings")
	if !strings.Contains(out, "\nvault: off\n") {
		t.Errorf("settings with no vault file lacks the line `vault: off`:\n%s\n%s", out, errOut)
	}
	writeFile(t, filepath.Join(e.Home, "vault.json"), recapVaultFile)
	_, out, errOut = runCmd(e, "settings")
	if !strings.Contains(out, "\nvault: homelab:vault\n") {
		t.Errorf("settings with a vault file lacks the line `vault: homelab:vault`:\n%s\n%s", out, errOut)
	}
}

// TestDoctorShowsTheVault checks the vault line of forge doctor: off with no vault file, found when the machine
// answers, and the fault when it does not. The vault never counts as a missing tool.
func TestDoctorShowsTheVault(t *testing.T) {
	e, _ := testEnv(t, newRepo(t), nil)
	_, out, _ := runCmd(e, "doctor")
	if !strings.Contains(out, "vault   off      no vault.json in the forge home\n") {
		t.Errorf("doctor with no vault file lacks the off line:\n%s", out)
	}
	writeFile(t, filepath.Join(e.Home, "vault.json"), recapVaultFile)
	e.Vault = &recVault{}
	_, out, _ = runCmd(e, "doctor")
	if !strings.Contains(out, "vault   found    homelab:vault\n") {
		t.Errorf("doctor with a vault that answers lacks the found line:\n%s", out)
	}
	e.Vault = failVault{}
	_, out, errOut := runCmd(e, "doctor")
	if !strings.Contains(out, "vault   fault    the machine does not answer\n") {
		t.Errorf("doctor with a vault that does not answer lacks the fault line:\n%s", out)
	}
	if strings.Contains(errOut, "vault") {
		t.Errorf("the vault counts as a missing tool: %s", errOut)
	}
}

// countVault is a vault remote that answers: one folder for find, and a fixed text for the count of git.
type countVault struct{ count string }

// WriteFile does nothing.
func (countVault) WriteFile(string, string, string) error { return nil }

// Exec returns the fixed count for git, and one folder for every other program.
func (c countVault) Exec(_ string, argv ...string) (string, error) {
	if len(argv) > 0 && argv[0] == "git" {
		return c.count, nil
	}
	return "vault\nvault/__WORK__\n", nil
}

// TestDoctorShowsTheBackup checks the backup line of forge doctor: the count of the commits of the vault repo that
// are not pushed, and the fault when the count cannot be read. A vault that does not answer has no backup line,
// and the backup never counts as a missing tool.
func TestDoctorShowsTheBackup(t *testing.T) {
	e, _ := testEnv(t, newRepo(t), nil)
	writeFile(t, filepath.Join(e.Home, "vault.json"), recapVaultFile)
	e.Vault = countVault{count: "0\n"}
	_, out, _ := runCmd(e, "doctor")
	if !strings.Contains(out, "backup  found    commits not pushed: 0\n") {
		t.Errorf("doctor with every commit pushed lacks the found line:\n%s", out)
	}
	e.Vault = countVault{count: "3\n"}
	_, out, _ = runCmd(e, "doctor")
	if !strings.Contains(out, "backup  behind   commits not pushed: 3\n") {
		t.Errorf("doctor with 3 commits to push lacks the behind line:\n%s", out)
	}
	e.Vault = countVault{count: "fatal: bad revision\n"}
	_, out, errOut := runCmd(e, "doctor")
	if !strings.Contains(out, "backup  fault    the count of the commits that are not pushed cannot be read") {
		t.Errorf("doctor with a count that cannot be read lacks the fault line:\n%s", out)
	}
	if strings.Contains(errOut, "backup") {
		t.Errorf("the backup counts as a missing tool: %s", errOut)
	}
	e.Vault = failVault{}
	_, out, _ = runCmd(e, "doctor")
	if strings.Contains(out, "backup") {
		t.Errorf("doctor with a vault that does not answer has a backup line:\n%s", out)
	}
}
