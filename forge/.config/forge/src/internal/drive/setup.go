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
	"strings"

	"forge/internal/coord"
	"forge/internal/gitx"
	"forge/internal/judge"
	"forge/internal/rules"
	"forge/internal/slot"
	"forge/internal/store"
)

// setupRecord is the result of the setup of one repo. The records of a round are saved in setup.json.
type setupRecord struct {
	Command string `json:"command"`
	Ran     bool   `json:"ran"`
	OK      bool   `json:"ok"`
	Reason  string `json:"reason"`
	// LockHash is the hash of the lock files when the setup ran. The next round skips the setup when it is the same.
	LockHash string `json:"lockHash,omitempty"`
}

// commandAsks is how often the driver asks the coordinator for one command: the first ask, and one more
// after a refused command, a changed file in git, or a failed setup.
const commandAsks = 2

// setupPath returns setup.json of round n.
func setupPath(run store.Run, n int) string {
	return filepath.Join(run.RoundDir(n), "setup.json")
}

// runSetup gets the worktree of each repo that the code nodes change ready, before the code nodes start.
// The coordinator names the setup command, the program checks it and runs it with a slot of the queue.
// A failed setup never stops the round: the tests of that repo do not run, and the report says why.
func runSetup(run *store.Run, d *Deps, r *store.Round) error {
	planPath := newestPlan(*run, r.N)
	recs := map[string]setupRecord{}
	var failed []string
	for _, name := range setupRepos(*run, *r) {
		rp := repoByName(*run, name)
		if rp == nil {
			continue
		}
		if err := logLine(run, d, r.N, "setup", "notice", name+": the setup starts"); err != nil {
			return err
		}
		rec := setupOne(*run, d, r.N, *rp, planPath)
		recs[name] = rec
		if !rec.OK {
			failed = append(failed, name)
		}
		if err := logLine(run, d, r.N, "setup", "notice", name+": "+setupLine(rec)); err != nil {
			return err
		}
	}
	if err := writeJSON(setupPath(*run, r.N), recs); err != nil {
		return err
	}
	// The worktrees are ready, and no code node ran yet: this is the time to see which errors are old.
	if err := runChecksBefore(run, d, r); err != nil {
		return err
	}
	node := r.Node("setup")
	node.Status = store.NodeDone
	node.Summary = "the worktrees are ready"
	if len(failed) > 0 {
		node.Summary = "the setup failed in " + strings.Join(failed, ", ")
	}
	node.Ended = d.stamp()
	return logLine(run, d, r.N, "setup", "done", node.Title)
}

// setupRepos returns the repos that the code nodes of the round change, in the order of the run.
func setupRepos(run store.Run, r store.Round) []string {
	used := map[string]bool{}
	for _, n := range r.Nodes {
		if n.Kind == store.KindCode && n.Repo != "" {
			used[n.Repo] = true
		}
	}
	var out []string
	for _, rp := range run.Repos {
		if used[rp.Name] {
			out = append(out, rp.Name)
		}
	}
	return out
}

// setupLine returns one log line for the setup of a repo.
func setupLine(rec setupRecord) string {
	switch {
	case rec.OK && rec.Command == "":
		return "no setup command (" + rec.Reason + ")"
	case rec.OK && !rec.Ran:
		return "the setup is skipped: " + rec.Reason
	case rec.OK:
		return "the setup ran: " + rec.Command
	}
	return "the setup failed: " + rec.Reason
}

// setupOne asks the coordinator for the setup command of one repo and runs it. A refused command, a changed file
// in git, or a failed run goes back to the coordinator once, with the reason. When the coordinator gives no usable
// answer, the repo gets no setup, and the round goes on as before. A command that already ran and failed stays
// failed, even when the second answer is none, because none does not repair the worktree.
func setupOne(run store.Run, d *Deps, n int, rp store.Repo, planPath string) setupRecord {
	hash := lockHash(rp.Worktree)
	if prev, found := lastSetup(run, n, rp.Name); setupSkip(prev, found, hash, rp.Worktree) {
		return setupRecord{Command: prev.Command, OK: true, LockHash: hash, Reason: "the lock files and the dependency folder are the same as at the last setup"}
	}
	rec := setupAsk(run, d, n, rp, planPath)
	rec.LockHash = hash
	return rec
}

// setupAsk asks the coordinator for the setup command of one repo and runs it.
func setupAsk(run store.Run, d *Deps, n int, rp store.Repo, planPath string) setupRecord {
	ask := coord.CommandInput{RunDir: run.Dir, Kind: "setup", Repo: rp.Name, Worktree: rp.Worktree, PlanPath: planPath}
	var rec setupRecord
	for try := 1; try <= commandAsks; try++ {
		answer := d.Coord.Command(context.Background(), ask)
		if rec.Ran && (answer.Fallback || answer.Command == "") {
			return rec
		}
		if answer.Fallback {
			return setupRecord{OK: true, Reason: "the coordinator gave no setup command: " + answer.Reason}
		}
		if answer.Command == "" {
			return setupRecord{OK: true, Reason: orNone(answer.Reason)}
		}
		var again string
		rec, again = runSetupCommand(run, d, n, rp, answer.Command)
		if again == "" {
			return rec
		}
		ask.Refused, ask.Last = again, answer.Command
	}
	return rec
}

// runSetupCommand checks and runs one setup command. It returns the record, and the reason to ask the coordinator
// again: a refused command, a changed file in git, or a failed run. The reason is empty when there is nothing to ask.
func runSetupCommand(run store.Run, d *Deps, n int, rp store.Repo, command string) (setupRecord, string) {
	if why := commandRefusal(run, d, rp, command); why != "" {
		return setupRecord{Command: command, Reason: "refused: " + why}, "refused: " + why
	}
	before, err := gitx.Dirty(rp.Worktree)
	if err != nil {
		return setupRecord{Command: command, Reason: "could not read the git status: " + err.Error()}, ""
	}
	out := run.SetupPath(n, rp.Name)
	ok, err := gitx.RunCommand(rp.Worktree, command, d.AgentPath, out, d.timeout(), slot.ClassHeavy, "forge setup: "+command)
	if err != nil {
		return setupRecord{Command: command, Reason: err.Error()}, ""
	}
	after, err := gitx.Dirty(rp.Worktree)
	if err != nil {
		return setupRecord{Command: command, Ran: true, Reason: "could not read the git status: " + err.Error()}, ""
	}
	if changed := newEntries(before, after); len(changed) > 0 {
		why := "the setup changed files in git: " + listUpTo(changed, 10)
		if !rp.OwnWorktree {
			// forge did not make this worktree (--here, or the user's own checkout), so the user may work in it.
			why += ". forge did not make this worktree (it is the main checkout or the user's own worktree), so the program put nothing back"
		} else if err := undoFiles(rp.Worktree, changed); err != nil {
			why += ". The program could not put them all back: " + err.Error()
		} else {
			why += ". The program put them back"
		}
		return setupRecord{Command: command, Ran: true, Reason: why}, why
	}
	if !ok {
		text, _ := readOptional(out)
		why := "the setup command failed. The last lines of its output:\n" + judge.Tail(text, 20)
		return setupRecord{Command: command, Ran: true, Reason: "the setup command failed, see " + out}, why
	}
	return setupRecord{Command: command, Ran: true, OK: true}, ""
}

// newEntries returns the entries of after that are not in before.
func newEntries(before, after []string) []string {
	seen := map[string]bool{}
	for _, b := range before {
		seen[b] = true
	}
	var out []string
	for _, a := range after {
		if !seen[a] {
			out = append(out, a)
		}
	}
	return out
}

// undoFiles puts back the files that a setup changed in a forge worktree. A file in git gets its git version,
// matched as a literal path, and a new file is removed. It returns the first error.
func undoFiles(worktree string, files []string) error {
	var first error
	for _, f := range files {
		var err error
		if gitx.Tracked(worktree, f) {
			_, err = gitx.Git(worktree, "checkout", "--", ":(literal)"+f)
		} else {
			err = os.Remove(filepath.Join(worktree, f))
		}
		if err != nil && first == nil {
			first = fmt.Errorf("%s: %w", f, err)
		}
	}
	return first
}

// listUpTo joins at most limit items, and says how many more there are.
func listUpTo(items []string, limit int) string {
	if len(items) <= limit {
		return strings.Join(items, ", ")
	}
	return fmt.Sprintf("%s, and %d more", strings.Join(items[:limit], ", "), len(items)-limit)
}

// lockFiles are the lock files whose content decides whether the packages must be installed again.
var lockFiles = []string{"package-lock.json", "pnpm-lock.yaml", "yarn.lock", "bun.lock", "bun.lockb", "uv.lock", "poetry.lock", "Cargo.lock"}

// depsFolders are the folders that an install fills. A setup is skipped only when one of them exists.
var depsFolders = []string{"node_modules", ".venv"}

// lockHash returns a hash of the lock files of the worktree, or "" when it has none.
func lockHash(worktree string) string {
	h := sha256.New()
	found := false
	for _, f := range lockFiles {
		data, err := os.ReadFile(filepath.Join(worktree, f))
		if err != nil {
			continue
		}
		found = true
		fmt.Fprintf(h, "%s\n", f)
		h.Write(data)
	}
	if !found {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}

// lastSetup returns the setup record of a repo from the newest earlier round that has one.
func lastSetup(run store.Run, n int, repo string) (setupRecord, bool) {
	for k := n - 1; k >= 1; k-- {
		text, err := readOptional(setupPath(run, k))
		if err != nil || text == "" {
			continue
		}
		var recs map[string]setupRecord
		if json.Unmarshal([]byte(text), &recs) != nil {
			continue
		}
		if rec, ok := recs[repo]; ok {
			return rec, true
		}
	}
	return setupRecord{}, false
}

// setupSkip reports whether the setup of a repo can be skipped: the last setup worked with a command, the lock files
// are the same, and a dependency folder is still there. A repo with no lock file or no such folder always runs it.
func setupSkip(prev setupRecord, found bool, hash, worktree string) bool {
	if !found || hash == "" || !prev.OK || prev.Command == "" || prev.LockHash != hash {
		return false
	}
	for _, dir := range depsFolders {
		if info, err := os.Stat(filepath.Join(worktree, dir)); err == nil && info.IsDir() {
			return true
		}
	}
	return false
}

// setupFailure returns the reason when the setup of a repo failed in round n. It returns "" when the setup
// worked or did not run.
func setupFailure(run store.Run, n int, repo string) string {
	text, err := readOptional(setupPath(run, n))
	if err != nil || text == "" {
		return ""
	}
	var recs map[string]setupRecord
	if json.Unmarshal([]byte(text), &recs) != nil {
		return ""
	}
	if rec, ok := recs[repo]; ok && !rec.OK {
		return rec.Reason
	}
	return ""
}

// commandRefusal returns why a command from the plan or the coordinator may not run, or "" when it may run.
// The command is split at &&. Each part must have no shell operator, no blocked first word, and no deny rule
// of the code role.
func commandRefusal(run store.Run, d *Deps, rp store.Repo, command string) string {
	parts, why := rules.CommandParts(command)
	if why != "" {
		return why
	}
	deny, err := rules.Deny(rules.DenyInput{
		Home:        d.Home,
		Main:        run.Main,
		RunDir:      run.Dir,
		RunWorktree: run.Worktree,
		Cwd:         rp.Worktree,
		Role:        "code",
	})
	if err != nil {
		return "the deny list could not be built: " + err.Error()
	}
	for _, p := range parts {
		if fields := strings.Fields(p); planBlockedWords[fields[0]] {
			return fmt.Sprintf("the first word %q is blocked", fields[0])
		}
		if _, denied := rules.CommandDenied(p, deny); denied {
			return fmt.Sprintf("a deny rule blocks %q", p)
		}
	}
	// A program that is not on the PATH fails with "command not found". That is not a test failure, so the command
	// is refused before it runs, and the coordinator gets the reason.
	for _, p := range parts {
		word := programWord(strings.Fields(p))
		if word != "" && !shellBuiltins[word] && !programFound(word, d.AgentPath, rp.Worktree) {
			return fmt.Sprintf("the program %q is not on the PATH of the tests; run an installed tool through the package manager of the repo, for example uv run %s or npx --no-install %s", word, word, word)
		}
	}
	return ""
}

// envAssignRe matches a NAME=value word before the program of a command, such as FORGE_RUN=/x.
var envAssignRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

// shellBuiltins are the first words that the shell runs itself, so no program file is needed.
var shellBuiltins = map[string]bool{"cd": true, "export": true, "true": true, "false": true, "test": true, ":": true, "source": true, ".": true}

// programWord returns the first word of a command part that is not a NAME=value assignment, or "" when there is none.
func programWord(fields []string) string {
	for _, f := range fields {
		if !envAssignRe.MatchString(f) {
			return f
		}
	}
	return ""
}

// programFound reports whether a program can run. A word with a slash is a file, looked up from the worktree when it
// is relative. A plain name must be a file that can run in a folder of the PATH that the tests get.
func programFound(word, path, worktree string) bool {
	if strings.Contains(word, "/") {
		p := word
		if !filepath.IsAbs(p) {
			p = filepath.Join(worktree, p)
		}
		info, err := os.Stat(p)
		return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0
	}
	return rules.OnPath(word, path)
}

// testCommandFor asks the coordinator for the test command of one repo, with the plan test line as a hint.
// changed lists the files whose tests the command must run. A refused answer goes back to the coordinator once,
// with the reason. When the coordinator gives no usable answer, the old choice applies: the plan line, then the
// test script of package.json.
func testCommandFor(run store.Run, d *Deps, n int, rp store.Repo, hint string, changed []string) (string, string) {
	ask := coord.CommandInput{RunDir: run.Dir, Kind: "test", Repo: rp.Name, Worktree: rp.Worktree, PlanPath: newestPlan(run, n), Hint: hint, Changed: changed}
	for try := 1; try <= commandAsks; try++ {
		answer := d.Coord.Command(context.Background(), ask)
		if answer.Fallback {
			return oldTestCommand(run, d, rp, hint)
		}
		if answer.Command == "" {
			if answer.Reason == "" {
				return "", "no test command found"
			}
			return "", answer.Reason
		}
		why := commandRefusal(run, d, rp, answer.Command)
		if why == "" {
			return answer.Command, ""
		}
		if try == commandAsks {
			return "", fmt.Sprintf("the test command was refused (%s): %s", why, answer.Command)
		}
		ask.Refused, ask.Last = why, answer.Command
	}
	return "", "no test command found"
}

// oldTestCommand chooses the test command when the coordinator gives no answer: the plan line, then the test
// script of package.json. A plan line must still pass the check.
func oldTestCommand(run store.Run, d *Deps, rp store.Repo, hint string) (string, string) {
	cmd, reason := gitx.TestCommand(gitx.TestInput{Worktree: rp.Worktree, PlanCommand: hint, PmOnPath: d.PmOnPath})
	if cmd == "" {
		return "", reason
	}
	if why := commandRefusal(run, d, rp, cmd); why != "" {
		return "", fmt.Sprintf("the test command was refused (%s): %s", why, cmd)
	}
	return cmd, ""
}
