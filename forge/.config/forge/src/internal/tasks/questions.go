package tasks

import (
	"fmt"
	"strings"
)

// Questions writes the task text of the questions node: it lists the questions of the run.
func Questions(in QuestionsInput) string {
	var b strings.Builder
	b.WriteString("# Task: list the questions\n\n")
	fmt.Fprintf(&b, "Mode: %s\n", in.Mode)
	choice := "The explore node decides the choice questions."
	if in.Mode == "me" {
		choice = "The explore node sends the choice questions to the user."
	}
	b.WriteString("Never ask the user. Write the questions to the file. " + choice + "\n")
	fmt.Fprintf(&b, "\nRequest file: %s\n", in.RequestPath)
	if in.RefsIndexPath != "" {
		fmt.Fprintf(&b, "References index: %s\n", in.RefsIndexPath)
	}
	fmt.Fprintf(&b, "Working folder (the worktree): %s\n", in.Worktree)
	b.WriteString("Repos of this run:\n")
	repoLines(&b, in.Repos)
	if in.Workspace {
		workspaceBlock(&b, in.Root, in.RepoFolders)
	}
	if in.OldSpecPath != "" {
		fmt.Fprintf(&b, "\nEarlier spec from an old run, input only: %s\n", in.OldSpecPath)
	}
	if in.Followup != nil {
		writeFollowup(&b, in.Followup)
		b.WriteString("In this follow-up round, ask only what the follow-up opens.\n")
	}
	writeAfterClosed(&b, in.AfterClosed)
	writeOldNotes(&b, in.OldNotes)
	fmt.Fprintf(&b, "\nQuestions file to write: %s\n", in.QuestionsPath)
	fmt.Fprintf(&b, "Your output file: %s\n\n", in.OutputPath)
	b.WriteString("List the questions. Answer none of them. The fact nodes find the facts.\n")
	b.WriteString("Write one line for each question, in one of these two forms:\n")
	b.WriteString("- `Q<n> [fact]: <text>` for a question that the code, the git history, the docs, the references, or a tool can answer.\n")
	b.WriteString("- `Q<n> [choice]: <text>` for a question of product, scope, priority, or risk.\n")
	b.WriteString("Name the files or screens that each question is about. Each question must be answerable on its own.\n")
	b.WriteString("\n" + endRule + "\n")
	return b.String()
}

// Fact writes the task text of one fact node: it finds the answer to one fact question.
func Fact(in FactInput) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Task: find fact Q%d\n\n", in.Number)
	fmt.Fprintf(&b, "Question Q%d [fact]: %s\n\n", in.Number, in.Question)
	fmt.Fprintf(&b, "Facts file to write: %s\n", in.FactPath)
	fmt.Fprintf(&b, "Request file: %s\n", in.RequestPath)
	if in.RefsIndexPath != "" {
		fmt.Fprintf(&b, "References index: %s\n", in.RefsIndexPath)
	}
	fmt.Fprintf(&b, "Working folder (the worktree): %s\n", in.Worktree)
	b.WriteString("Repos of this run, with their folders:\n")
	repoLines(&b, in.Repos)
	fmt.Fprintf(&b, "Your output file: %s\n\n", in.OutputPath)
	b.WriteString("Use the `technical` skill before you read code. Look at the whole system: the callers, the callees, the tests, the config, and the data. Try at least 3 search patterns before you say that a thing does not exist.\n")
	b.WriteString("Read only. Never change a file of a repo.\n\n")
	b.WriteString("Write the facts file in this form:\n")
	b.WriteString("- `ANSWER: <one or two sentences: what the code does today>`\n")
	b.WriteString("- `REF: <source>`, one line for each source. A source is `<full path of a file>:<line>`, `commit <hash>`, a link, a ticket id, `request`, or `outside: <what it is>`. Write a path from the root of its repo, and start it with the name of the repo when the run has more than one. Use `REF: none: <why>` only when nothing can show the answer.\n")
	b.WriteString("- `## Detail` (optional): the short facts behind the answer.\n")
	b.WriteString("An answer says what the code does today. It is never a wish or a guess. When the code and a reference disagree, say both, with a REF for each.\n")
	b.WriteString("\n" + endRule + "\n")
	return b.String()
}
