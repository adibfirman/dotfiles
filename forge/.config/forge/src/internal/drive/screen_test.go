package drive

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestLastScreen checks that the newest screen of the asked try is read, and that a try with no screen gives "".
func TestLastScreen(t *testing.T) {
	e := newEnv(t, "auto")
	dir := e.run.SpawnDir(1)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"plan-t2-100.screen.txt": "old screen\n",
		"plan-t2-200.screen.txt": "line\nUsage limit reached · continuing automatically at 6pm\n",
		"plan-t1-300.screen.txt": "try one\n",
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got := lastScreen(e.run, 1, "plan", 2); !strings.HasSuffix(got, "Usage limit reached · continuing automatically at 6pm") || strings.Contains(got, "old screen") {
		t.Errorf("lastScreen try 2 = %q", got)
	}
	if got := lastScreen(e.run, 1, "plan", 3); got != "" {
		t.Errorf("lastScreen try 3 = %q, want empty", got)
	}
}
