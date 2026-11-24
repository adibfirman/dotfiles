package judge

import (
	"reflect"
	"testing"
)

func TestParseQuestions(t *testing.T) {
	tests := []struct {
		name     string
		text     string
		want     []Question
		wantProb string
	}{
		{
			name: "plain fact and choice lines",
			text: "Q1 [fact]: Where is the login check?\nQ2 [choice]: Do we keep the old flow?\n",
			want: []Question{
				{N: 1, Kind: "fact", Text: "Where is the login check?"},
				{N: 2, Kind: "choice", Text: "Do we keep the old flow?"},
			},
		},
		{
			name: "list mark, bold marks, and kind in capitals",
			text: "- **Q3 [FACT]:** Does `user_store.go` cache rows?\n* **Q4** [Choice]: Who signs off?\n1. Q5 [fact]: Which table holds it?\n",
			want: []Question{
				{N: 3, Kind: "fact", Text: "Does `user_store.go` cache rows?"},
				{N: 4, Kind: "choice", Text: "Who signs off?"},
				{N: 5, Kind: "fact", Text: "Which table holds it?"},
			},
		},
		{
			name: "fenced lines do not count",
			text: "```\nQ1 [fact]: not a question\n```\nQ2 [fact]: a real one\n",
			want: []Question{{N: 2, Kind: "fact", Text: "a real one"}},
		},
		{
			name: "no question is allowed",
			text: "There are no open questions.\n",
			want: nil,
		},
		{
			name:     "duplicate number",
			text:     "Q1 [fact]: one\nQ1 [choice]: two\n",
			want:     []Question{{N: 1, Kind: "fact", Text: "one"}},
			wantProb: "duplicate question Q1",
		},
		{
			name:     "line with no valid kind",
			text:     "Q1: no kind here\n",
			wantProb: "bad question line",
		},
		{
			name:     "unknown kind",
			text:     "Q1 [maybe]: what\n",
			wantProb: "question Q1 has kind \"maybe\"",
		},
		{
			name:     "empty text",
			text:     "Q1 [fact]:   \n",
			wantProb: "question Q1 has no text",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, problems := ParseQuestions(tt.text)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("questions = %+v, want %+v", got, tt.want)
			}
			if tt.wantProb == "" && len(problems) != 0 {
				t.Errorf("problems = %q, want none", problems)
			}
			if tt.wantProb != "" && !containsProblem(problems, tt.wantProb) {
				t.Errorf("problems = %q, want one with %q", problems, tt.wantProb)
			}
		})
	}
}

func TestParseFact(t *testing.T) {
	t.Run("answer and two refs", func(t *testing.T) {
		text := "ANSWER: The login check runs in `auth.go`.\nREF: internal/auth/auth.go:42\nREF: docs/login.md\n\n## Detail\nSome text.\n"
		f, problems := ParseFact(text)
		if len(problems) != 0 {
			t.Fatalf("problems = %q, want none", problems)
		}
		if f.Answer != "The login check runs in `auth.go`" {
			t.Errorf("Answer = %q", f.Answer)
		}
		if want := []string{"internal/auth/auth.go:42", "docs/login.md"}; !reflect.DeepEqual(f.Refs, want) {
			t.Errorf("Refs = %q, want %q", f.Refs, want)
		}
	})
	t.Run("none ref with a reason is accepted", func(t *testing.T) {
		_, problems := ParseFact("ANSWER: Nothing sets it.\nREF: none: no code path writes it\n")
		if len(problems) != 0 {
			t.Errorf("problems = %q, want none", problems)
		}
	})
	t.Run("no ANSWER", func(t *testing.T) {
		_, problems := ParseFact("REF: a.go:1\n")
		if !containsProblem(problems, "no ANSWER") {
			t.Errorf("problems = %q, want the ANSWER problem", problems)
		}
	})
	t.Run("no REF", func(t *testing.T) {
		_, problems := ParseFact("ANSWER: It is done.\n")
		if !containsProblem(problems, "no REF") {
			t.Errorf("problems = %q, want the REF problem", problems)
		}
	})
	t.Run("labels in a fence do not count", func(t *testing.T) {
		_, problems := ParseFact("ANSWER: It is done.\n```\nREF: fake.go:1\n```\n")
		if !containsProblem(problems, "no REF") {
			t.Errorf("problems = %q, want the REF problem", problems)
		}
	})
}

func TestWantsMoreFacts(t *testing.T) {
	tests := []struct {
		name string
		text string
		want bool
	}{
		{name: "plain line", text: "The questions need more facts.\nMORE: facts\n", want: true},
		{name: "any case", text: "more: FACTS\n", want: true},
		{name: "list mark", text: "- MORE: facts\n", want: true},
		{name: "other value", text: "MORE: questions\n", want: false},
		{name: "in a fence", text: "```\nMORE: facts\n```\n", want: false},
		{name: "no line", text: "SPEC.md is written.\n", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := WantsMoreFacts(tt.text); got != tt.want {
				t.Errorf("WantsMoreFacts = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestShortTitle(t *testing.T) {
	tests := []struct {
		name     string
		text     string
		maxWords int
		want     string
	}{
		{name: "short text kept whole", text: "Where is it?", maxWords: 10, want: "Where is it?"},
		{name: "cut with an ellipsis", text: "one two three four five", maxWords: 3, want: "one two three …"},
		{name: "spaces collapsed", text: "  alpha   beta  ", maxWords: 10, want: "alpha beta"},
		{name: "backticks kept", text: "Does `user_store.go` cache rows for the very long list today", maxWords: 4, want: "Does `user_store.go` cache rows …"},
		{name: "zero words gives empty", text: "one two", maxWords: 0, want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ShortTitle(tt.text, tt.maxWords); got != tt.want {
				t.Errorf("ShortTitle = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestParseReviewSkills(t *testing.T) {
	t.Run("skills are split and lower-cased", func(t *testing.T) {
		r, problems := ParseReview("VERDICT: pass\nCOMPARE: match\nSKILLS: Code-Review, Brainstorming\n")
		if len(problems) != 0 {
			t.Fatalf("problems = %q, want none", problems)
		}
		if want := []string{"code-review", "brainstorming"}; !reflect.DeepEqual(r.Skills, want) {
			t.Errorf("Skills = %q, want %q", r.Skills, want)
		}
	})
	t.Run("no SKILLS line is not a ParseReview problem", func(t *testing.T) {
		r, problems := ParseReview("VERDICT: pass\nCOMPARE: match\n")
		if len(problems) != 0 || r.Skills != nil {
			t.Errorf("problems = %q, Skills = %q; want none and nil", problems, r.Skills)
		}
	})
}

func TestSkillProblems(t *testing.T) {
	tests := []struct {
		name     string
		text     string
		wantProb string
	}{
		{name: "code-review named", text: "VERDICT: pass\nSKILLS: technical, code-review\n"},
		{name: "no SKILLS line", text: "VERDICT: pass\n", wantProb: "the review has no SKILLS line"},
		{name: "SKILLS without code-review", text: "VERDICT: pass\nSKILLS: brainstorming\n", wantProb: "SKILLS must name code-review"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			problems := SkillProblems(tt.text)
			if tt.wantProb == "" && len(problems) != 0 {
				t.Errorf("problems = %q, want none", problems)
			}
			if tt.wantProb != "" && !containsProblem(problems, tt.wantProb) {
				t.Errorf("problems = %q, want one with %q", problems, tt.wantProb)
			}
		})
	}
}
