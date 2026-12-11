package drive

import (
	"reflect"
	"strings"
	"testing"
)

// TestReviewNames checks which repos the review reads again after a fix.
func TestReviewNames(t *testing.T) {
	names := []string{"fe", "be", "data"}
	prints := map[string]string{"fe": "1", "be": "2", "data": "3"}
	now := map[string]string{"fe": "1", "be": "9", "data": "3"}
	if got := reviewNames(names, prints, now, []string{"data/x.py:3|a bad line"}); !reflect.DeepEqual(got, []string{"be", "data"}) {
		t.Errorf("changed be and open must fix in data: got %v", got)
	}
	if got := reviewNames(names, prints, now, []string{"x.txt|change it"}); !reflect.DeepEqual(got, names) {
		t.Errorf("a must fix with no repo: got %v, want all", got)
	}
	if got := reviewNames(names, prints, prints, nil); !reflect.DeepEqual(got, names) {
		t.Errorf("nothing changed: got %v, want all", got)
	}
}

// TestCheckFailureFixGetsCheckOutput checks that the fix of a failed check gets the check output.
func TestCheckFailureFixGetsCheckOutput(t *testing.T) {
	e := newEnv(t, "auto")
	e.configWithCheck("true", "echo x.txt:1: bad line; exit 1")
	e.toReview()
	fix := e.ag.starts[len(e.ag.starts)-1]
	if fix.Node != "fix-tests" || !strings.Contains(fix.Task, "x.txt:1: bad line") {
		t.Fatalf("last start = %s, task lacks the check output:\n%s", fix.Node, fix.Task)
	}
}
