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
