package drive

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"forge/internal/coord"
	"forge/internal/gitx"
	"forge/internal/judge"
	"forge/internal/store"
)

// manifestFiles are the package manifests and the lock files. Given to a tool that finds the tests of a file, such a
// file makes it run every test, so the test command does not get it. The check command gets it for the lock check.
var manifestFiles = map[string]bool{
	"package.json": true, "package-lock.json": true, "pnpm-lock.yaml": true, "yarn.lock": true,
	"bun.lock": true, "bun.lockb": true, "go.mod": true, "go.sum": true, "pyproject.toml": true,
	"uv.lock": true, "poetry.lock": true, "Cargo.toml": true, "Cargo.lock": true,
}

// existingFiles returns the files of the list that exist in the worktree. A deleted file has no test and no check.
func existingFiles(worktree string, files []string) []string {
	var out []string
	for _, f := range files {
		if _, err := os.Stat(filepath.Join(worktree, f)); err == nil {
			out = append(out, f)
		}
	}
	return out
}

// configFileRe matches the name of a tool config file, such as next.config.mjs or vitest.config.ts.
var configFileRe = regexp.MustCompile(`^[^.]+\.config\.(js|mjs|cjs|ts|mts|cts|json)$`)

// messageDirs are the folders of the message files of an app, such as messages/default.json. Many tests load such a
// file, so a tool that finds the tests of a file would run most of them.
var messageDirs = map[string]bool{"messages": true, "locales": true, "i18n": true}

// messageFile reports whether a file is a .json file in a message folder.
func messageFile(f string) bool {
	if filepath.Ext(f) != ".json" {
		return false
	}
	for _, part := range strings.Split(filepath.ToSlash(filepath.Dir(f)), "/") {
		if messageDirs[part] {
			return true
		}
	}
	return false
}

// testFiles returns the files that the test command gets: no manifest, no lock file, no tool config file, and no
// message file.
func testFiles(files []string) []string {
	var out []string
	for _, f := range files {
		base := filepath.Base(f)
		if manifestFiles[base] || configFileRe.MatchString(base) || messageFile(f) {
			continue
		}
		out = append(out, f)
	}
	return out
}

// commandCache holds the test and the check commands that ran in a round, by kind, repo, and files. A command that
// was refused or could not start is not kept, so the coordinator is asked again for it.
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

// locationRe matches a file location in a tool output, such as src/a.ts(3,5) or app/x.go:12.
var locationRe = regexp.MustCompile(`[\w./-]+\.\w+(?::\d+|\(\d+)`)

// stylishFileRe matches a file line of the eslint stylish output: a path alone on its line.
var stylishFileRe = regexp.MustCompile(`^\S+\.\w+$`)

// stylishItemRe matches an item line of the eslint stylish output: an indented line:column, then the message.
var stylishItemRe = regexp.MustCompile(`^\s+(\d+):(\d+)\s+(.*)$`)

// stylishLines rewrites the eslint stylish output, where a file path stands alone above its items, into one line
// per item that starts with path:line:column. Other lines stay as they are. A blank line ends the items of a file.
func stylishLines(output string) string {
	var b strings.Builder
	file := ""
	for _, line := range strings.Split(output, "\n") {
		switch {
		case stylishFileRe.MatchString(line):
			file = line
		case file != "" && stylishItemRe.MatchString(line):
			m := stylishItemRe.FindStringSubmatch(line)
			fmt.Fprintf(&b, "%s:%s:%s %s\n", file, m[1], m[2], m[3])
			continue
		case strings.TrimSpace(line) == "":
			file = ""
		}
		b.WriteString(line)
		b.WriteString("\n")
	}
	return b.String()
}

// onlyBaseline reports whether a failed check names file locations, and none of them is a checked file. Such errors
// were in the repo before the round, so the check counts as passed with a note. An output with no file location (a
// timeout, a crash, a lock check) is a real failure, and so is an empty list of files. A checked file matches by its
// path or any end part of it, down to its base name, so a tool that runs in a sub folder still matches.
// An eslint stylish output is first rewritten to one path:line:column line per item.
func onlyBaseline(output string, files []string) bool {
	output = stylishLines(output)
	if len(files) == 0 || !locationRe.MatchString(output) {
		return false
	}
	for _, f := range files {
		parts := strings.Split(filepath.ToSlash(f), "/")
		for i := range parts {
			if strings.Contains(output, strings.Join(parts[i:], "/")) {
				return false
			}
		}
	}
	return true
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

// checkPath returns the output file of the check of one repo in round n, next to the output of its tests.
func checkPath(run store.Run, n int, repo string) string {
	return strings.TrimSuffix(run.TestsPath(n, repo), ".txt") + ".check.txt"
}

// checkCommandFor returns the check command of one repo: the config command when the user set one, else the
// coordinator's command for the changed files. A refused answer goes back to the coordinator once, with the reason.
// It returns "" and the reason when the repo gets no check.
func checkCommandFor(run store.Run, d *Deps, n int, rp store.Repo, changed []string) (string, string) {
	if cmd := gitx.ConfigCheckCommand(run.Main, rp.Folder()); cmd != "" {
		return cmd, ""
	}
	ask := coord.CommandInput{Kind: "check", Repo: rp.Name, Worktree: rp.Worktree, PlanPath: newestPlan(run, n), Changed: changed}
	for try := 1; try <= commandAsks; try++ {
		answer := d.Coord.Command(context.Background(), ask)
		if answer.Fallback || answer.Command == "" {
			return "", "no check command: " + orNone(answer.Reason)
		}
		why := commandRefusal(run, d, rp, answer.Command)
		if why == "" {
			return answer.Command, ""
		}
		if try == commandAsks {
			return "", fmt.Sprintf("the check command was refused (%s): %s", why, answer.Command)
		}
		ask.Refused, ask.Last = why, answer.Command
	}
	return "", "no check command found"
}
