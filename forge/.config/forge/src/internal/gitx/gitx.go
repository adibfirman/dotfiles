// Package gitx runs git, git worktrees, and the test command of a repo for a forge run.
// Every git command of the program goes through here, so the commands live in one place.
package gitx

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"forge/internal/slot"
)

// Git runs git in dir with the given arguments and returns the trimmed stdout.
// An empty dir means the current folder. The error holds the trimmed stderr.
func Git(dir string, args ...string) (string, error) {
	out, err := gitRaw(dir, args...)
	return strings.TrimSpace(out), err
}

// gitRaw runs git and returns stdout untrimmed. Porcelain output has leading spaces that matter.
func gitRaw(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	return runCmd(cmd)
}

// runCmd runs cmd and returns its untrimmed stdout. A failure carries the trimmed stderr.
func runCmd(cmd *exec.Cmd) (string, error) {
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return stdout.String(), fmt.Errorf("%s: %w: %s", cmd.String(), err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

// MainCheckout returns the main checkout that owns the repo at cwd, also from a linked worktree.
// The path is resolved through symlinks so that two spellings of one folder compare equal.
func MainCheckout(cwd string) (string, error) {
	common, err := Git(cwd, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return "", fmt.Errorf("find the main checkout: %w", err)
	}
	resolved, err := filepath.EvalSymlinks(common)
	if err != nil {
		return "", fmt.Errorf("resolve %s: %w", common, err)
	}
	return filepath.Dir(resolved), nil
}

// IsRepo reports whether dir is inside a git repo.
func IsRepo(dir string) bool {
	_, err := Git(dir, "rev-parse", "--git-dir")
	return err == nil
}

// Head returns the commit hash that HEAD points at in dir.
func Head(dir string) (string, error) {
	return Git(dir, "rev-parse", "HEAD")
}

// CurrentBranch returns the branch name checked out in dir. A detached HEAD gives "HEAD".
func CurrentBranch(dir string) (string, error) {
	return Git(dir, "rev-parse", "--abbrev-ref", "HEAD")
}

// DefaultBase returns the base branch of a repo: the origin default, else main, else master, else the current branch.
// An empty string means git could not tell the branch.
func DefaultBase(repo string) string {
	if ref, err := Git(repo, "symbolic-ref", "--quiet", "refs/remotes/origin/HEAD"); err == nil {
		return strings.TrimPrefix(ref, "refs/remotes/origin/")
	}
	for _, name := range []string{"main", "master"} {
		if refExists(repo, "refs/remotes/origin/"+name) {
			return name
		}
	}
	branch, err := CurrentBranch(repo)
	if err != nil {
		return ""
	}
	return branch
}

// ValidBranch reports whether name is a branch name that git accepts.
func ValidBranch(name string) bool {
	_, err := Git("", "check-ref-format", "--branch", name)
	return err == nil
}

// BranchTree is the worktree of a branch that exists already, as BranchWorktree found or made it.
type BranchTree struct {
	// Path is the folder of the worktree.
	Path string
	// Made is true when BranchWorktree made the worktree. False means that the branch had one already.
	Made bool
	// Diverged is true when the local branch and the branch of origin each have a commit that the other lacks.
	// The local branch then stays as it is.
	Diverged bool
}

// BranchWorktree returns the worktree of a branch that exists already, for a pull request that a run adds. A
// branch that has a worktree keeps it. Else the branch gets a new worktree at path: from the branch of origin
// after a fetch, or from the local branch when there is one. A local branch that is behind origin moves forward.
// A failed fetch is not an error, because a local branch still works. A branch in the main checkout of the repo
// is refused: a run never shares or deletes that checkout.
func BranchWorktree(repo, path, branch string) (BranchTree, error) {
	if existing, ok := WorktreeOf(repo, branch); ok {
		if samePath(existing, repo) {
			return BranchTree{}, fmt.Errorf("the branch %s is checked out in the main checkout %s: switch that checkout to another branch first", branch, repo)
		}
		return BranchTree{Path: existing}, nil
	}
	_, _ = Git(repo, "fetch", "origin", branch)
	onOrigin := refExists(repo, "refs/remotes/origin/"+branch)
	tree := BranchTree{Path: path, Made: true}
	switch {
	case refExists(repo, "refs/heads/"+branch):
		if _, err := Git(repo, "worktree", "add", path, branch); err != nil {
			return BranchTree{}, fmt.Errorf("add worktree of %s: %w", branch, err)
		}
		if onOrigin {
			// A fast-forward changes nothing when the local branch is ahead, and fails when the two diverged.
			_, err := Git(path, "merge", "--ff-only", "origin/"+branch)
			tree.Diverged = err != nil
		}
	case onOrigin:
		if _, err := Git(repo, "worktree", "add", "--track", "-b", branch, path, "origin/"+branch); err != nil {
			return BranchTree{}, fmt.Errorf("add worktree of %s from origin: %w", branch, err)
		}
	default:
		return BranchTree{}, fmt.Errorf("the branch %s is not in the repo %s and not on its origin", branch, repo)
	}
	return tree, nil
}

// WorktreeOf returns the path of the worktree that has branch checked out, if there is one.
func WorktreeOf(repo, branch string) (string, bool) {
	out, err := Git(repo, "worktree", "list", "--porcelain")
	if err != nil {
		return "", false
	}
	var path string
	for _, line := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(line, "worktree "):
			path = strings.TrimPrefix(line, "worktree ")
		case line == "branch refs/heads/"+branch:
			return path, true
		}
	}
	return "", false
}

// AddRepoWorktree makes a worktree of branch at path inside a workspace repo.
// The branch starts from origin/base when that exists, else from base. A failed fetch is not an error,
// because the local base still works.
func AddRepoWorktree(repo, path, branch, base string, fetch bool) error {
	if existing, ok := WorktreeOf(repo, branch); ok && samePath(existing, path) {
		return nil
	}
	if refExists(repo, "refs/heads/"+branch) {
		if _, err := Git(repo, "worktree", "add", path, branch); err != nil {
			return fmt.Errorf("add worktree of %s: %w", branch, err)
		}
		return nil
	}
	if fetch {
		_, _ = Git(repo, "fetch", "origin", base) // a failed fetch falls back to the local base
	}
	start := base
	if refExists(repo, "refs/remotes/origin/"+base) {
		start = "origin/" + base
	}
	if _, err := Git(repo, "worktree", "add", "-b", branch, path, start); err != nil {
		return fmt.Errorf("add worktree of new branch %s: %w", branch, err)
	}
	return nil
}

// CreateRunWorktree returns the worktree of branch in the main checkout, and asks herdr to make it when missing.
// A nil run runs the real herdr binary, which is FORGE_HERDR or "herdr".
func CreateRunWorktree(main, branch, base string, run func(name string, args ...string) (string, error)) (string, error) {
	if path, ok := WorktreeOf(main, branch); ok {
		return path, nil
	}
	if run == nil {
		run = execRun
	}
	name := os.Getenv("FORGE_HERDR")
	if name == "" {
		name = "herdr"
	}
	args := []string{"worktree", "create", "--cwd", main, "--branch", branch}
	if base != "" {
		args = append(args, "--base", base)
	}
	args = append(args, "--no-focus", "--json")
	if _, err := run(name, args...); err != nil {
		return "", fmt.Errorf("create the worktree of %s: %w", branch, err)
	}
	path, ok := WorktreeOf(main, branch)
	if !ok {
		return "", fmt.Errorf("herdr made no worktree of branch %s", branch)
	}
	return path, nil
}

// IsLinkedWorktree reports whether path is a linked worktree, not the main checkout.
// A linked worktree has a git dir that differs from the common git dir.
func IsLinkedWorktree(path string) bool {
	dir, err := Git(path, "rev-parse", "--path-format=absolute", "--git-dir")
	if err != nil {
		return false
	}
	common, err := Git(path, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return false
	}
	return dir != common
}

// RemoveWorktree removes the worktree at path of repo, like the worktree-delete mod.
// When herdr lists an open workspace for the path, herdr removes it. Otherwise git removes it.
// A nil herdr runs the real herdr binary, which is FORGE_HERDR or "herdr". The branch stays.
func RemoveWorktree(repo, path string, force bool, herdr func(name string, args ...string) (string, error)) error {
	if herdr == nil {
		herdr = execRun
	}
	name := os.Getenv("FORGE_HERDR")
	if name == "" {
		name = "herdr"
	}
	flag := []string{}
	if force {
		flag = append(flag, "--force")
	}
	ws := ""
	if out, err := herdr(name, "worktree", "list", "--cwd", repo, "--json"); err == nil {
		ws = openWorkspaceID(out, path)
	}
	if ws != "" {
		args := append([]string{"worktree", "remove", "--workspace", ws}, flag...)
		if _, err := herdr(name, args...); err != nil {
			return fmt.Errorf("remove the worktree %s: %w", path, err)
		}
		return nil
	}
	args := append(append([]string{"worktree", "remove"}, flag...), path)
	if _, err := Git(repo, args...); err != nil {
		return fmt.Errorf("remove the worktree %s: %w", path, err)
	}
	return nil
}

// openWorkspaceID reads the open_workspace_id of the entry with path from the JSON of herdr worktree list.
// It returns an empty string when the entry or the id is missing.
func openWorkspaceID(listJSON, path string) string {
	var doc struct {
		Result struct {
			Worktrees []struct {
				Path            string `json:"path"`
				OpenWorkspaceID string `json:"open_workspace_id"`
			} `json:"worktrees"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(listJSON), &doc); err != nil {
		return ""
	}
	for _, w := range doc.Result.Worktrees {
		if w.Path == path {
			return w.OpenWorkspaceID
		}
	}
	return ""
}

// PruneWorktrees drops the git records of worktrees whose folder is already gone.
func PruneWorktrees(repo string) error {
	if _, err := Git(repo, "worktree", "prune"); err != nil {
		return fmt.Errorf("prune worktrees: %w", err)
	}
	return nil
}

// execRun runs a program and returns its trimmed stdout.
func execRun(name string, args ...string) (string, error) {
	out, err := runCmd(exec.Command(name, args...))
	return strings.TrimSpace(out), err
}

// Dirty returns the paths that have changes in the worktree, untracked files included.
// A renamed file is listed by its new path.
func Dirty(worktree string) ([]string, error) {
	out, err := gitRaw(worktree, "status", "--porcelain", "-z", "--untracked-files=all")
	if err != nil {
		return nil, err
	}
	var paths []string
	entries := strings.Split(out, "\x00")
	for i := 0; i < len(entries); i++ {
		entry := entries[i]
		if len(entry) < 4 {
			continue
		}
		paths = append(paths, entry[3:])
		if entry[0] == 'R' || entry[0] == 'C' {
			i++ // with -z, a rename is followed by its old path, which is not listed
		}
	}
	return paths, nil
}

// Fingerprint returns a hash of the uncommitted state of a worktree: the diff against HEAD, and each untracked
// file with its content. Two equal fingerprints mean that no change of that state happened between them.
func Fingerprint(worktree string) (string, error) {
	diff, err := gitRaw(worktree, "diff", "HEAD", "--binary")
	if err != nil {
		return "", err
	}
	untracked, err := gitRaw(worktree, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return "", err
	}
	h := sha256.New()
	h.Write([]byte(diff))
	for _, name := range nulFields(untracked) {
		data, err := os.ReadFile(filepath.Join(worktree, name))
		if err != nil {
			return "", fmt.Errorf("read untracked file %s: %w", name, err)
		}
		fmt.Fprintf(h, "\x00untracked %s %d\x00", name, len(data))
		h.Write(data)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ChangedSince returns the sorted files that differ from base, committed or not, plus the untracked files.
func ChangedSince(worktree, base string) ([]string, error) {
	// -z gives the names as they are on disk: no quotes, no escapes, one name per NUL.
	diff, err := gitRaw(worktree, "diff", "--name-only", "-z", base)
	if err != nil {
		return nil, err
	}
	untracked, err := gitRaw(worktree, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var files []string
	for _, out := range []string{diff, untracked} {
		for _, file := range nulFields(out) {
			if !seen[file] {
				seen[file] = true
				files = append(files, file)
			}
		}
	}
	sort.Strings(files)
	return files, nil
}

// ValidRef reports whether name is safe to pass to git as a ref name.
// It rejects an empty name, a leading "-", a space or control character, "..", a trailing "/" or
// ".lock", and the characters ~ ^ : ? * [ and backslash.
func ValidRef(name string) bool {
	if name == "" || strings.HasPrefix(name, "-") || strings.Contains(name, "..") ||
		strings.HasSuffix(name, "/") || strings.HasSuffix(name, ".lock") {
		return false
	}
	for _, r := range name {
		if r <= ' ' || r == 0x7f || strings.ContainsRune("~^:?*[\\", r) {
			return false
		}
	}
	return true
}

// RecentSubjects returns the subject lines of the last n commits, newest first.
// A git error gives nil, because the subjects only help the agent write a commit message.
func RecentSubjects(worktree string, n int) []string {
	out, err := Git(worktree, "log", fmt.Sprintf("-n%d", n), "--format=%s")
	if err != nil {
		return nil
	}
	return lines(out)
}

// Tracked reports whether git tracks file in the worktree.
func Tracked(worktree, file string) bool {
	_, err := Git(worktree, "ls-files", "--error-unmatch", "--", file)
	return err == nil
}

// lockfiles lists the lock files in the order that picks the package manager.
var lockfiles = []struct{ file, manager string }{
	{"bun.lock", "bun"},
	{"bun.lockb", "bun"},
	{"pnpm-lock.yaml", "pnpm"},
	{"yarn.lock", "yarn"},
	{"package-lock.json", "npm"},
}

// PackageManager returns the package manager of the worktree, or "" when there is no package.json.
// It returns "pm" when pm is on the agent PATH. Else it uses the first lock file that git tracks.
func PackageManager(worktree string, pmOnPath bool) string {
	if _, err := os.Stat(filepath.Join(worktree, "package.json")); err != nil {
		return ""
	}
	if pmOnPath {
		return "pm"
	}
	for _, lock := range lockfiles {
		if Tracked(worktree, lock.file) {
			return lock.manager
		}
	}
	return "npm"
}

// TestInput holds what TestCommand needs to choose a test command.
type TestInput struct {
	Worktree      string
	ConfigCommand string
	PlanCommand   string
	PmOnPath      bool
}

// missingModules is the reason the tests do not run when the packages are not installed.
const missingModules = "node_modules is missing: install the packages, then run forge resume"

// TestCommand returns the test command and, when there is none, the reason.
// The order is: the config command, then the plan command, then the package manager test script.
func TestCommand(in TestInput) (string, string) {
	if in.ConfigCommand != "" {
		return in.ConfigCommand, ""
	}
	if plan := strings.TrimSpace(in.PlanCommand); plan != "" {
		// "none" alone, or "none:" with a reason, means no test command. Any case.
		if lower := strings.ToLower(plan); lower == "none" || strings.HasPrefix(lower, "none:") {
			reason := strings.TrimSpace(plan[len("none"):])
			return "", strings.TrimSpace(strings.TrimPrefix(reason, ":"))
		}
		return plan, ""
	}
	if !hasTestScript(in.Worktree) {
		return "", "no test command found"
	}
	if _, err := os.Stat(filepath.Join(in.Worktree, "node_modules")); err != nil {
		return "", missingModules
	}
	manager := PackageManager(in.Worktree, in.PmOnPath)
	if manager == "npm" {
		return "npm run test", ""
	}
	return manager + " test", ""
}

// hasTestScript reports whether package.json in the worktree has a test script.
func hasTestScript(worktree string) bool {
	data, err := os.ReadFile(filepath.Join(worktree, "package.json"))
	if err != nil {
		return false
	}
	var pkg struct {
		Scripts map[string]string `json:"scripts"`
	}
	if json.Unmarshal(data, &pkg) != nil {
		return false
	}
	_, ok := pkg.Scripts["test"]
	return ok
}

// ConfigTestCommand reads the test command from <main>/.forge/config.json.
// For a workspace repo, the entry for that repo wins over the single "test" key.
func ConfigTestCommand(main, repo string) string {
	data, err := os.ReadFile(filepath.Join(main, ".forge", "config.json"))
	if err != nil {
		return ""
	}
	var cfg struct {
		Test struct {
			Command string `json:"command"`
		} `json:"test"`
		Tests map[string]string `json:"tests"`
	}
	if json.Unmarshal(data, &cfg) != nil {
		return ""
	}
	if repo != "" {
		if command, ok := cfg.Tests[repo]; ok {
			return command
		}
	}
	return cfg.Test.Command
}

// ConfigCheckCommand reads the check command from <main>/.forge/config.json: the key "check", with "command" for
// every repo and "repos" for one repo by its folder name. The entry for the repo wins. The key is not "checks",
// because older config files use "checks" for another setting.
func ConfigCheckCommand(main, repo string) string {
	data, err := os.ReadFile(filepath.Join(main, ".forge", "config.json"))
	if err != nil {
		return ""
	}
	var cfg struct {
		Check struct {
			Command string            `json:"command"`
			Repos   map[string]string `json:"repos"`
		} `json:"check"`
	}
	if json.Unmarshal(data, &cfg) != nil {
		return ""
	}
	if repo != "" {
		if command, ok := cfg.Check.Repos[repo]; ok {
			return command
		}
	}
	return cfg.Check.Command
}

// Ignored reports whether git ignores the path rel of the worktree. The path does not have to exist.
func Ignored(worktree, rel string) (bool, error) {
	cmd := exec.Command("git", "check-ignore", "-q", "--", rel)
	cmd.Dir = worktree
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err == nil {
		return true, nil
	}
	// Exit code 1 means that no ignore rule matches the path. Any other code is a git error.
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
		return false, nil
	}
	return false, fmt.Errorf("%s: %w: %s", cmd.String(), err, strings.TrimSpace(stderr.String()))
}

// RunTests runs a test command with a ci slot of the machine-wide queue. Each entry of env is one more NAME=value
// of the command: the driver gives the run folder as FORGE_RUN, so that a conformance test finds the tables of the
// run. See RunCommand.
func RunTests(worktree, command, path, outFile string, timeout time.Duration, env ...string) (bool, error) {
	return RunCommand(worktree, command, path, outFile, timeout, slot.ClassCI, "forge tests: "+command, env...)
}

// RunCommand runs command with /bin/sh in the worktree, with PATH set to path and CI=1, after it gets a slot
// of the class in the machine-wide queue. Stdout and stderr go to outFile. It returns ok for exit code 0.
// A timeout is a failed run. The error is only for a command that could not start. Each entry of env is one more
// NAME=value of the command.
func RunCommand(worktree, command, path, outFile string, timeout time.Duration, class slot.Class, label string, env ...string) (bool, error) {
	if err := os.MkdirAll(filepath.Dir(outFile), 0o755); err != nil {
		return false, fmt.Errorf("create the folder of %s: %w", outFile, err)
	}
	out, err := os.Create(outFile)
	if err != nil {
		return false, fmt.Errorf("create %s: %w", outFile, err)
	}
	defer out.Close()

	// The test run takes a ci slot of the machine-wide queue first. The timeout starts after the slot is granted.
	release := holdSlot(class, label, out)
	defer release()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", command)
	cmd.Dir = worktree
	// FORGE_NODE=tests marks the command as a test run, so a forge command in it is refused.
	// FORGE_SLOT_HELD=1 tells the shims inside that this run already holds a slot.
	cmd.Env = append(withoutEnv(os.Environ(), "FORGE_NODE"), "PATH="+path, "CI=1", "FORGE_NODE=tests", "FORGE_SLOT_HELD=1")
	cmd.Env = append(cmd.Env, env...)
	cmd.Stdout = out
	cmd.Stderr = out
	// The command gets its own process group, so a timeout kills its children too.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 3 * time.Second
	runErr := cmd.Run()

	if ctx.Err() == context.DeadlineExceeded {
		fmt.Fprintf(out, "forge: the command timed out after %s\n", timeout)
		return false, nil
	}
	if runErr == nil {
		return true, nil
	}
	var exitErr *exec.ExitError
	if errors.As(runErr, &exitErr) {
		return false, nil
	}
	return false, fmt.Errorf("start the command %q: %w", command, runErr)
}

// holdSlot waits for a slot of the class in the machine-wide queue and returns the function that frees it.
// It skips the queue when FORGE_SLOT is off, or when this process already runs inside a slot.
// A queue error lets the command run with no slot, and the reason goes to the output file.
func holdSlot(class slot.Class, label string, out *os.File) func() {
	if os.Getenv("FORGE_SLOT") == "off" || os.Getenv("FORGE_SLOT_HELD") != "" {
		return func() {}
	}
	if len(label) > 60 {
		label = label[:57] + "..."
	}
	release, ok, err := slot.Acquire(slot.RunInput{Dir: slot.Dir(os.Getenv), Class: class, Label: label, Stderr: out})
	if err != nil {
		fmt.Fprintf(out, "forge: the command runs with no slot: %v\n", err)
		return func() {}
	}
	if !ok {
		fmt.Fprintln(out, "forge: the command runs with no slot: the wait for a slot ended")
		return func() {}
	}
	return release
}

// withoutEnv returns env without the entries of the variable name.
func withoutEnv(env []string, name string) []string {
	var out []string
	for _, kv := range env {
		if !strings.HasPrefix(kv, name+"=") {
			out = append(out, kv)
		}
	}
	return out
}

// WorkspaceRepos returns the names of the git repos directly under root, sorted.
// Folders that start with "." and the folder "worktrees" are left out.
func WorkspaceRepos(root string) []string {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var repos []string
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() || strings.HasPrefix(name, ".") || name == "worktrees" {
			continue
		}
		if _, err := os.Stat(filepath.Join(root, name, ".git")); err == nil {
			repos = append(repos, name)
		}
	}
	return repos
}

// refExists reports whether ref resolves in repo.
func refExists(repo, ref string) bool {
	_, err := Git(repo, "rev-parse", "--verify", "--quiet", ref)
	return err == nil
}

// samePath reports whether two paths name one folder, following symlinks when both exist.
func samePath(a, b string) bool {
	resolvedA, errA := filepath.EvalSymlinks(a)
	resolvedB, errB := filepath.EvalSymlinks(b)
	if errA != nil || errB != nil {
		return filepath.Clean(a) == filepath.Clean(b)
	}
	return resolvedA == resolvedB
}

// nulFields splits -z command output into its non-empty names.
func nulFields(out string) []string {
	var result []string
	for _, name := range strings.Split(out, "\x00") {
		if name != "" {
			result = append(result, name)
		}
	}
	return result
}

// lines splits command output into its non-empty lines.
func lines(out string) []string {
	var result []string
	for _, line := range strings.Split(out, "\n") {
		if line != "" {
			result = append(result, line)
		}
	}
	return result
}
