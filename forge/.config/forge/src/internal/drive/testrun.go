package drive

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"forge/internal/judge"
	"forge/internal/store"
)

// existingFiles returns the files of the list that exist in the worktree. A deleted file has no test.
func existingFiles(worktree string, files []string) []string {
	var out []string
	for _, f := range files {
		if _, err := os.Stat(filepath.Join(worktree, f)); err == nil {
			out = append(out, f)
		}
	}
	return out
}

// testFileRe matches the name of a test file, such as a.test.ts, a.spec.tsx, a_test.go, a_test.py, or test_a.py.
var testFileRe = regexp.MustCompile(`\.(test|spec)\.[cm]?[jt]sx?$|_test\.(go|py)$|^test_.*\.py$`)

// codeFileRe matches a file of code that a test tool can run.
var codeFileRe = regexp.MustCompile(`\.([cm]?[jt]sx?|py)$`)

// testDirs are folders whose code files are tests.
var testDirs = map[string]bool{"__tests__": true, "tests": true, "test": true}

// isTestFile reports whether a file is a test file: by its name, or as a code file in a test folder.
func isTestFile(f string) bool {
	if testFileRe.MatchString(filepath.Base(f)) {
		return true
	}
	if !codeFileRe.MatchString(f) {
		return false
	}
	for _, part := range strings.Split(filepath.ToSlash(filepath.Dir(f)), "/") {
		if testDirs[part] {
			return true
		}
	}
	return false
}

// testFiles returns the files that the test command gets: the test files of the list, and each .go file, whose
// package the test command runs. Another source file is left out: only the test files of the round run.
func testFiles(files []string) []string {
	var out []string
	for _, f := range files {
		if strings.HasSuffix(f, ".go") || isTestFile(f) {
			out = append(out, f)
		}
	}
	return out
}

// commandCache holds the test commands that ran in a round, by kind, repo, and files. A command that was refused or
// could not start is not kept, so the coordinator is asked again for it.
type commandCache map[string]string

// commandsPath returns commands.json of round n.
func commandsPath(run store.Run, n int) string {
	return filepath.Join(run.RoundDir(n), "commands.json")
}

// cacheKey returns the key of a command: the kind, the repo, and a hash of the sorted files.
func cacheKey(kind, repo string, files []string) string {
	sorted := append([]string(nil), files...)
	sort.Strings(sorted)
	h := sha256.Sum256([]byte(strings.Join(sorted, "\n")))
	return kind + "|" + repo + "|" + hex.EncodeToString(h[:8])
}

// loadCommandCache reads commands.json of round n. A missing file is an empty cache.
func loadCommandCache(run store.Run, n int) (commandCache, error) {
	text, err := readOptional(commandsPath(run, n))
	if err != nil {
		return nil, err
	}
	c := commandCache{}
	if text == "" {
		return c, nil
	}
	if err := json.Unmarshal([]byte(text), &c); err != nil {
		return nil, fmt.Errorf("parse commands.json of round %d: %w", n, err)
	}
	return c, nil
}

// saveCommandCache writes commands.json of round n.
func saveCommandCache(run store.Run, n int, c commandCache) error {
	return writeJSON(commandsPath(run, n), c)
}

// missingWords are the texts of a shell or a runner that could not start a program.
var missingWords = []string{"command not found", "executable file not found"}

// commandMissing reports whether the last lines of an output show that a program of the command could not start.
// That is a fault of the command, not of the code, so no fix node gets it.
func commandMissing(output string) bool {
	tail := strings.ToLower(judge.Tail(output, 20))
	for _, w := range missingWords {
		if strings.Contains(tail, w) {
			return true
		}
	}
	return false
}

// conformPrint returns a hash of what the fingerprint of a worktree does not cover: the tables of the run and the
// conformance tests of the repo, which git ignores.
func conformPrint(run store.Run, n int, rp store.Repo) (string, error) {
	h := sha256.New()
	tables, err := filepath.Glob(filepath.Join(run.Dir, "laws", "tables", "*.json"))
	if err != nil {
		return "", err
	}
	sort.Strings(tables)
	for _, f := range tables {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		fmt.Fprintf(h, "table %s\n", filepath.Base(f))
		h.Write(data)
	}
	hidden, err := repoConformTests(run, n, rp.Name)
	if err != nil {
		return "", err
	}
	sort.Strings(hidden)
	for _, f := range hidden {
		data, err := os.ReadFile(filepath.Join(rp.Worktree, f))
		if err != nil {
			continue
		}
		fmt.Fprintf(h, "test %s\n", f)
		h.Write(data)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
