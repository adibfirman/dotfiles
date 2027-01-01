package gitx

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestIgnoredFollowsTheIgnoreRulesOfTheRepo checks that Ignored says yes for a path that an ignore rule matches,
// also when the file is not there yet, and no for a path that no rule matches.
func TestIgnoredFollowsTheIgnoreRulesOfTheRepo(t *testing.T) {
	dir := newRepo(t)
	writeFile(t, dir, ".git/info/exclude", "*forgeconf*\n")
	hidden, err := Ignored(dir, "pkg/cancel_forgeconf_test.go")
	if err != nil || !hidden {
		t.Fatalf("Ignored(pkg/cancel_forgeconf_test.go) = %v, %v; want true", hidden, err)
	}
	seen, err := Ignored(dir, "pkg/cancel_test.go")
	if err != nil || seen {
		t.Fatalf("Ignored(pkg/cancel_test.go) = %v, %v; want false", seen, err)
	}
}

// TestRunTestsGivesItsExtraVariablesToTheCommand checks that the test command gets each extra variable of the
// caller. The driver gives the run folder as FORGE_RUN this way, and a conformance test reads its table from there.
func TestRunTestsGivesItsExtraVariablesToTheCommand(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "out", "tests.log")
	ok, err := RunTests(dir, `echo "run=$FORGE_RUN="`, os.Getenv("PATH"), out, time.Minute, "FORGE_RUN=/runs/test-1")
	if err != nil || !ok {
		t.Fatalf("RunTests = %v, %v; want a passed run", ok, err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "run=/runs/test-1=") {
		t.Fatalf("the output is %q, want the run folder in FORGE_RUN", data)
	}
}
