package tasks

import (
	"fmt"
	"strings"
)

// SpecInput holds what the direct spec-writer task needs, for both `--explore skip` and standalone `forge spec`.
type SpecInput struct {
	RequestPath   string
	SpecPath      string
	OutputPath    string
	Worktree      string
	Repos         []RepoRef
	RefsIndexPath string
	OldSpecPath   string
	Followup      *FollowupText
	AfterClosed   int
	Workspace     bool
	Root          string
	RepoFolders   []string

	// Vault asks for the section "Vault note" of the spec. It is nil when the vault is off.
	Vault *VaultRef
}

// Spec writes the task text for the spec role: produce SPEC.md directly without questions or fact rounds.
func Spec(in SpecInput) string {
	var b strings.Builder
	b.WriteString("# Task: write the spec directly\n\n")
	b.WriteString("Write `SPEC.md` directly from the request and references. Skip questions rounds, fact agents, and brainstorming interviews.\n")
	b.WriteString("You may read a repository file only when its path is explicitly named in the request or references. Never edit repository files.\n\n")
	fmt.Fprintf(&b, "Request file: %s\n", in.RequestPath)
	if in.RefsIndexPath != "" {
		fmt.Fprintf(&b, "References index: %s\n", in.RefsIndexPath)
	}
	if in.Worktree != "" {
		fmt.Fprintf(&b, "Working folder: %s\n", in.Worktree)
	}
	fmt.Fprintf(&b, "Spec to write: %s\n", in.SpecPath)
	fmt.Fprintf(&b, "Your output file: %s\n", in.OutputPath)
	if len(in.Repos) > 0 {
		b.WriteString("\nRepos of this run:\n")
		repoLines(&b, in.Repos)
	}
	if in.Workspace {
		workspaceBlock(&b, in.Root, in.RepoFolders)
	}
	if in.OldSpecPath != "" {
		fmt.Fprintf(&b, "\nEarlier spec from an old run, input only: %s\n", in.OldSpecPath)
	}
	if in.Followup != nil {
		writeFollowup(&b, in.Followup)
		b.WriteString("The program already added this note under `## Follow-ups` in the spec. Read the notes there first and keep every earlier `(user)` decision unchanged.\n")
	}
	writeAfterClosed(&b, in.AfterClosed)
	writeVault(&b, in.Vault)
	b.WriteString("\n" + endRule + "\n")
	return b.String()
}
