package store

import (
	"path/filepath"
	"testing"
)

// TestExplorePaths checks the files of the EXPLORE step: questions, facts, answers, and the tests output.
func TestExplorePaths(t *testing.T) {
	run := Run{Dir: "/runs/abc"}
	cases := []struct {
		name string
		got  string
		want string
	}{
		{"explore folder", run.ExploreDir(), "/runs/abc/explore"},
		{"questions of round 1", run.QuestionsPath(1), "/runs/abc/explore/questions-r1.md"},
		{"questions of round 2", run.QuestionsPath(2), "/runs/abc/explore/questions-r2.md"},
		{"fact of round 1, question 3", run.FactPath(1, 3), "/runs/abc/explore/facts/r1-q3.md"},
		{"fact of round 2, question 1", run.FactPath(2, 1), "/runs/abc/explore/facts/r2-q1.md"},
		{"answers file", run.AnswersPath(), "/runs/abc/explore/answers.md"},
		{"tests output of round 1", run.TestsOutPath(1), "/runs/abc/rounds/001/out/tests.md"},
		{"tests output of round 12", run.TestsOutPath(12), "/runs/abc/rounds/012/out/tests.md"},
	}
	for _, c := range cases {
		if c.got != filepath.FromSlash(c.want) {
			t.Errorf("%s: got %q, want %q", c.name, c.got, c.want)
		}
	}
}

// TestNewNodeKinds checks the kind names that the graph and run.json use.
func TestNewNodeKinds(t *testing.T) {
	if KindQuestions != "questions" {
		t.Errorf("KindQuestions = %q, want questions", KindQuestions)
	}
	if KindFact != "fact" {
		t.Errorf("KindFact = %q, want fact", KindFact)
	}
}
