package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"forge/internal/drive"
	"forge/internal/gitx"
	"forge/internal/store"
)

// prUse is the usage line of forge pr.
const prUse = "forge pr add <pull request url>... [--run <dir>] | forge pr remove <pull request url> [--run <dir>] [--force]"

// prURLRe matches the URL of a pull request: the owner, the repo, and the number. A longer URL, for example the
// files view of the pull request, matches too.
var prURLRe = regexp.MustCompile(`^https?://[^/\s]+/([^/\s]+)/([^/\s]+)/pull/(\d+)(?:[/?#].*)?$`)

// prRef is the URL of a pull request, read into its parts.
type prRef struct {
	URL    string
	Remote string // owner/name
	Number int
}

// prInfo is what gh tells about a pull request.
type prInfo struct {
	State string `json:"state"`
	Head  string `json:"headRefName"`
	Base  string `json:"baseRefName"`
	Fork  bool   `json:"isCrossRepository"`
}

// parsePRURL reads the URL of a pull request.
func parsePRURL(text string) (prRef, bool) {
	m := prURLRe.FindStringSubmatch(strings.TrimSpace(text))
	if m == nil {
		return prRef{}, false
	}
	n, err := strconv.Atoi(m[3])
	if err != nil || n <= 0 {
		return prRef{}, false
	}
	return prRef{URL: strings.TrimSpace(text), Remote: m[1] + "/" + m[2], Number: n}, true
}

// gh runs gh in dir with Env.Gh, or with the real binary when Gh is nil. It returns the output, and on a failure
// the error holds what gh printed.
func (e Env) gh(dir string, args ...string) (string, error) {
	if e.Gh != nil {
		return e.Gh(dir, args...)
	}
	cmd := exec.Command("gh", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("gh %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

// cmdPr adds a pull request that exists already to a run, or removes it again. An added pull request is a repo
// entry of the run with its own branch and worktree, so a later round can commit there and push to that pull
// request. Only the user runs it: an agent gets a refusal.
func cmdPr(e Env, args []string, out io.Writer) error {
	if len(args) == 0 {
		return usagef("%s", prUse)
	}
	switch args[0] {
	case "add":
		return e.prAdd(args[1:], out)
	case "remove":
		return e.prRemove(args[1:], out)
	}
	return usagef("%s", prUse)
}

// prRun returns the run of a forge pr command, with the driver lock held. The command is refused for an old run,
// for a run in repo mode, while a driver of the run is live, and while a round runs: the driver saves run.json
// from its own copy, so a change of the repo entries during a round would be lost.
func (e Env) prRun(arg string) (store.Run, func(), error) {
	run, old, err := e.findRun(arg)
	if err != nil {
		return run, nil, err
	}
	if old {
		return run, nil, refusef("an old run is read-only")
	}
	if run.Mode != "workspace" {
		return run, nil, refusef("forge pr works only in a workspace run, and this run is in %s mode", run.Mode)
	}
	unlock, err := store.Lock(run)
	if err != nil {
		return run, nil, refusef("%v", err)
	}
	r, ok, err := store.LatestRound(run)
	if err == nil && ok && r.Status == store.RoundRunning {
		err = refusef("the round is running: wait for its end, or stop it with forge stop")
	}
	if err == nil {
		// The newest run.json, read under the lock.
		run, err = store.LoadRun(run.Dir)
	}
	if err != nil {
		unlock()
		return run, nil, err
	}
	return run, unlock, nil
}

// prAdd runs forge pr add for each URL, in order. It stops at the first one that is refused.
func (e Env) prAdd(args []string, out io.Writer) error {
	f, err := parseArgs(args, []string{"run"}, nil)
	if err != nil {
		return err
	}
	if len(f.pos) == 0 {
		return usagef("%s", prUse)
	}
	var refs []prRef
	for _, text := range f.pos {
		ref, ok := parsePRURL(text)
		if !ok {
			return usagef("%q is not the URL of a pull request: write it as https://github.com/<owner>/<repo>/pull/<number>", text)
		}
		refs = append(refs, ref)
	}
	run, unlock, err := e.prRun(f.get("run"))
	if err != nil {
		return err
	}
	defer unlock()
	for _, ref := range refs {
		if err := e.prAddOne(&run, ref, out); err != nil {
			return err
		}
	}
	return nil
}

// workspaceFolderOf returns the repo folder of the workspace whose origin is owner/name.
func workspaceFolderOf(main, remote string) (string, bool) {
	for _, name := range gitx.WorkspaceRepos(main) {
		if strings.EqualFold(ownerRepo(filepath.Join(main, name)), remote) {
			return name, true
		}
	}
	return "", false
}

// prAddOne adds one pull request to the run and saves run.json. A repo entry with the same repo and branch only
// gets the number. Else the run gets a new entry, <repo>-pr-<number>, with the worktree of the branch.
func (e Env) prAddOne(run *store.Run, ref prRef, out io.Writer) error {
	folder, ok := workspaceFolderOf(run.Main, ref.Remote)
	if !ok {
		return refusef("no repo folder of the workspace %s has the origin %s", run.Main, ref.Remote)
	}
	repoPath := filepath.Join(run.Main, folder)
	text, err := e.gh(repoPath, "pr", "view", ref.URL, "--json", "state,headRefName,baseRefName,isCrossRepository")
	if err != nil {
		return refusef("cannot read the pull request: %v", err)
	}
	var info prInfo
	if err := json.Unmarshal([]byte(text), &info); err != nil || info.Head == "" {
		return refusef("gh gave no head branch for %s", ref.URL)
	}
	// The names come from GitHub and go to git as arguments. A name that git can read as an option is refused.
	if !validRef(info.Head) || (info.Base != "" && !validRef(info.Base)) {
		return refusef("the pull request #%d of %s has a branch name that forge does not pass to git: head %q, base %q", ref.Number, ref.Remote, info.Head, info.Base)
	}
	if info.Fork {
		return refusef("the pull request #%d of %s comes from a fork: forge adds only a pull request whose branch is on origin", ref.Number, ref.Remote)
	}
	for i := range run.Repos {
		rp := &run.Repos[i]
		if filepath.Clean(rp.Path) != filepath.Clean(repoPath) || rp.Branch != info.Head {
			continue
		}
		if rp.PR == ref.Number {
			fmt.Fprintf(out, "pull request #%d of %s is already in the run, as repo %s\n", ref.Number, ref.Remote, rp.Name)
			return nil
		}
		rp.PR = ref.Number
		if err := store.SaveRun(*run); err != nil {
			return err
		}
		fmt.Fprintf(out, "recorded pull request #%d of %s for repo %s (branch %s): the run works on that branch already\n", ref.Number, ref.Remote, rp.Name, rp.Branch)
		return nil
	}
	name := fmt.Sprintf("%s-pr-%d", folder, ref.Number)
	path := filepath.Join(run.Main, "worktrees", run.ID, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("make the worktrees folder: %w", err)
	}
	tree, err := gitx.BranchWorktree(repoPath, path, info.Head)
	if err != nil {
		return refusef("%v", err)
	}
	wt, made := tree.Path, tree.Made
	if tree.Diverged {
		fmt.Fprintf(out, "the local branch %s and origin/%s each have a commit that the other lacks: the local branch stays as it is\n", info.Head, info.Head)
	}
	head, err := gitx.Head(wt)
	if err != nil {
		return fmt.Errorf("read the base commit of %s: %w", name, err)
	}
	run.Repos = append(run.Repos, store.Repo{
		Name: name, Path: repoPath, Worktree: wt, Branch: info.Head, Base: info.Base,
		BaseCommit: strings.TrimSpace(head), OwnWorktree: made, PR: ref.Number, FromPR: true,
	})
	if err := store.SaveRun(*run); err != nil {
		return err
	}
	how := "a new worktree"
	if !made {
		how = "the worktree that the branch had already"
	}
	fmt.Fprintf(out, "added pull request #%d of %s (%s) as repo %s: branch %s, %s at %s\n", ref.Number, ref.Remote, strings.ToLower(info.State), name, info.Head, how, wt)
	return nil
}

// prRemove takes one pull request out of a run. An entry that forge pr add made goes away with its worktree. An
// entry of the run that only got a number loses the number, and its worktree stays. The pull request and the
// branch stay as they are.
func (e Env) prRemove(args []string, out io.Writer) error {
	f, err := parseArgs(args, []string{"run"}, []string{"force"})
	if err != nil {
		return err
	}
	if len(f.pos) != 1 {
		return usagef("%s", prUse)
	}
	ref, ok := parsePRURL(f.pos[0])
	if !ok {
		return usagef("%q is not the URL of a pull request: write it as https://github.com/<owner>/<repo>/pull/<number>", f.pos[0])
	}
	run, unlock, err := e.prRun(f.get("run"))
	if err != nil {
		return err
	}
	defer unlock()
	at := slices.IndexFunc(run.Repos, func(rp store.Repo) bool {
		return rp.PR == ref.Number && strings.EqualFold(ownerRepo(rp.Path), ref.Remote)
	})
	if at < 0 {
		return refusef("the run has no pull request #%d of %s", ref.Number, ref.Remote)
	}
	rp := run.Repos[at]
	if !rp.FromPR {
		run.Repos[at].PR = 0
		if err := store.SaveRun(run); err != nil {
			return err
		}
		fmt.Fprintf(out, "repo %s no longer names pull request #%d. Its worktree stays: it is the worktree of the run\n", rp.Name, ref.Number)
		return nil
	}
	if err := e.removePRWorktree(run, rp, f.flag("force"), out); err != nil {
		return err
	}
	run.Repos = slices.Delete(run.Repos, at, at+1)
	if err := store.SaveRun(run); err != nil {
		return err
	}
	fmt.Fprintf(out, "removed pull request #%d of %s from the run. The pull request and the branch %s stay\n", ref.Number, ref.Remote, rp.Branch)
	return nil
}

// removePRWorktree deletes the worktree of an added pull request, with the rules of forge remove. A worktree that
// another run or another terminal uses stays, and so does one that forge may never delete. A worktree with
// uncommitted changes needs --force.
func (e Env) removePRWorktree(run store.Run, rp store.Repo, force bool, out io.Writer) error {
	if !exists(rp.Worktree) {
		return gitx.PruneWorktrees(rp.Path)
	}
	terms, err := e.Hc.Terminals()
	if err != nil {
		return fmt.Errorf("list terminals: %w", err)
	}
	used, err := otherRunWorktrees(run)
	if err != nil {
		return err
	}
	if reason := keepReason(run, rp, used, terms); reason != "" {
		fmt.Fprintf(out, "keep worktree %s: %s\n", rp.Worktree, reason)
		return nil
	}
	dirty, err := gitx.Dirty(rp.Worktree)
	if err != nil {
		return fmt.Errorf("check %s for changes: %w", rp.Worktree, err)
	}
	if len(dirty) > 0 && !force {
		return refusef("the worktree %s has %d uncommitted changes: commit them, or use --force to delete them", rp.Worktree, len(dirty))
	}
	// No round runs, so no conformance file of the run should be in a worktree. One can be left by a driver
	// that was killed, and it must not keep the worktree.
	if err := drive.RemoveConformTests(run); err != nil {
		fmt.Fprintf(out, "could not delete the conformance tests from the worktrees: %v\n", err)
	}
	if err := gitx.RemoveWorktree(rp.Path, rp.Worktree, force && len(dirty) > 0, e.Herdr); err != nil {
		return refusef("%v", err)
	}
	fmt.Fprintf(out, "deleted worktree %s\n", rp.Worktree)
	return nil
}
