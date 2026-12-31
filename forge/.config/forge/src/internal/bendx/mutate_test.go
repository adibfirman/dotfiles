package bendx

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// breakModelText has one def for each kind of breakage, and the def other that no test names.
const breakModelText = `import Base

type State is Data:
  State{open: Bool, count: Nat}

# The cap: at most 3, and only while open.
def can_add(open: Bool, count: Nat) -> Bool:
  Bool.and(open, Bool.not(Nat.is_ge(count, 3n)))

def add(s: State) -> State:
  match s:
    # a closed state stays
    case State{False{}, count}:
      State{False{}, count}
    case State{open, count}:
      State{open, 1n+count}

def pick(c: Bool, a: Nat, b: Nat) -> Nat:
  Bool.pick(Nat, c, a, b)

def label(on: Bool) -> Nat:
  match on:
    case True{}:
      1n
    case False{}:
      2n

def other(on: Bool) -> Bool:
  Bool.not(on)
`

// changesOf returns "kind: new line" for each breakage, in a fixed order. A breakage of more than one line gives its
// first changed line.
func changesOf(t *testing.T, all []Breakage) []string {
	t.Helper()
	old := strings.Split(breakModelText, "\n")
	var out []string
	for _, b := range all {
		line := strings.Split(b.Model, "\n")[b.Line-1]
		if b.Model == breakModelText || line == old[b.Line-1] {
			t.Errorf("%s: line %d is the same as before: %q", b, b.Line, line)
		}
		out = append(out, b.Kind+": "+strings.TrimSpace(line))
	}
	slices.Sort(out)
	return out
}

// TestBreakagesMakesEachKind checks the changes that the program makes in each form of a condition.
func TestBreakagesMakesEachKind(t *testing.T) {
	tests := map[string][]string{
		"can_add": {
			"a condition is inverted: Bool.and(open, Nat.is_ge(count, 3n))",
			"a condition is inverted: Bool.not(Bool.and(open, Bool.not(Nat.is_ge(count, 3n))))",
			"and and or are swapped: Bool.or(open, Bool.not(Nat.is_ge(count, 3n)))",
			"one condition is dropped: Bool.not(Nat.is_ge(count, 3n))",
			"the edge of a compare moves: Bool.and(open, Bool.not(Nat.is_gt(count, 3n)))",
			// This is also the model without the second condition: each model is there once.
			"the operation does nothing: open",
		},
		"add": {
			"True and False are swapped: State{True{}, count}",
			"a condition is inverted: State{open, 1n+count}",
			"the operation does nothing: State{open, count}",
			"the operation does nothing: s",
		},
		"pick": {
			"a condition is inverted: Bool.pick(Nat, c, b, a)",
			"the operation does nothing: a",
		},
		"label": {"a condition is inverted: 2n"},
	}
	for def, want := range tests {
		t.Run(def, func(t *testing.T) {
			slices.Sort(want)
			if got := changesOf(t, Breakages(breakModelText, []string{def})); !slices.Equal(got, want) {
				t.Fatalf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
		})
	}
	if got := Breakages(breakModelText, []string{"missing"}); len(got) != 0 {
		t.Fatalf("a def that is not in the model gives %v", got)
	}
}

// TestBreakagesAreSpread checks that one long def cannot use up the limit: each kind and each def gets its share.
func TestBreakagesAreSpread(t *testing.T) {
	var model strings.Builder
	model.WriteString("import Base\n\ndef long(a: Bool) -> Nat:\n  match a:\n")
	for i := range 60 {
		fmt.Fprintf(&model, "    case True{} %dn:\n      f(True{}, %dn)\n", i, i)
	}
	model.WriteString("\ndef short(a: Nat) -> Bool:\n  Nat.is_ge(a, 3n)\n")
	all := Breakages(model.String(), []string{"long", "short"})
	if len(all) != maxBreakages {
		t.Fatalf("got %d breakages, want %d", len(all), maxBreakages)
	}
	if !slices.ContainsFunc(all[:2*len(breakKinds)], func(b Breakage) bool { return b.Kind == breakEdge && b.Def == "short" }) {
		t.Fatalf("the edge of the short def is not among the first breakages: %v", all[:2*len(breakKinds)])
	}
}
