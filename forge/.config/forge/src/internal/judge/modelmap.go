package judge

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// ModelMap is the map of a model, from laws/model.md: where each def and each state of the model comes from, and
// what the model leaves out. Values holds the numbers to test for a number parameter, by "def.parameter". It is nil
// when the map names none.
type ModelMap struct {
	Defs    []MapLine
	States  []MapLine
	LeftOut []MapLine
	Values  map[string][]int64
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
	mapValueKey   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.]*\.[A-Za-z_][A-Za-z0-9_]*$`)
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
// States is "- name | source". A line under Left out is "- name | source | reason". The section Values is optional.
// It returns one problem for each missing section and for each bad line. The source model under States is a problem
// too, and that line stays in the map: only a def can be a helper of the model.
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
			kind, _, _ := MapSource(ml.Source)
			if ml.Name == "" || kind == "" || (fields == 3 && ml.Reason == "") {
				problems = append(problems, badMapLine(title, line, fields))
				continue
			}
			if title == "States" && kind == "model" {
				problems = append(problems, fmt.Sprintf("model.md: %s has the source model under States: a state or an event comes from the code (path:line) or from a rule (R<n>)", ml.Name))
			}
			out = append(out, ml)
		}
		return out
	}
	var mm ModelMap
	mm.Defs = read("Defs", 2)
	mm.States = read("States", 2)
	mm.LeftOut = read("Left out", 3)
	values, valueProblems := readMapValues(text)
	mm.Values = values
	return mm, append(problems, valueProblems...)
}

// maxMapValue is the largest number that a line under Values can name: JavaScript keeps a whole number exactly up
// to 2^53.
const maxMapValue = 1 << 53

// readMapValues reads the optional section "## Values" of the map. A line is "- def.parameter | 0, 1, 100": the
// whole numbers from 0 that the conformance table uses for a number parameter. It returns nil when no line is there.
func readMapValues(text string) (map[string][]int64, []string) {
	body, ok := maskedSection(text, "Values")
	if !ok {
		return nil, nil
	}
	var values map[string][]int64
	var problems []string
	for _, line := range listLines(body) {
		key, list, _ := strings.Cut(line, "|")
		key = strings.TrimSpace(key)
		good := mapValueKey.MatchString(key)
		var nums []int64
		for _, f := range strings.Split(list, ",") {
			n, err := strconv.ParseInt(strings.TrimSpace(f), 10, 64)
			if err != nil || n < 0 || n > maxMapValue {
				good = false
				break
			}
			nums = append(nums, n)
		}
		if !good {
			problems = append(problems, "bad map line under Values: "+line+" (write it as `- def.parameter | 0, 1, 100`, with whole numbers from 0)")
			continue
		}
		if values == nil {
			values = map[string][]int64{}
		}
		values[key] = nums
	}
	return values, problems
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
