package bendx

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// The kinds of a breakage: the one change that makes a broken copy of a model.
const (
	breakNothing   = "the operation does nothing"
	breakCondition = "a condition is inverted"
	breakDrop      = "one condition is dropped"
	breakEdge      = "the edge of a compare moves"
	breakAndOr     = "and and or are swapped"
	breakBool      = "True and False are swapped"
)

// breakKinds lists the kinds in the order in which the program tries them.
var breakKinds = []string{breakNothing, breakCondition, breakDrop, breakEdge, breakAndOr, breakBool}

// maxBreakages is the highest number of broken models for one law.
const maxBreakages = 40

// Breakage is a copy of the model with one change in one def. A good PBT script fails on at least one of them.
type Breakage struct {
	Def   string
	Kind  string
	Line  int
	Model string
}

// String names the change for the user and for the agent.
func (b Breakage) String() string {
	return fmt.Sprintf("%s, line %d of MODEL.bend: %s", b.Def, b.Line, b.Kind)
}

var (
	edgeRe       = regexp.MustCompile(`\.is_(ge|gt|le|lt)\(`)
	andOrRe      = regexp.MustCompile(`\bBool\.(and|or)\(`)
	notRe        = regexp.MustCompile(`\bBool\.not\(`)
	pickRe       = regexp.MustCompile(`\bBool\.pick\(`)
	equalRe      = regexp.MustCompile(`\b\w+\.is_eq\(`)
	boolRe       = regexp.MustCompile(`\b(True|False)\{\}`)
	builtRe      = regexp.MustCompile(`^(\s*)([A-Z]\w*)\{(.*)\}\s*$`)
	casePartsRe  = regexp.MustCompile(`^\s*case\s.*?\b([A-Z]\w*)\{([^{}]*)\}\s*:`)
	plainNameRe  = regexp.MustCompile(`^\+?[a-z_]\w*$`)
	edgeSwap     = map[string]string{"ge": "gt", "gt": "ge", "le": "lt", "lt": "le"}
	boolSwap     = map[string]string{"True": "False{}", "False": "True{}"}
	andOrSwap    = map[string]string{"and": "Bool.or(", "or": "Bool.and("}
	breakSkipped = []string{"case ", "match ", "#", "import "}
)

// Breakages returns broken copies of the model. Each one has one change in one of the defs. It returns at most
// maxBreakages copies, spread over the kinds and over the defs. A copy can have a type error: the caller compiles it
// first and leaves it out then.
func Breakages(model string, defs []string) []Breakage {
	b := breaker{lines: strings.Split(model, "\n"), seen: map[string]bool{model: true}, byKind: map[string][]Breakage{}}
	for _, name := range defs {
		b.def(name)
	}
	return b.pick()
}

// breaker collects the breakages of a model by kind.
type breaker struct {
	lines  []string
	seen   map[string]bool
	byKind map[string][]Breakage
}

// put adds the model with other lines in place of the lines from to to (to is not part of it).
func (b *breaker) put(def, kind string, from, to int, with ...string) {
	out := append([]string{}, b.lines[:from]...)
	out = append(out, with...)
	model := strings.Join(append(out, b.lines[to:]...), "\n")
	if b.seen[model] {
		return
	}
	b.seen[model] = true
	b.byKind[kind] = append(b.byKind[kind], Breakage{Def: def, Kind: kind, Line: from + 1, Model: model})
}

// def adds the breakages of one def.
func (b *breaker) def(name string) {
	from, to := defSpan(b.lines, name)
	if from < 0 {
		return
	}
	returns := ""
	if sigs := Sigs(b.lines[from]); len(sigs) == 1 {
		returns = sigs[0].Result
		for _, p := range sigs[0].Params {
			if p.Type == returns {
				// The def gives back what it got.
				b.put(name, breakNothing, from+1, to, "  "+strings.TrimLeft(p.Name, "+-"))
				break
			}
		}
	}
	var bound []string // the last pattern that names each part of a value
	var ctor string
	code := 0
	for i := from + 1; i < to; i++ {
		line := stripComment(b.lines[i])
		s := strings.TrimSpace(line)
		if s != "" {
			code++
		}
		if m := casePartsRe.FindStringSubmatch(line); m != nil {
			if names, ok := plainNames(m[2]); ok {
				ctor, bound = m[1], names
			}
		}
		if s == "" || slices.ContainsFunc(breakSkipped, func(p string) bool { return strings.HasPrefix(s, p) }) {
			continue
		}
		if m := builtRe.FindStringSubmatch(line); m != nil && m[2] == ctor && len(bound) == len(splitParams(m[3])) {
			b.put(name, breakNothing, i, i+1, m[1]+ctor+"{"+strings.Join(bound, ", ")+"}")
		}
		b.line(name, i, line)
	}
	if returns == "Bool" && code == 1 {
		for i := from + 1; i < to; i++ {
			line := stripComment(b.lines[i])
			s := strings.TrimSpace(line)
			if s != "" && !strings.HasPrefix(s, "Bool.not(") && !boolRe.MatchString(s) {
				b.put(name, breakCondition, i, i+1, "  Bool.not("+s+")")
			}
		}
	}
	b.arms(name, from, to)
}

// line adds the breakages inside one line of code.
func (b *breaker) line(name string, i int, l string) {
	swap := func(kind string, start, end int, with string) {
		b.put(name, kind, i, i+1, l[:start]+with+l[end:])
	}
	for _, m := range edgeRe.FindAllStringSubmatchIndex(l, -1) {
		swap(breakEdge, m[2], m[3], edgeSwap[l[m[2]:m[3]]])
	}
	for _, m := range andOrRe.FindAllStringSubmatchIndex(l, -1) {
		swap(breakAndOr, m[0], m[1], andOrSwap[l[m[2]:m[3]]])
		if args, end := callArgs(l, m[1]); len(args) == 2 {
			swap(breakDrop, m[0], end, args[0])
			swap(breakDrop, m[0], end, args[1])
		}
	}
	for _, m := range notRe.FindAllStringIndex(l, -1) {
		if args, end := callArgs(l, m[1]); len(args) == 1 {
			swap(breakCondition, m[0], end, args[0])
		}
	}
	for _, m := range pickRe.FindAllStringIndex(l, -1) {
		if args, end := callArgs(l, m[1]); len(args) == 4 {
			swap(breakCondition, m[0], end, "Bool.pick("+args[0]+", "+args[1]+", "+args[3]+", "+args[2]+")")
		}
	}
	for _, m := range equalRe.FindAllStringIndex(l, -1) {
		if _, end := callArgs(l, m[1]); end > 0 {
			swap(breakCondition, m[0], end, "Bool.not("+l[m[0]:end]+")")
		}
	}
	for _, m := range boolRe.FindAllStringSubmatchIndex(l, -1) {
		swap(breakBool, m[0], m[1], boolSwap[l[m[2]:m[3]]])
	}
}

// arms swaps the bodies of two case arms that follow each other in one match: the model then does the one thing where
// it must do the other. For the arms True{} and False{} this inverts the condition.
func (b *breaker) arms(name string, from, to int) {
	type arm struct{ indent, start, end int }
	var all []arm
	for i := from + 1; i < to; i++ {
		s := strings.TrimSpace(stripComment(b.lines[i]))
		if !strings.HasPrefix(s, "case ") || !strings.HasSuffix(s, ":") {
			continue
		}
		in := indentOf(b.lines[i])
		end := i + 1
		for end < to && (strings.TrimSpace(stripComment(b.lines[end])) == "" || indentOf(b.lines[end]) > in) {
			end++
		}
		all = append(all, arm{in, i + 1, end})
	}
	for k, a := range all {
		for _, n := range all[k+1:] {
			if n.indent < a.indent {
				break
			}
			if n.indent > a.indent {
				continue
			}
			if n.start-1 != a.end {
				break
			}
			first, second := b.lines[a.start:a.end], b.lines[n.start:n.end]
			with := append(append(append([]string{}, second...), b.lines[n.start-1]), first...)
			b.put(name, breakCondition, a.start, n.end, with...)
			break
		}
	}
}

// pick spreads the breakages over the kinds and over the defs, up to maxBreakages.
func (b *breaker) pick() []Breakage {
	total := 0
	for _, kind := range breakKinds {
		total += len(b.byKind[kind])
	}
	left := min(total, maxBreakages)
	quota := map[string]int{}
	for left > 0 {
		for _, kind := range breakKinds {
			if left > 0 && quota[kind] < len(b.byKind[kind]) {
				quota[kind]++
				left--
			}
		}
	}
	var out []Breakage
	for round := 0; len(out) < min(total, maxBreakages); round++ {
		for _, kind := range breakKinds {
			if n := quota[kind]; round < n {
				out = append(out, b.byKind[kind][round*len(b.byKind[kind])/n])
			}
		}
	}
	return out
}

// defSpan returns the first line of a def and the line after its last line, or -1.
func defSpan(lines []string, name string) (int, int) {
	start := regexp.MustCompile(`^def ` + regexp.QuoteMeta(name) + `\(`)
	from := slices.IndexFunc(lines, func(l string) bool { return start.MatchString(l) })
	if from < 0 {
		return -1, -1
	}
	to := from + 1
	for i := from + 1; i < len(lines); i++ {
		if strings.TrimSpace(stripComment(lines[i])) == "" {
			continue
		}
		if indentOf(lines[i]) == 0 {
			break
		}
		to = i + 1
	}
	return from, to
}

// callArgs splits the arguments of a call. from is the place after its open parenthesis. It returns the place after
// the closing one, or -1 when the call does not end on this line.
func callArgs(l string, from int) ([]string, int) {
	depth, start := 0, from
	var args []string
	for i := from; i < len(l); i++ {
		switch l[i] {
		case '(', '{', '[', '<':
			if l[i] == '<' && i+1 < len(l) && l[i+1] == '>' {
				i++ // the list operator <>
				continue
			}
			depth++
		case ')', '}', ']', '>':
			if l[i] == ')' && depth == 0 {
				return append(args, strings.TrimSpace(l[start:i])), i + 1
			}
			depth--
		case ',':
			if depth == 0 {
				args = append(args, strings.TrimSpace(l[start:i]))
				start = i + 1
			}
		}
	}
	return nil, -1
}

// plainNames reads the parts of a pattern, such as "a, +b". ok is false when a part is not a plain name.
func plainNames(s string) ([]string, bool) {
	var out []string
	for _, p := range strings.Split(s, ",") {
		p = strings.TrimSpace(p)
		if !plainNameRe.MatchString(p) || p == "_" {
			return nil, false
		}
		out = append(out, strings.TrimPrefix(p, "+"))
	}
	return out, true
}

// indentOf counts the spaces and tabs at the start of a line.
func indentOf(l string) int {
	return len(l) - len(strings.TrimLeft(l, " \t"))
}
