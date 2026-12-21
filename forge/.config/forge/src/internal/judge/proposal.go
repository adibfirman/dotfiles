package judge

import (
	"fmt"
	"strings"
)

// LawNote is the plain text of one law for the user: what the law means, and why it matters.
type LawNote struct {
	Intent string
	Why    string
}

// ParseLawNote reads the NOTE.md of a law. It needs a line "Intent: <text>" and a line "Why: <text>".
// It returns one problem text for each line that is missing or empty.
func ParseLawNote(text string) (LawNote, []string) {
	var note LawNote
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		if v, ok := strings.CutPrefix(line, "Intent:"); ok && note.Intent == "" {
			note.Intent = strings.TrimSpace(v)
		}
		if v, ok := strings.CutPrefix(line, "Why:"); ok && note.Why == "" {
			note.Why = strings.TrimSpace(v)
		}
	}
	var problems []string
	if note.Intent == "" {
		problems = append(problems, "no Intent line")
	}
	if note.Why == "" {
		problems = append(problems, "no Why line")
	}
	return note, problems
}

// ProposalLaw is one law of the proposal. Text is the text of its LAWS.bend. State is "new", "changed", or "approved".
type ProposalLaw struct {
	Law   Law
	Note  LawNote
	Text  string
	State string
}

// Proposal writes the text that the user reads before the approval of the laws: each law with its intent, its
// reason, and its exact Bend text, then the rules about logic that have no law, then the parts that the model
// leaves out or takes from a rule and not from the code.
func Proposal(laws []ProposalLaw, tests []TestLine, mm ModelMap) string {
	var b strings.Builder
	pending := 0
	for _, l := range laws {
		if l.State != "approved" {
			pending++
		}
	}
	fmt.Fprintf(&b, "# Proposed laws: %d of %d wait for your approval\n\n", pending, len(laws))
	b.WriteString("Say \"approve\" in the chat of the run, or say what must change. Nothing is proved before you approve.\n")
	for i, l := range laws {
		fmt.Fprintf(&b, "\n## %d. %s\n\n", i+1, l.Law.Title)
		fmt.Fprintf(&b, "- Slug: `%s`. Rules: %s.", l.Law.Slug, strings.Join(l.Law.Rules, ", "))
		switch {
		case l.Law.Sec || l.Law.Class == "SEC":
			b.WriteString(" Access law (SEC).")
		case l.Law.Class != "":
			fmt.Fprintf(&b, " Class: %s.", l.Law.Class)
		}
		b.WriteString("\n")
		fmt.Fprintf(&b, "- State: %s\n", proposalState(l.State))
		fmt.Fprintf(&b, "- Intent: %s\n", l.Note.Intent)
		fmt.Fprintf(&b, "- Why it matters: %s\n", l.Note.Why)
		fmt.Fprintf(&b, "\n```\n%s\n```\n", lawBody(l.Text))
	}
	b.WriteString("\n## Rules about logic that have no law\n\n")
	missing := 0
	for _, t := range tests {
		if strings.Contains(t.Text, "(not in the model:") {
			fmt.Fprintf(&b, "- %s | %s\n", t.Rule, t.Text)
			missing++
		}
	}
	if missing == 0 {
		b.WriteString("- none\n")
	}
	b.WriteString("\n## The model\n\n")
	fmt.Fprintf(&b, "- The model has %d defs and %d states. Its map is `laws/model.md`.\n", len(mm.Defs), len(mm.States))
	b.WriteString("- Left out of the model:\n")
	writeMapLines(&b, mm.LeftOut, true)
	b.WriteString("- In the model from a rule, not from the code:\n")
	var added []MapLine
	for _, l := range append(append([]MapLine{}, mm.Defs...), mm.States...) {
		if kind, _, _ := MapSource(l.Source); kind == "rule" {
			added = append(added, l)
		}
	}
	writeMapLines(&b, added, false)
	fmt.Fprintf(&b, "\n## Test lines\n\n%d rules have a test line and no law. They are in `laws/laws.md`.\n", len(tests))
	return b.String()
}

// AuditSection writes the part of the proposal about the audit: the findings that are still open. Each finding is
// one line "kind | name | path:line | value". It returns "" with no finding.
func AuditSection(findings []string) string {
	if len(findings) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "\n## Open findings of the audit\n\nThe audit found %d parts of the code that the model does not have. Each line is `kind | name | path:line | value of the model`. Approve only when each one can stay outside the model.\n\n", len(findings))
	for _, f := range findings {
		fmt.Fprintf(&b, "- %s\n", f)
	}
	return b.String()
}

// proposalState returns the words for the state of a law in the proposal.
func proposalState(state string) string {
	switch state {
	case "approved":
		return "approved before, and not changed"
	case "changed":
		return "changed since your last approval"
	}
	return "new"
}

// lawBody returns the text of a LAWS.bend file without its import lines, and without empty lines at its start
// and its end.
func lawBody(text string) string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "import ") {
			continue
		}
		out = append(out, line)
	}
	return strings.Trim(strings.Join(out, "\n"), "\n")
}

// writeMapLines writes map lines as a nested list, or "none". With reason, each line ends with its reason.
func writeMapLines(b *strings.Builder, lines []MapLine, reason bool) {
	if len(lines) == 0 {
		b.WriteString("  - none\n")
		return
	}
	for _, l := range lines {
		if reason {
			fmt.Fprintf(b, "  - %s | %s | %s\n", l.Name, l.Source, l.Reason)
		} else {
			fmt.Fprintf(b, "  - %s | %s\n", l.Name, l.Source)
		}
	}
}
