package tasks

import (
	"strings"
	"testing"
)

// TestQuestionsChoiceSentenceByMode checks that the questions task says who handles the choice questions in
// the mode of the run: the explore node decides them in mode auto, and asks the user them in mode me.
func TestQuestionsChoiceSentenceByMode(t *testing.T) {
	cases := []struct {
		mode string
		want string
		not  string
	}{
		{"auto", "The explore node decides the choice questions.", "asks the user"},
		{"me", "The explore node sends the choice questions to the user.", "decides the choice questions"},
	}
	for _, c := range cases {
		got := Questions(QuestionsInput{Mode: c.mode, QuestionsPath: "q.md", OutputPath: "out.md"})
		if !strings.Contains(got, c.want) {
			t.Errorf("mode %s: task lacks %q", c.mode, c.want)
		}
		if strings.Contains(got, c.not) {
			t.Errorf("mode %s: task has %q", c.mode, c.not)
		}
	}
}
