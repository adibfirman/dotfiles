package tasks

import (
	"strings"
	"testing"
)

func TestSpecTaskAndTitle(t *testing.T) {
	t.Parallel()
	if got := Title("spec", "", "", "", "", ""); got != "Write the spec" {
		t.Fatalf("Title(spec) = %q, want %q", got, "Write the spec")
	}
	got := Spec(SpecInput{
		RequestPath:   "/tmp/req.md",
		SpecPath:      "/tmp/SPEC.md",
		OutputPath:    "/tmp/out/spec.md",
		Worktree:      "/tmp/wt",
		RefsIndexPath: "/tmp/refs/index.md",
		Followup:      &FollowupText{Text: "tighten rule R1"},
	})
	for _, want := range []string{
		"Request file: /tmp/req.md",
		"References index: /tmp/refs/index.md",
		"Spec to write: /tmp/SPEC.md",
		"Your output file: /tmp/out/spec.md",
		"tighten rule R1",
		"Skip questions rounds",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("Spec() missing %q:\n%s", want, got)
		}
	}
}

// TestSpecVaultBlock checks that the spec task asks for the vault note only when the vault is on.
func TestSpecVaultBlock(t *testing.T) {
	in := SpecInput{RequestPath: "/tmp/req.md", SpecPath: "/tmp/SPEC.md", OutputPath: "/tmp/out/spec.md"}
	if got := Spec(in); strings.Contains(got, "Vault note") {
		t.Errorf("the task names the vault note with the vault off:\n%s", got)
	}
	in.Vault = &VaultRef{Folders: []string{"__WORK__/payment"}}
	got := Spec(in)
	for _, want := range []string{"Vault note: write the section `## Vault note` in the spec.", "Folders that exist in the vault:\n- __WORK__/payment\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("Spec() missing %q:\n%s", want, got)
		}
	}
	if !strings.HasSuffix(got, endRule+"\n") {
		t.Errorf("the end rule is not the last line:\n%s", got)
	}
}
