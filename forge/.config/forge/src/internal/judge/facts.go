package judge

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// The label of a fact says what can show that the fact is true. The program sets it from the sources of the fact.
const (
	// LabelOwn is a fact that the code of the run shows.
	LabelOwn = "own"
	// LabelOutside is a fact with a source outside the code of the run, such as a ticket, a page, or a library.
	LabelOutside = "outside"
	// LabelUnknown is a fact with no source.
	LabelUnknown = "unknown"
)

// labelOrder lists the labels from the least strict to the most strict.
var labelOrder = []string{LabelOwn, LabelOutside, LabelUnknown}

// StricterLabel returns the more strict one of two labels.
func StricterLabel(a, b string) string {
	if slices.Index(labelOrder, b) > slices.Index(labelOrder, a) {
		return b
	}
	return a
}

// The kinds of a source of a fact.
const (
	SourceFile    = "file"
	SourceCommit  = "commit"
	SourceOutside = "outside"
	SourceNone    = "none"
)

// FactSourceForms says how to write the sources of a fact. A refusal of a fact ends with it.
const FactSourceForms = "Write each fact as `- F<n>: <fact>. REF: <source>; <source>`. A source is `<full path of a file>:<line>`, `commit <hash>`, a link, a ticket id, `request`, or `outside: <what it is>`. When no source exists, write `REF: none: <what you searched>`"

// FactSource is one source of a fact. Text is the path of a file, the hash of a commit, the text of a source outside
// the code, or the reason why no source exists.
type FactSource struct {
	Kind string
	Text string
}

// SpecFact is one line F<n> of the section "## Facts" of a spec.
type SpecFact struct {
	ID      string
	Text    string
	Sources []FactSource
}

const (
	acceptedRisksTitle = "Accepted risks"
	raisedFactsTitle   = "Raised facts"
)

var (
	factIDRe      = regexp.MustCompile(`^F\d+$`)
	factLineRe    = regexp.MustCompile("^(?:[-*+]\\s+)?[*_`]*F(\\d+)[*_`]*[:.\\-\\s][*_`]*\\s*(.*)$")
	factRefRe     = regexp.MustCompile("\\bREF[*_`]*:[*`]*\\s*")
	factFileRefRe = regexp.MustCompile("^(?:[-*+]\\s+)?[*_`]*REF[*_`]*:(.*)$")
	noSourceRe    = regexp.MustCompile(`(?i)^none(?:\s*:\s*|\s+|$)(.*)$`)
	outsideRe     = regexp.MustCompile(`(?i)(?:^|;\s*)outside\s*:\s*(.*)$`)
	sourceSplitRe = regexp.MustCompile(`;\s*|,\s+|\s+and\s+`)
	lineListRe    = regexp.MustCompile(`^:?\d+(?:-\d+)?(?:,\d+(?:-\d+)?)*$`)
	linkRe        = regexp.MustCompile(`^https?://\S+$`)
	commitRe      = regexp.MustCompile(`^(?:commit\s+)?([0-9a-f]{7,40})$`)
	ticketRe      = regexp.MustCompile(`^(?:ticket\s+)?[A-Z][A-Z0-9]+-\d+$`)
	requestRe     = regexp.MustCompile(`(?i)^(?:the\s+)?request$`)
	sourceFileRe  = regexp.MustCompile(`^([^\s:]+)(?::\d[\d,:-]*)?$`)
)

// IsFactID reports whether the text is the id of a fact, such as F3.
func IsFactID(s string) bool {
	return factIDRe.MatchString(s)
}

// ParseFacts reads the facts of a spec: each line F<n> of the section "## Facts", with its sources. A line with no
// id that is not a list line belongs to the fact above it. It returns one problem for a missing section, for a list
// line with no id, for an id that is there twice, and for each source that it cannot read. A section with no text, or
// with the word none, has no fact.
func ParseFacts(spec string) ([]SpecFact, []string) {
	body, ok := maskedSection(spec, "Facts")
	if !ok {
		return nil, []string{"the spec has no ## Facts section"}
	}
	var items []Item
	var problems []string
	open, loose := false, false
	for _, line := range strings.Split(body, "\n") {
		s := strings.TrimSpace(line)
		m := factLineRe.FindStringSubmatch(s)
		indented := line != strings.TrimLeft(line, " \t")
		switch {
		case s == "" || isNoneLine(s):
			continue
		case m != nil:
			items = append(items, Item{ID: "F" + m[1], Text: m[2]})
			open = true
		case strings.HasPrefix(s, "#"):
			open = false
		case listMarkRe.MatchString(s) && !(open && indented):
			problems = append(problems, "a line of ## Facts has no id F<n>: "+ShortTitle(s, 10))
			open = false
		case open:
			items[len(items)-1].Text += " " + s
		default:
			loose = true
		}
	}
	if len(items) == 0 && len(problems) == 0 && loose {
		problems = append(problems, "## Facts has text and no line F<n>: write the facts as list lines, or the word none")
	}
	facts := make([]SpecFact, 0, len(items))
	seen := map[string]bool{}
	for _, it := range items {
		if seen[it.ID] {
			problems = append(problems, "fact "+it.ID+" is there twice")
			continue
		}
		seen[it.ID] = true
		parts := factRefRe.Split(it.Text, -1)
		f := SpecFact{ID: it.ID, Text: strings.TrimSpace(parts[0])}
		if len(parts) == 1 {
			problems = append(problems, "fact "+it.ID+" has no REF")
		}
		for _, part := range parts[1:] {
			sources, bad := ParseFactSources(part)
			f.Sources = append(f.Sources, sources...)
			for _, p := range bad {
				problems = append(problems, "fact "+it.ID+": "+p)
			}
		}
		facts = append(facts, f)
	}
	return facts, problems
}

// isNoneLine reports whether a line says only none, with or without a list mark.
func isNoneLine(s string) bool {
	return strings.EqualFold(strings.Trim(s, " -*+_`."), "none")
}

// FactFileSources reads the sources of every REF line of a facts file. ParseFact reports a file with no REF line.
func FactFileSources(text string) ([]FactSource, []string) {
	var out []FactSource
	var problems []string
	for _, line := range maskedLines(text) {
		m := factFileRefRe.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil || strings.TrimSpace(m[1]) == "" {
			continue
		}
		sources, bad := ParseFactSources(m[1])
		out = append(out, sources...)
		problems = append(problems, bad...)
	}
	return out, problems
}

// ParseFactSources reads the text after one REF. The sources are split by ";", by a comma with a space, or by the
// word and. A note in parentheses is left out. The text after "outside:" is one source up to its end. It returns one
// problem for each part that has none of the forms of FactSourceForms: a part is never left out in silence.
func ParseFactSources(text string) ([]FactSource, []string) {
	text = strings.TrimSpace(strings.Trim(strings.TrimSpace(text), "*`"))
	if m := noSourceRe.FindStringSubmatch(text); m != nil {
		reason := strings.TrimRight(m[1], " .;`*")
		if reason == "" {
			return nil, []string{"`none` has no reason"}
		}
		return []FactSource{{Kind: SourceNone, Text: reason}}, nil
	}
	var out, outside []FactSource
	var problems []string
	if at := outsideRe.FindStringSubmatchIndex(text); at != nil {
		what := strings.TrimRight(text[at[2]:at[3]], " .;`*")
		if what == "" {
			problems = append(problems, "`outside:` does not say what the source is")
		} else {
			outside = []FactSource{{Kind: SourceOutside, Text: what}}
		}
		text = text[:at[0]]
	}
	for _, part := range sourceSplitRe.Split(withoutNotes(text), -1) {
		p := strings.TrimRight(strings.TrimLeft(part, " \t*`"), " \t*`.,;")
		switch {
		case p == "":
			continue
		case lineListRe.MatchString(p) && len(out) > 0 && out[len(out)-1].Kind == SourceFile:
			// More lines of the file before it.
			continue
		case linkRe.MatchString(p), ticketRe.MatchString(p), requestRe.MatchString(p):
			out = append(out, FactSource{Kind: SourceOutside, Text: p})
		case commitRe.MatchString(p):
			out = append(out, FactSource{Kind: SourceCommit, Text: commitRe.FindStringSubmatch(p)[1]})
		default:
			m := sourceFileRe.FindStringSubmatch(p)
			if m == nil || (m[1] == p && !strings.ContainsAny(p, "/.")) {
				problems = append(problems, fmt.Sprintf("%q is not a source", p))
				continue
			}
			out = append(out, FactSource{Kind: SourceFile, Text: m[1]})
		}
	}
	out = append(out, outside...)
	if len(out) == 0 && len(problems) == 0 {
		problems = append(problems, "the REF is empty")
	}
	return out, problems
}

// withoutNotes drops each note in parentheses that starts a word. Parentheses inside a path stay. An open
// parenthesis with no end stays too: the source is then refused, and no text after it is lost.
func withoutNotes(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '(' && (i == 0 || s[i-1] == ' ' || s[i-1] == '\t') {
			if end := closingParen(s, i); end > 0 {
				i = end
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// closingParen returns the index of the parenthesis that closes the one at open, or -1.
func closingParen(s string, open int) int {
	depth := 0
	for i := open; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

// ParseRisks reads the section "## Risks" of laws.md. A line is "- F<n> | <what goes wrong when the fact is wrong>".
// A file with no such section has no risk.
func ParseRisks(text string) ([]Item, []string) {
	body, ok := maskedSection(text, "Risks")
	if !ok {
		return nil, nil
	}
	return factNotes(listLines(body), "Risks", "what goes wrong when the fact is wrong")
}

// ParseRaised reads the section "## Raised facts" of an audit output. A line is "- F<n> | <why>". The one line
// "- none" means that no fact is raised. own lists the facts that the audit can raise: any other id is a problem.
func ParseRaised(text string, own []string) ([]Item, []string) {
	body, ok := maskedSection(text, raisedFactsTitle)
	if !ok {
		return nil, []string{"the output has no ## " + raisedFactsTitle + " section"}
	}
	var lines []string
	none := false
	for _, raw := range strings.Split(body, "\n") {
		item, isItem := strings.CutPrefix(strings.TrimSpace(raw), "- ")
		if !isItem {
			continue
		}
		if isNoneLine(item) {
			none = true
			continue
		}
		lines = append(lines, strings.TrimSpace(item))
	}
	if len(lines) == 0 && !none {
		return nil, []string{"## " + raisedFactsTitle + " has no line: write the facts, or the one line `- none`"}
	}
	raised, problems := factNotes(lines, raisedFactsTitle, "why the code of the run cannot show it")
	for _, r := range raised {
		if !slices.Contains(own, r.ID) {
			problems = append(problems, fmt.Sprintf("%s: %s is no fact with the label %s", raisedFactsTitle, r.ID, LabelOwn))
		}
	}
	return raised, problems
}

// factNotes reads lines of the form "F<n> | <text>". title and means name the section and the text in a problem.
func factNotes(lines []string, title, means string) ([]Item, []string) {
	var out []Item
	var problems []string
	seen := map[string]bool{}
	for _, line := range lines {
		id, text, _ := strings.Cut(line, "|")
		id, text = strings.TrimSpace(id), strings.TrimSpace(text)
		switch {
		case !IsFactID(id) || text == "":
			problems = append(problems, fmt.Sprintf("bad line under %s: %s (write it as `- F<n> | <%s>`)", title, line, means))
		case seen[id]:
			problems = append(problems, fmt.Sprintf("fact %s is there twice under %s", id, title))
		default:
			seen[id] = true
			out = append(out, Item{ID: id, Text: text})
		}
	}
	return out, problems
}

// AcceptedRisks returns the risks about facts that the user accepted: the lines F<n> of "## Accepted risks" of a spec.
func AcceptedRisks(spec string) []Item {
	return sectionItems(spec, acceptedRisksTitle, "F")
}

// OpenRisks returns the risks that the spec does not have as accepted with the same text.
func OpenRisks(spec string, risks []Item) []Item {
	accepted := map[string]string{}
	for _, r := range AcceptedRisks(spec) {
		accepted[r.ID] = riskText(r.Text)
	}
	var open []Item
	for _, r := range risks {
		if text, ok := accepted[r.ID]; !ok || text != riskText(r.Text) {
			open = append(open, r)
		}
	}
	return open
}

// riskText returns the text of a risk for a compare. sectionItems trims the same marks at the ends of a line.
func riskText(s string) string {
	return collapse(strings.Trim(s, " \t*_`"))
}

// WithAcceptedRisks returns the spec with exactly these risks as the lines F<n> of "## Accepted risks". Other lines
// of the section stay. A section with no line is left out.
func WithAcceptedRisks(spec string, risks []Item) string {
	return withRisks(spec, factLineRe, risks)
}

// withRisks returns the spec with these risks in "## Accepted risks", in place of the lines that own matches.
func withRisks(spec string, own *regexp.Regexp, risks []Item) string {
	body, had := Section(spec, acceptedRisksTitle)
	var lines []string
	for _, line := range strings.Split(body, "\n") {
		if s := strings.TrimSpace(line); s != "" && !own.MatchString(s) {
			lines = append(lines, s)
		}
	}
	for _, r := range risks {
		lines = append(lines, "- "+r.ID+": "+oneLine(r.Text))
	}
	switch {
	case had:
		return replaceSection(spec, acceptedRisksTitle, lines)
	case len(lines) == 0:
		return spec
	}
	return AddSectionAfter(spec, "Decisions", acceptedRisksTitle, strings.Join(lines, "\n"))
}

// replaceSection returns the text with other lines in the section with this title. With no line, the section and its
// heading are left out. The section must be there.
func replaceSection(text, title string, body []string) string {
	lines := strings.Split(text, "\n")
	start := findHeading(lines, title)
	level, _, _ := heading(lines[start])
	end := sectionEnd(lines, start, level)
	out := append([]string{}, lines[:start]...)
	if len(body) > 0 {
		out = append(out, lines[start], "")
		out = append(out, body...)
		out = append(out, "")
	}
	return strings.Join(append(out, lines[end:]...), "\n")
}
