package tasks

import (
	"strings"
	"testing"
)

// TestWithLessons checks that the lessons come after the task text, and that empty lessons change nothing.
func TestWithLessons(t *testing.T) {
	if got := WithLessons("# Task\n", " \n"); got != "# Task\n" {
		t.Errorf("empty lessons changed the task: %q", got)
	}
	got := WithLessons("# Task\n", "- Run the unit tests first.\n")
	if !strings.HasPrefix(got, "# Task\n\n## Lessons of this workspace\n") || !strings.HasSuffix(got, "\n\n- Run the unit tests first.\n") {
		t.Errorf("task with lessons = %q", got)
	}
}
