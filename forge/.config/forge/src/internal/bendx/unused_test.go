package bendx

import (
	"slices"
	"strings"
	"testing"
)

// unusedModel has a frame that reaches cancel, a helper whose name starts with the name of another def, and 3 defs that
// no event reaches.
const unusedModel = `import Base

type Ev is Data:
  Cancel{}

def init() -> U32:
  0

# Operation: cancel.
def cancel(s: U32) -> U32:
  cancelled(s)

def cancelled(s: U32) -> U32:
  1

def step(s: U32, e: Ev) -> U32:
  cancel(s)

def run(es: List<Ev>, s: U32) -> U32:
  s

# The badge reads
# the status.
def badge(s: U32) -> Bool:
  # badge calls look and total in this comment only
  badge.go(s)

def badge.go(s: U32) -> Bool:
  True{}

def look(s: U32) -> Bool:
  badge.go(s)

def total(s: U32) -> U32:
  s
`

// TestUnusedDefs checks what keeps a def: a law, a def that a law uses, an event, and the list of the caller.
func TestUnusedDefs(t *testing.T) {
	tests := []struct {
		name  string
		texts []string
		keep  map[string]bool
		want  []string
	}{
		{name: "the events keep their operations and helpers", texts: []string{"law x:\n  {M.run(es, M.init()) == 1 : U32}"}, want: []string{"badge", "badge.go", "look", "total"}},
		{name: "a law keeps the helper of its def, and not a def with a longer name", texts: []string{"M.look(s)"}, want: []string{"badge", "total"}},
		{name: "a comment of the model keeps nothing", texts: []string{"M.badge(s)"}, want: []string{"look", "total"}},
		{name: "a def with a table stays", keep: map[string]bool{"total": true}, want: []string{"badge", "badge.go", "look"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := UnusedDefs(unusedModel, tt.texts, tt.keep); !slices.Equal(got, tt.want) {
				t.Errorf("unused = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestDropDefs checks that a def leaves with its comment, and that a def with a longer name stays.
func TestDropDefs(t *testing.T) {
	got := DropDefs(unusedModel, []string{"badge", "total"})
	want := strings.Replace(unusedModel, "# The badge reads\n# the status.\ndef badge(s: U32) -> Bool:\n  # badge calls look and total in this comment only\n  badge.go(s)\n\n", "", 1)
	want = strings.Replace(want, "\ndef total(s: U32) -> U32:\n  s\n", "", 1)
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}
