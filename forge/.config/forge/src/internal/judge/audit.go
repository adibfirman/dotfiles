package judge

import (
	"fmt"
	"slices"
	"strings"
)

// Finding is one line of an audit: a part of the code that the model lacks. Kind is copy, writer, reader, state, or
// other. File and Line name the place in the code. Value is the value of the model that the finding belongs to, or
// the word none.
type Finding struct {
	Kind  string
	Name  string
	File  string
	Line  int
	Value string
}

// findingKinds lists the kinds of a finding.
var findingKinds = []string{"copy", "writer", "reader", "state", "other"}

// Text returns the finding as one line: kind | name | path:line | value.
func (f Finding) Text() string {
	return fmt.Sprintf("%s | %s | %s:%d | %s", f.Kind, f.Name, f.File, f.Line, f.Value)
}

// ParseAudit reads the section "## Findings" of an audit output. A list line is "- kind | name | path:line | value
// of the model". The one line "- none" means no finding. A line that is no list line is not read. It returns one
// problem for a missing section, for a section with no list line, and for each bad line.
func ParseAudit(text string) ([]Finding, []string) {
	body, ok := maskedSection(text, "Findings")
	if !ok {
		return nil, []string{"the output has no ## Findings section"}
	}
	var out []Finding
	var problems []string
	none := false
	for _, raw := range strings.Split(body, "\n") {
		item, isItem := strings.CutPrefix(strings.TrimSpace(raw), "- ")
		if !isItem {
			continue
		}
		item = strings.TrimSpace(item)
		if strings.EqualFold(item, "none") {
			none = true
			continue
		}
		parts := strings.Split(item, "|")
		if len(parts) != 4 {
			problems = append(problems, badFinding(item))
			continue
		}
		f := Finding{Kind: strings.TrimSpace(parts[0]), Name: strings.TrimSpace(parts[1]), Value: strings.TrimSpace(parts[3])}
		kind, file, line := MapSource(strings.TrimSpace(parts[2]))
		if !slices.Contains(findingKinds, f.Kind) || f.Name == "" || f.Value == "" || kind != "code" {
			problems = append(problems, badFinding(item))
			continue
		}
		f.File, f.Line = file, line
		out = append(out, f)
	}
	if len(out) == 0 && len(problems) == 0 && !none {
		return nil, []string{"## Findings has no line: write the findings, or the one line `- none`"}
	}
	return out, problems
}

// badFinding is the problem text of a finding line that the parser cannot read. It names the form of the line, so
// that the next try of the agent can write it.
func badFinding(line string) string {
	return fmt.Sprintf("bad line under Findings: %s (write it as `- kind | name | path:line | value of the model`, where the kind is one of %s, and the value is a value of the model or the word none)", line, strings.Join(findingKinds, ", "))
}
