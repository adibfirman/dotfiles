package judge

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

// TestParseFactSourcesReadsEachForm checks each form of a source, as the specs of real runs write them.
func TestParseFactSourcesReadsEachForm(t *testing.T) {
	file := func(p string) FactSource { return FactSource{Kind: SourceFile, Text: p} }
	outside := func(s string) FactSource { return FactSource{Kind: SourceOutside, Text: s} }
	tests := []struct {
		name string
		text string
		want []FactSource
	}{
		{"code marks and line lists", " `src/a.ts:15-18`; src/b.ts:1972,1987", []FactSource{file("src/a.ts"), file("src/b.ts")}},
		{"more lines of one file and a note", "app/index.tsx:540, :671, :713 (r1-q2)", []FactSource{file("app/index.tsx")}},
		{"parentheses in a path and a path that starts with a dot", "app/(tabs)/home.tsx:3 and .github/workflows/ci.yml.", []FactSource{file("app/(tabs)/home.tsx"), file(".github/workflows/ci.yml")}},
		{"a file with no dot", "Makefile:3", []FactSource{file("Makefile")}},
		{"a commit, a ticket, a link, and the request", "commit 3f2a1bc; ticket TEST-571; https://example.com/a,b; request", []FactSource{{Kind: SourceCommit, Text: "3f2a1bc"}, outside("ticket TEST-571"), outside("https://example.com/a,b"), outside("request")}},
		{"outside takes the rest of the text", "src/a.ts:4; outside: request logs, service orders; one day", []FactSource{file("src/a.ts"), outside("request logs, service orders; one day")}},
		{"none with a reason", "none: searched the code and the docs.", []FactSource{{Kind: SourceNone, Text: "searched the code and the docs"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, problems := ParseFactSources(tt.text)
			if len(problems) != 0 {
				t.Fatalf("problems = %q, want none", problems)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("sources = %+v, want %+v", got, tt.want)
			}
		})
	}
}

// TestParseFactSourcesRefusesWhatItCannotRead checks that a part with no known form is a problem and is not left out.
func TestParseFactSourcesRefusesWhatItCannotRead(t *testing.T) {
	tests := []struct {
		name string
		text string
		want string
	}{
		{"a bare name next to a file", "src/a.ts, `CHARGE_TIMEOUT_MS`", `"CHARGE_TIMEOUT_MS" is not a source`},
		{"plain words", "request logs of the server", `"request logs of the server" is not a source`},
		{"an open parenthesis with no end", "a.go:1 (see b; c.go:2", `"a.go:1 (see b" is not a source`},
		{"line numbers with no file", ":671", `":671" is not a source`},
		{"none with no reason", "none", "`none` has no reason"},
		{"outside with no text", "outside:", "`outside:` does not say what the source is"},
		{"no text", "  ", "the REF is empty"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, problems := ParseFactSources(tt.text)
			if len(problems) != 1 || problems[0] != tt.want {
				t.Fatalf("problems = %q, want %q", problems, tt.want)
			}
		})
	}
}

// TestParseFactsReadsTheFacts checks the id forms, a fact on more than one line, more than one REF, and sub-headings.
func TestParseFactsReadsTheFacts(t *testing.T) {
	spec := "# S\n## Facts\nWhat we know:\n### app\n- F1. The guard is a state. REF: src/a.ts:1; REF: src/b.ts:2\n- **F2:** The retry\n  waits 2 seconds.\n  REF: https://example.com/retry\n\n### site\nF3: No limit is set. REF: none: searched the config\n## Rules\nR1: x\n"
	got, problems := ParseFacts(spec)
	if len(problems) != 0 {
		t.Fatalf("problems = %q, want none", problems)
	}
	want := []SpecFact{
		{ID: "F1", Text: "The guard is a state.", Sources: []FactSource{{Kind: SourceFile, Text: "src/a.ts"}, {Kind: SourceFile, Text: "src/b.ts"}}},
		{ID: "F2", Text: "The retry waits 2 seconds.", Sources: []FactSource{{Kind: SourceOutside, Text: "https://example.com/retry"}}},
		{ID: "F3", Text: "No limit is set.", Sources: []FactSource{{Kind: SourceNone, Text: "searched the config"}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("facts = %+v\nwant %+v", got, want)
	}
	for _, none := range []string{"## Facts\nnone\n", "## Facts\n- None.\n", "## Facts\n\n## Rules\n"} {
		if facts, problems := ParseFacts(none); len(facts) != 0 || len(problems) != 0 {
			t.Errorf("ParseFacts(%q) = %+v, %q; want no fact and no problem", none, facts, problems)
		}
	}
}

// TestParseFactsRefusesAFactItCannotRead checks each form of a facts section that the program refuses.
func TestParseFactsRefusesAFactItCannotRead(t *testing.T) {
	tests := []struct {
		name string
		spec string
		want string
	}{
		{"no section", "# S\n## Rules\nR1: x\n", "the spec has no ## Facts section"},
		{"no REF, as in an old spec", "## Facts\n- F1: The guard is a state. Source: `src/a.ts:1`\n", "fact F1 has no REF"},
		{"a source with no known form", "## Facts\n- F1: x. REF: some page\n", `fact F1: "some page" is not a source`},
		{"a list line with no id", "## Facts\n- The guard is a state (src/a.ts:1)\n", "a line of ## Facts has no id F<n>: - The guard is a state (src/a.ts:1)"},
		{"an id twice", "## Facts\n- F1: x. REF: a.go:1\n- F1: y. REF: b.go:1\n", "fact F1 is there twice"},
		{"text and no fact line", "## Facts\nThe guard is a state.\n", "## Facts has text and no line F<n>"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, problems := ParseFacts(tt.spec)
			if len(problems) != 1 || !strings.Contains(problems[0], tt.want) {
				t.Fatalf("problems = %q, want one with %q", problems, tt.want)
			}
		})
	}
}

// TestStricterLabel checks that the more strict label wins from both sides.
func TestStricterLabel(t *testing.T) {
	for _, tt := range [][3]string{
		{LabelOwn, LabelOutside, LabelOutside},
		{LabelOutside, LabelOwn, LabelOutside},
		{LabelUnknown, LabelOutside, LabelUnknown},
		{LabelOwn, LabelOwn, LabelOwn},
	} {
		if got := StricterLabel(tt[0], tt[1]); got != tt[2] {
			t.Errorf("StricterLabel(%s, %s) = %s, want %s", tt[0], tt[1], got, tt[2])
		}
	}
}

// TestParseRisksReadsAndRefuses checks the risk lines of laws.md.
func TestParseRisksReadsAndRefuses(t *testing.T) {
	got, problems := ParseRisks("## Laws\n- none\n\n## Risks\n- F7 | The list shows the older status\n")
	if len(problems) != 0 || !slices.Equal(got, []Item{{ID: "F7", Text: "The list shows the older status"}}) {
		t.Fatalf("risks = %+v, problems = %q", got, problems)
	}
	if got, problems := ParseRisks("## Laws\n- none\n"); len(got) != 0 || len(problems) != 0 {
		t.Fatalf("no section: risks = %+v, problems = %q, want neither", got, problems)
	}
	for _, bad := range []string{"R7 | a rule is no fact", "F7 |", "F7 the list is old"} {
		if _, problems := ParseRisks("## Risks\n- " + bad + "\n"); len(problems) != 1 || !strings.Contains(problems[0], "bad line under Risks: "+bad) {
			t.Errorf("ParseRisks(%q) problems = %q, want one bad line", bad, problems)
		}
	}
}

// TestParseRaisedReadsOnlyOwnFacts checks the raised facts of an audit output, and that the section must be there.
func TestParseRaisedReadsOnlyOwnFacts(t *testing.T) {
	own := []string{"F1", "F2"}
	got, problems := ParseRaised("## Findings\n- none\n\n## Raised facts\n- F2 | it is about the push server\n\nSUMMARY: x\nSTATUS: done\n", own)
	if len(problems) != 0 || !slices.Equal(got, []Item{{ID: "F2", Text: "it is about the push server"}}) {
		t.Fatalf("raised = %+v, problems = %q", got, problems)
	}
	if got, problems := ParseRaised("## Raised facts\n- none\n\nSTATUS: done\n", own); len(got) != 0 || len(problems) != 0 {
		t.Fatalf("none: raised = %+v, problems = %q, want neither", got, problems)
	}
	for text, want := range map[string]string{
		"## Findings\n- none\n":                    "the output has no ## Raised facts section",
		"## Raised facts\n\nSTATUS: done\n":        "## Raised facts has no line",
		"## Raised facts\n- F9 | a page says so\n": "F9 is no fact with the label own",
	} {
		if _, problems := ParseRaised(text, own); len(problems) != 1 || !strings.Contains(problems[0], want) {
			t.Errorf("ParseRaised(%q) problems = %q, want one with %q", text, problems, want)
		}
	}
}

// TestAcceptedRisksInTheSpec checks that the risks go into the spec after the decisions, that writing them twice
// changes nothing, that another line of the section stays, and that a section with no line goes away.
func TestAcceptedRisksInTheSpec(t *testing.T) {
	spec := "# S\n## Decisions\nD1: x\n## Out of scope\nnone\n"
	risk := Item{ID: "F7", Text: "The list shows `old`"}
	with := WithAcceptedRisks(spec, []Item{risk})
	want := "# S\n## Decisions\nD1: x\n\n## Accepted risks\n\n- F7: The list shows `old`\n\n## Out of scope\nnone\n"
	if with != want {
		t.Fatalf("spec = %q\nwant %q", with, want)
	}
	if again := WithAcceptedRisks(with, []Item{risk}); again != with {
		t.Fatalf("the second write changed the spec:\n%q", again)
	}
	if open := OpenRisks(with, []Item{risk}); len(open) != 0 {
		t.Fatalf("open risks = %+v, want none for an accepted risk", open)
	}
	changed := Item{ID: "F7", Text: "The list shows nothing"}
	if open := OpenRisks(with, []Item{changed}); !slices.Equal(open, []Item{changed}) {
		t.Fatalf("open risks = %+v, want the risk with the changed text", open)
	}
	other := strings.Replace(with, "- F7: The list shows `old`", "- A1: another risk\n- F7: The list shows `old`", 1)
	if got := WithAcceptedRisks(other, nil); !strings.Contains(got, "- A1: another risk") || strings.Contains(got, "F7") {
		t.Fatalf("the spec lost another line, or kept F7:\n%s", got)
	}
	if got := WithAcceptedRisks(with, nil); strings.Contains(got, "Accepted risks") {
		t.Fatalf("the empty section stayed:\n%s", got)
	}
}
