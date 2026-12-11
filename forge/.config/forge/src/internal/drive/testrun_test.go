package drive

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// TestTestFiles checks that the test command gets only test files and .go files.
func TestTestFiles(t *testing.T) {
	in := []string{"src/a.ts", "src/a.test.ts", "web/b.spec.tsx", "package.json", "messages/default.json", "app/x.go", "app/x_test.go", "go.sum", "py/test_a.py", "py/b_test.py", "py/c.py", "tests/conftest.py", "src/__tests__/__api_mocks__/h.ts", "src/__tests__/data.json", "vitest.config.ts"}
	want := []string{"src/a.test.ts", "web/b.spec.tsx", "app/x.go", "app/x_test.go", "py/test_a.py", "py/b_test.py", "tests/conftest.py", "src/__tests__/__api_mocks__/h.ts"}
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
