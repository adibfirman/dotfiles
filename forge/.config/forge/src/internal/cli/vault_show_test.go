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
