package judge

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// ModelMap is the map of a model, from laws/model.md: where each def and each state of the model comes from, and
// what the model leaves out.
type ModelMap struct {
	Defs    []MapLine
	States  []MapLine
	LeftOut []MapLine
}

// MapLine is one line of the map. Source is a file and a line of the code, a rule id of the spec, or the word model.
// Reason is set only for a line under "## Left out".
type MapLine struct {
	Name   string
	Source string
	Reason string
}

var (
	mapRuleSource = regexp.MustCompile(`^R\d+$`)
	mapCodeSource = regexp.MustCompile(`^(.+):(\d+)$`)
)

// MapSource names the kind of a source: "rule" for a rule id, "model" for the word model, and "code" for a file and
// a line. For "code" it also returns the file and the line. Any other text gives an empty kind.
func MapSource(source string) (kind, file string, line int) {
	switch {
	case mapRuleSource.MatchString(source):
		return "rule", "", 0
	case source == "model":
		return "model", "", 0
	}
	if m := mapCodeSource.FindStringSubmatch(source); m != nil {
		if n, err := strconv.Atoi(m[2]); err == nil && n > 0 {
			return "code", m[1], n
		}
	}
	return "", "", 0
}

// ParseModelMap reads the map of a model. It needs the sections Defs, States, and Left out. A line under Defs or
// States is "- name | source". A line under Left out is "- name | source | reason". It returns one problem for each
// missing section and for each bad line.
func ParseModelMap(text string) (ModelMap, []string) {
	var problems []string
	read := func(title string, fields int) []MapLine {
		body, ok := maskedSection(text, title)
		if !ok {
			problems = append(problems, "model.md has no ## "+title+" section")
			return nil
		}
		var out []MapLine
		for _, line := range listLines(body) {
			parts := strings.Split(line, "|")
			if len(parts) != fields {
				problems = append(problems, badMapLine(title, line, fields))
				continue
			}
			ml := MapLine{Name: strings.TrimSpace(parts[0]), Source: strings.TrimSpace(parts[1])}
			if fields == 3 {
				ml.Reason = strings.TrimSpace(parts[2])
			}
			if kind, _, _ := MapSource(ml.Source); ml.Name == "" || kind == "" || (fields == 3 && ml.Reason == "") {
				problems = append(problems, badMapLine(title, line, fields))
				continue
			}
			out = append(out, ml)
		}
		return out
	}
	var mm ModelMap
	mm.Defs = read("Defs", 2)
	mm.States = read("States", 2)
	mm.LeftOut = read("Left out", 3)
	return mm, problems
}

// badMapLine is the problem text of a line that the parser cannot read. It names the form that the line must have,
// so that the next try of the agent can write it.
func badMapLine(title, line string, fields int) string {
	form := "- name | source"
	if fields == 3 {
		form = "- name | source | reason"
	}
	return fmt.Sprintf("bad map line under %s: %s (write it as `%s`, where the source is a path:line of the code, a rule id R<n>, or the word model)", title, line, form)
}

// MapCoverProblems checks the map against the model. Each def and each constructor of the model needs one line, and
// each line must name a def or a constructor that the model has.
func MapCoverProblems(mm ModelMap, defs, constructors []string) []string {
	var problems []string
	check := func(title string, lines []MapLine, names []string, what string) {
		inMap := map[string]bool{}
		for _, l := range lines {
			inMap[l.Name] = true
		}
		inModel := map[string]bool{}
		for _, n := range names {
			inModel[n] = true
			if !inMap[n] {
				problems = append(problems, fmt.Sprintf("model.md has no line under %s for the %s %s", title, what, n))
			}
		}
		for _, l := range lines {
			if !inModel[l.Name] {
				problems = append(problems, fmt.Sprintf("model.md names the %s %s under %s, and the model has none", what, l.Name, title))
			}
		}
	}
	check("Defs", mm.Defs, defs, "def")
	check("States", mm.States, constructors, "state")
	return problems
}
