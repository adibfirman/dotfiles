package rules

import (
	"path/filepath"
	"slices"
	"testing"
)

// TestModelsCoversFactRoles checks that the questions and fact roles get a model from models.md.
func TestModelsCoversFactRoles(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	writeFile(t, filepath.Join(home, "models.md"), "- default: sonnet\n- questions: opus\n- fact: sonnet\n")
	got, err := Models(home, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if got["questions"] != "opus" {
		t.Errorf("questions model = %q, want opus", got["questions"])
	}
	if got["fact"] != "sonnet" {
		t.Errorf("fact model = %q, want sonnet", got["fact"])
	}
}

// TestMCPRoleFactRoles checks that the MCP servers load for the questions, fact, and explore roles.
func TestMCPRoleFactRoles(t *testing.T) {
	t.Parallel()
	for _, role := range []string{"questions", "fact", "explore"} {
		if !MCPRole(role) {
			t.Errorf("MCPRole(%q) = false, want true", role)
		}
	}
	if MCPRole("commit") {
		t.Errorf("MCPRole(commit) = true, want false")
	}
}

// TestToolDeniesFactRolesHaveNoSubagent checks that the questions, fact, and explore roles
// get the same denies as the other roles: no Agent and no Task.
func TestToolDeniesFactRolesHaveNoSubagent(t *testing.T) {
	t.Parallel()
	for _, role := range []string{"questions", "fact", "explore", "code", "commit"} {
		got := ToolDenies(role)
		for _, tool := range []string{"Agent", "Task", "AskUserQuestion"} {
			if !slices.Contains(got, tool) {
				t.Errorf("ToolDenies(%q) = %v, want %s denied", role, got, tool)
			}
		}
	}
	if slices.Contains(ToolDenies("plan"), "Agent") {
		t.Errorf("ToolDenies(plan) denies Agent; the plan role keeps it")
	}
}
