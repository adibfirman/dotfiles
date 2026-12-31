package bendx

import (
	"regexp"
	"slices"
	"strings"
)

// frameDefs are the defs that each model has: the first state, one event, and a list of events. They stay also when no
// law names them, and they keep each operation that an event can reach.
var frameDefs = []string{"init", "step", "run"}

// wordRe matches a name in a Bend text or in a script. M.cancel is one word.
var wordRe = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_.]*`)

// UnusedDefs returns the defs of a model that nothing needs, in file order. A def is needed when keep has it, when a
// text names it, or when a needed def names it. The texts are the files of the laws. A name counts wherever it is in a
// text, so a def stays when in doubt.
func UnusedDefs(model string, texts []string, keep map[string]bool) []string {
	names := DefNames(model)
	lines := strings.Split(model, "\n")
	needed := map[string]bool{}
	var queue []string
	need := func(text string) {
		for _, word := range wordRe.FindAllString(text, -1) {
			// M.cancel names the def cancel. A def of the model can have a dot in its name too.
			for {
				if !needed[word] && slices.Contains(names, word) {
					needed[word] = true
					queue = append(queue, word)
				}
				_, rest, ok := strings.Cut(word, ".")
				if !ok {
					break
				}
				word = rest
			}
		}
	}
	for _, name := range names {
		if keep[name] || slices.Contains(frameDefs, name) {
			need(name)
		}
	}
	for _, text := range texts {
		need(text)
	}
	for len(queue) > 0 {
		name := queue[0]
		queue = queue[1:]
		from, to := defSpan(lines, name)
		for _, line := range lines[max(from, 0):max(to, 0)] {
			need(stripComment(line))
		}
	}
	return slices.DeleteFunc(names, func(name string) bool { return needed[name] })
}

// DropDefs returns the model without these defs, and without the comment lines directly above each one.
func DropDefs(model string, names []string) string {
	lines := strings.Split(model, "\n")
	for _, name := range names {
		from, to := defSpan(lines, name)
		if from < 0 {
			continue
		}
		for from > 0 && strings.HasPrefix(lines[from-1], "#") {
			from--
		}
		for to < len(lines)-1 && strings.TrimSpace(lines[to]) == "" {
			to++
		}
		lines = slices.Delete(lines, from, to)
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n") + "\n"
}
