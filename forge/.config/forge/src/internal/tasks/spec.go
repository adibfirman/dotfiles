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
	// FactProblems lists the facts of the spec whose sources the program cannot read or find.
	FactProblems []string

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
	writeFactRepairs(&b, in.FactProblems)
	writeVault(&b, in.Vault)
	b.WriteString("\n" + endRule + "\n")
	return b.String()
}

// writeFactRepairs writes the part of an explore or a spec task that names the facts to repair. A spec from before
// the sources had a fixed form has such facts.
func writeFactRepairs(b *strings.Builder, problems []string) {
	if len(problems) == 0 {
		return
	}
	b.WriteString("\n## Facts to repair\n")
	b.WriteString("The program cannot read or find the sources of these facts of the spec. For each one, keep the id and write the line again with a source in the right form. Remove a fact that no rule and no decision needs. The program refuses the spec while one is left.\n")
	bullets(b, problems)
}

// VaultNoteInput holds what the task "vault note only" needs. The spec role then writes the vault note of a spec
// that was made before the section "Vault note" existed, and nothing more.
type VaultNoteInput struct {
	// SpecPath is the spec to read. It is a copy of the spec of the run: the agent never writes the real one.
	SpecPath string
	// NotePath is the file where the agent writes the lines of the note.
	NotePath string
	// OutputPath is the output file of the agent.
	OutputPath string
	// Folders lists the folders that exist in the vault, for example __WORK__/payment.
	Folders []string
}

// VaultNoteOnly writes the task text for the spec role: write the vault note of a spec that has none, in a file
// of its own. The program adds the note to the spec.
func VaultNoteOnly(in VaultNoteInput) string {
	var b strings.Builder
	b.WriteString("# Task: write the vault note of a spec\n\n")
	b.WriteString("Vault note only: this spec has no section `## Vault note`. Write only the lines of that section, in the note file. Your role file says how, under \"A task with `Vault note only:`\".\n")
	b.WriteString("Do not write `SPEC.md`. The spec below is a copy, and the program adds the section itself.\n\n")
	fmt.Fprintf(&b, "Spec to read: %s\n", in.SpecPath)
	fmt.Fprintf(&b, "Note file to write: %s\n", in.NotePath)
	fmt.Fprintf(&b, "Your output file: %s\n", in.OutputPath)
	if len(in.Folders) == 0 {
		b.WriteString("\nThe vault has no module folder yet. Pick a short folder name from the spec.\n")
	} else {
		b.WriteString("\nFolders that exist in the vault:\n")
		bullets(&b, in.Folders)
	}
	b.WriteString("\n" + endRule + "\n")
	return b.String()
}
