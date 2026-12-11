package drive

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// TestTestFiles checks that manifests, lock files, and *.config.* files are not given to the test command.
func TestTestFiles(t *testing.T) {
	in := []string{"src/a.ts", "package.json", "web/package-lock.json", "next.config.mjs", "go.sum", "app/x_test.go", "uv.lock", "src/user.config.service.ts"}
	want := []string{"src/a.ts", "app/x_test.go", "src/user.config.service.ts"}
	if got := testFiles(in); !reflect.DeepEqual(got, want) {
		t.Errorf("testFiles = %v, want %v", got, want)
	}
}

// TestExistingFiles checks that a deleted file is left out.
func TestExistingFiles(t *testing.T) {
	wt := t.TempDir()
	if err := os.WriteFile(filepath.Join(wt, "a.go"), []byte("package a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := existingFiles(wt, []string{"a.go", "gone.go"}); !reflect.DeepEqual(got, []string{"a.go"}) {
		t.Errorf("existingFiles = %v", got)
	}
}

// TestCommandMissing checks the texts of a program that could not start.
func TestCommandMissing(t *testing.T) {
	if !commandMissing("collecting\n/bin/sh: pytest: command not found\n") {
		t.Error("bare pytest not found: want true")
	}
	if commandMissing("FAILED tests/test_a.py::test_x - assert 1 == 2\n") {
		t.Error("a real test failure: want false")
	}
}

// TestOnlyBaseline checks when a failed check counts as old errors: only when it names file locations and none of
// them is a checked file.
func TestOnlyBaseline(t *testing.T) {
	files := []string{"web/src/a.ts"}
	if !onlyBaseline("src/old.ts(3,1): error TS2322", files) {
		t.Error("error only in an old file: want true")
	}
	if onlyBaseline("web/src/a.ts(3,1): error TS2322", files) {
		t.Error("error in a checked file: want false")
	}
	if onlyBaseline("src/a.ts(3,5): error TS2322", files) {
		t.Error("a tool in a sub folder names the end part of the path: want false")
	}
	if onlyBaseline("forge: the command timed out after 30m0s", files) {
		t.Error("a timeout with no file location: want false")
	}
	if onlyBaseline("error: The lockfile at `uv.lock` needs to be updated", files) {
		t.Error("a lock check with no file location: want false")
	}
	if onlyBaseline("x.go:1: bad", nil) {
		t.Error("no files: want false")
	}
}

// TestCommandCache checks that a saved command is found again with the files in any order.
func TestCommandCache(t *testing.T) {
	e := newEnv(t, "auto")
	if err := os.MkdirAll(e.run.RoundDir(1), 0o755); err != nil {
		t.Fatal(err)
	}
	c := commandCache{cacheKey("test", "app", []string{"b.go", "a.go"}): "go test ./a"}
	if err := saveCommandCache(e.run, 1, c); err != nil {
		t.Fatal(err)
	}
	got, err := loadCommandCache(e.run, 1)
	if err != nil {
		t.Fatal(err)
	}
	if got[cacheKey("test", "app", []string{"a.go", "b.go"})] != "go test ./a" {
		t.Errorf("cache = %v", got)
	}
}

// TestCheckCommandForConfig checks that the config check command of the user wins.
func TestCheckCommandForConfig(t *testing.T) {
	e := newEnv(t, "auto")
	rp := e.run.Repos[0]
	dir := filepath.Join(e.run.Main, ".forge")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"check": {"command": "make lint"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, why := checkCommandFor(e.run, e.d, 1, rp, []string{"a.go"}); got != "make lint" {
		t.Errorf("checkCommandFor = %q (%s), want the config command", got, why)
	}
}
