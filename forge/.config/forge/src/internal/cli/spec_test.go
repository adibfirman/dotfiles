package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"forge/internal/rules"
)

const validGeneratedSpec = `# Generated spec
## Goal
Add health check.
## Facts
- request
## Rules
R1: /health returns 200.
## Decisions
D1: return plain ok. (user)
## Out of scope
none
## Assumptions
none
## Follow-ups
`

func TestCmdSpecWritesValidSpecAndProtectsExistingFile(t *testing.T) {
	dir := t.TempDir()
	e, _ := testEnv(t, dir, nil)
	var seenReq string
	e.SpecRunner = func(cwd, reqPath, specPath, _ string) error {
		data, err := os.ReadFile(reqPath)
		if err != nil {
			return err
		}
		seenReq = string(data)
		return os.WriteFile(specPath, []byte(validGeneratedSpec), 0o644)
	}

	code, out, errOut := runCmd(e, "spec", "Add /health endpoint")
	if code != 0 {
		t.Fatalf("forge spec exit %d: %s", code, errOut)
	}
	wantOut := filepath.Join(dir, "SPEC.md")
	if strings.TrimSpace(out) != wantOut {
		t.Fatalf("stdout = %q, want %q", out, wantOut)
	}
	if seenReq != "Add /health endpoint" {
		t.Fatalf("runner saw request %q", seenReq)
	}
	got, err := os.ReadFile(wantOut)
	if err != nil || !strings.Contains(string(got), "R1: /health returns 200.") {
		t.Fatalf("written spec = %q, %v", got, err)
	}

	// Without --force, existing file is refused.
	code, _, errOut = runCmd(e, "spec", "Another request")
	if code != 1 || !strings.Contains(errOut, "already exists") {
		t.Fatalf("second spec without --force: exit %d, stderr %q", code, errOut)
	}

	// With --force and custom --out, overwrite succeeds.
	custom := filepath.Join(dir, "custom.md")
	writeFile(t, custom, "old")
	code, out, errOut = runCmd(e, "spec", "Another request", "--out", custom, "--force")
	if code != 0 || strings.TrimSpace(out) != custom {
		t.Fatalf("spec --force --out: exit %d, out %q, err %q", code, out, errOut)
	}
}

func TestCmdSpecRejectsInvalidGeneratedSpec(t *testing.T) {
	dir := t.TempDir()
	e, _ := testEnv(t, dir, nil)
	e.SpecRunner = func(_, _, specPath, _ string) error {
		return os.WriteFile(specPath, []byte("# No rules here\n"), 0o644)
	}
	code, _, errOut := runCmd(e, "spec", "Add feature")
	if code != 1 || !strings.Contains(errOut, "not valid") {
		t.Fatalf("invalid spec: exit %d, stderr %q", code, errOut)
	}
	if _, err := os.Stat(filepath.Join(dir, "SPEC.md")); !os.IsNotExist(err) {
		t.Fatalf("invalid spec should not write SPEC.md")
	}
}

func TestCmdSpecRefusedForAgent(t *testing.T) {
	e, _ := testEnv(t, t.TempDir(), map[string]string{"FORGE_NODE": "code-t1"})
	code, _, errOut := runCmd(e, "spec", "Add feature")
	if code != 1 || !strings.Contains(errOut, "for the user") {
		t.Fatalf("agent spec: exit %d, stderr %q", code, errOut)
	}
}

func TestSpecArgvSetsForgeNode(t *testing.T) {
	profile := rules.DefaultAgents().Agents[rules.DefaultAgentName]
	choice := rules.ModelChoice{Model: "sonnet"}

	withPath := specArgv("/usr/bin:/bin", profile, choice)
	if len(withPath) < 4 || withPath[0] != "env" || withPath[1] != "FORGE_NODE=spec" || withPath[2] != "PATH=/usr/bin:/bin" || withPath[3] != profile.Command {
		t.Fatalf("specArgv with path = %v", withPath)
	}

	withoutPath := specArgv("", profile, choice)
	if len(withoutPath) < 3 || withoutPath[0] != "env" || withoutPath[1] != "FORGE_NODE=spec" || withoutPath[2] != profile.Command {
		t.Fatalf("specArgv without path = %v", withoutPath)
	}
	if slices.Contains(withoutPath, "PATH=") {
		t.Fatalf("specArgv without path should omit empty PATH: %v", withoutPath)
	}
}
