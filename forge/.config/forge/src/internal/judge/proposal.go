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

// ProposalLaw is one law of the proposal. State is "new", "changed", "model-changed", or "approved".
type ProposalLaw struct {
	Law   Law
	Note  LawNote
	State string
}

// Proposal writes the text that the user reads before the approval of the laws: each new or changed law with its
// intent, its reason, and its file path (no inline Bend code), compact 1-line lists for laws whose file did not
// change, then the rules about logic that have no law, then the parts that the model leaves out or takes from a
// rule and not from the code.
func Proposal(laws []ProposalLaw, tests []TestLine, mm ModelMap) string {
	var b strings.Builder
	var detailed, modelChanged, approved []ProposalLaw
	pending := 0
	for _, l := range laws {
		if l.State != "approved" {
			pending++
		}
		switch l.State {
		case "model-changed":
			modelChanged = append(modelChanged, l)
		case "approved":
			approved = append(approved, l)
		default:
			detailed = append(detailed, l)
		}
	}
	fmt.Fprintf(&b, "# Proposed laws: %d of %d wait for your approval\n\n", pending, len(laws))
	b.WriteString("Say \"approve\" in the chat of the run, or say what must change. Nothing is proved before you approve.\n")
	for i, l := range detailed {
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
		fmt.Fprintf(&b, "- File: `laws/%s/LAWS.bend`\n", l.Law.Slug)
	}
	if len(modelChanged) > 0 {
		fmt.Fprintf(&b, "\n## Laws whose file did not change (model changed): %d\n\n", len(modelChanged))
		for _, l := range modelChanged {
			writeCompactLawLine(&b, l.Law)
		}
	}
	if len(approved) > 0 {
		fmt.Fprintf(&b, "\n## Already approved (unchanged): %d\n\n", len(approved))
		for _, l := range approved {
			writeCompactLawLine(&b, l.Law)
		}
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

// ProposalFact is one fact of the proposal. Raised says who raised its label, or "" when its sources give the label.
type ProposalFact struct {
	ID     string
	Label  string
	Raised string
}

// FactsSection writes the part of the proposal about the facts: how many facts each label has, which labels were
// raised, and the risks that the user accepts with the approval. It returns "" with no fact and no risk.
func FactsSection(facts []ProposalFact, risks []Item) string {
	if len(facts) == 0 && len(risks) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n## Facts\n\n| Label | Count | Facts |\n|---|---|---|\n")
	for _, row := range []struct{ label, means string }{
		{LabelOwn, "the code of the run shows it"},
		{LabelOutside, "the code of the run cannot show it"},
		{LabelUnknown, "it has no source"},
	} {
		var ids []string
		for _, f := range facts {
			if f.Label == row.label {
				ids = append(ids, f.ID)
			}
		}
		list := strings.Join(ids, ", ")
		if list == "" {
			list = "-"
		}
		fmt.Fprintf(&b, "| %s: %s | %d | %s |\n", row.label, row.means, len(ids), list)
	}
	b.WriteString("\nEach `outside` and each `unknown` fact has a law, a test line, or a risk. When an `own` fact is about something outside the code of the run, raise it: `forge resume --raise F<n>`.\n")
	for _, f := range facts {
		if f.Raised != "" {
			fmt.Fprintf(&b, "- %s was raised to %s by %s\n", f.ID, f.Label, f.Raised)
		}
	}
	if len(risks) > 0 {
		fmt.Fprintf(&b, "\n## Risks that you accept with your approval: %d\n\n", len(risks))
		for _, r := range risks {
			fmt.Fprintf(&b, "- %s | %s\n", r.ID, r.Text)
		}
	}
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

// proposalState returns the words for the state of a new or changed law in the proposal.
func proposalState(state string) string {
	if state == "changed" {
		return "changed since your last approval"
	}
	return "new"
}

// writeCompactLawLine writes one compact bullet line for a law whose own file did not change.
func writeCompactLawLine(b *strings.Builder, l Law) {
	var parts []string
	switch {
	case l.Sec || l.Class == "SEC":
		parts = append(parts, "SEC")
	case l.Class != "":
		parts = append(parts, l.Class)
	}
	if len(l.Rules) > 0 {
		parts = append(parts, strings.Join(l.Rules, ", "))
	}
	if len(parts) > 0 {
		fmt.Fprintf(b, "- `%s` (%s) — %s\n", l.Slug, strings.Join(parts, ", "), l.Title)
		return
	}
	fmt.Fprintf(b, "- `%s` — %s\n", l.Slug, l.Title)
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
