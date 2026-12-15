package drive

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"forge/internal/gitx"
	"forge/internal/refs"
	"forge/internal/store"
	"forge/internal/tasks"
)

// publishStop is the start of the stop reason of a round whose publish node failed.
const publishStop = "the publish waits for you"

// WaitsForPublish reports whether the round is stopped because a publish node failed.
func WaitsForPublish(r store.Round) bool {
	return r.Status == store.RoundStopped && !r.Closed && strings.HasPrefix(r.StopReason, publishStop)
}

// PublishErrorPath returns the file that holds the failed command of a publish node and its error.
func PublishErrorPath(run store.Run, n int, id string) string {
	return filepath.Join(run.RoundDir(n), id+".md")
}

// PublishErrorPaths returns the error files of the stopped publish nodes of a round.
func PublishErrorPaths(run store.Run, r store.Round) []string {
	var out []string
	for _, n := range r.Nodes {
		if n.Kind == store.KindPublish && n.Status == store.NodeStopped {
			out = append(out, PublishErrorPath(run, r.N, n.ID))
		}
	}
	return out
}

// publishTimeout bounds one command of a publish. A command that waits for a password or a dead network ends
// with an error, so the driver never hangs on it.
const publishTimeout = 2 * time.Minute

// runPublishCommand runs one command of a publish in dir and returns its trimmed stdout. It never asks for input:
// git and gh get no terminal prompt. A failure carries the trimmed stderr, and the stdout when it has text: a
// pre-push hook of the repo prints its cause there, and git itself then says only that the push failed.
func runPublishCommand(dir, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), publishTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GH_PROMPT_DISABLED=1")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return "", fmt.Errorf("%s: no answer after %s", cmd.String(), publishTimeout)
		}
		detail := strings.TrimSpace(stderr.String())
		if out := strings.TrimSpace(stdout.String()); out != "" {
			detail = strings.TrimSpace(detail + "\noutput of the command:\n" + out)
		}
		return "", fmt.Errorf("%s: %w: %s", cmd.String(), err, detail)
	}
	return strings.TrimSpace(stdout.String()), nil
}

// gh runs gh in dir with Deps.Gh, or with the real binary when Gh is nil.
func (d *Deps) gh(dir string, args ...string) (string, error) {
	if d.Gh != nil {
		return d.Gh(dir, args...)
	}
	return runPublishCommand(dir, "gh", args...)
}

// publishBranch returns the branch that the worktree of a repo is on, when the repo may be published: it has an
// origin remote, and its branch is not its base branch. The bool is false for a repo that is never published,
// for example a run that commits straight to main.
func publishBranch(rp store.Repo) (string, bool) {
	if _, err := gitx.Git(rp.Worktree, "remote", "get-url", "origin"); err != nil {
		return "", false
	}
	branch, err := gitx.CurrentBranch(rp.Worktree)
	if err != nil || branch == "" || branch == "HEAD" {
		return "", false
	}
	base := strings.TrimPrefix(rp.Base, "origin/")
	if branch == base || rp.Branch == base || (base == "" && (branch == "main" || branch == "master")) {
		return "", false
	}
	return branch, true
}

// unpushed returns the count of the commits of HEAD that are on no branch of origin.
func unpushed(worktree string) (int, error) {
	out, err := gitx.Git(worktree, "rev-list", "--count", "HEAD", "--not", "--remotes=origin")
	if err != nil {
		return 0, err
	}
	n := 0
	if _, err := fmt.Sscanf(out, "%d", &n); err != nil {
		return 0, fmt.Errorf("read the count of the commits that are not pushed: %q", out)
	}
	return n, nil
}

// addPublishNodes adds one publish node for each repo that may be published and that has a commit node in this
// round, or commits that are not on origin. Each publish node waits for the commit nodes. It returns the ids.
func addPublishNodes(run store.Run, r *store.Round, commits []string) ([]string, error) {
	var ids []string
	for _, rp := range run.Repos {
		if _, ok := publishBranch(rp); !ok {
			continue
		}
		if r.Node("commit-"+rp.Name) == nil {
			n, err := unpushed(rp.Worktree)
			if err != nil {
				return nil, err
			}
			if n == 0 {
				continue
			}
		}
		id := "publish-" + rp.Name
		if r.Node(id) == nil {
			node := newNode(id, store.StepExecute, store.KindPublish, commits)
			node.Repo = rp.Name
			node.Title = tasks.Title("publish", "", "", "", "", commitTitleRepo(run, rp.Name))
			r.Upsert(node)
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// prText reads the pull request text that this round wrote for a repo. The first line is the title, with its
// leading # removed. The rest is the body. ok is false when the round wrote no text for the repo.
func prText(run store.Run, r store.Round, repo string) (title, body string, ok bool, err error) {
	text, err := readOptional(prPath(run, r, repo))
	if err != nil {
		return "", "", false, err
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return "", "", false, nil
	}
	first, rest, _ := strings.Cut(text, "\n")
	title = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(first), "#"))
	if title == "" {
		return "", "", false, nil
	}
	return title, strings.TrimSpace(rest) + "\n", true, nil
}

// madeCommit reports whether the commit node of a repo made a commit in this round: the HEAD after the node
// differs from the HEAD at its start.
func madeCommit(run store.Run, r store.Round, repo string) (bool, error) {
	id := "commit-" + repo
	if r.Node(id) == nil {
		return false, nil
	}
	start, err := readOptional(commitStartHeadPath(run, r.N, id))
	if err != nil {
		return false, err
	}
	after, err := readOptional(commitAfterHeadPath(run, r.N, id))
	if err != nil {
		return false, err
	}
	start, after = strings.TrimSpace(start), strings.TrimSpace(after)
	return start != "" && after != "" && start != after, nil
}

// branchPR is one pull request of a branch, from gh pr list or gh pr view.
type branchPR struct {
	Number    int    `json:"number"`
	State     string `json:"state"`
	URL       string `json:"url"`
	Head      string `json:"headRefOid"`
	CreatedAt string `json:"createdAt"`
}

// publishStep is one command of a publish, for the error file.
type publishStep struct {
	command string
	err     error
}

// followUp is a move of a repo to a follow-up branch, after the pull request of its branch was merged.
type followUp struct {
	from       branchPR // the merged pull request
	old        string   // the branch before the move
	branch     string   // the follow-up branch
	number     int      // its number: 2 for <branch>-2
	base       string   // the base branch
	baseCommit string   // the commit of the base branch where the follow-up branch starts
	commits    int      // the count of the commits that moved
}

// publishResult is what one publish of a repo did. With moved set, the repo is on a follow-up branch and nothing is
// pushed yet: the commit node writes the text of the new pull request first. newPR is the number of a pull request
// that the publish opened for an entry of forge pr add, or 0.
type publishResult struct {
	summary string
	moved   *followUp
	newPR   int
}

// pullRequestOf returns the pull request that decides the publish of a repo: the one with the number of the entry,
// or else an open pull request of the branch, or else the newest pull request of the branch in any state. ok is
// false when the branch has none.
func pullRequestOf(d *Deps, rp store.Repo, branch string) (pr branchPR, ok bool, failed *publishStep) {
	if rp.PR > 0 {
		args := []string{"pr", "view", strconv.Itoa(rp.PR), "--json", "number,state,url,headRefOid"}
		command := "gh " + strings.Join(args, " ")
		out, err := d.gh(rp.Worktree, args...)
		if err != nil {
			return branchPR{}, false, &publishStep{command: command, err: err}
		}
		if err := json.Unmarshal([]byte(out), &pr); err != nil {
			return branchPR{}, false, &publishStep{command: command, err: fmt.Errorf("the answer is not JSON: %w", err)}
		}
		pr.Number = rp.PR
		return pr, true, nil
	}
	args := []string{"pr", "list", "--head", branch, "--state", "all", "--json", "number,state,url,headRefOid,createdAt"}
	command := "gh " + strings.Join(args, " ")
	out, err := d.gh(rp.Worktree, args...)
	if err != nil {
		return branchPR{}, false, &publishStep{command: command, err: err}
	}
	var all []branchPR
	if err := json.Unmarshal([]byte(out), &all); err != nil {
		return branchPR{}, false, &publishStep{command: command, err: fmt.Errorf("the answer is not JSON: %w", err)}
	}
	for _, p := range all {
		if p.State == "OPEN" {
			return p, true, nil
		}
	}
	// The times are in one ISO form, so the text order is the time order.
	for _, p := range all {
		if !ok || p.CreatedAt > pr.CreatedAt {
			pr, ok = p, true
		}
	}
	return pr, ok, nil
}

// textOnlyCommit reports whether the commit node of a repo ran again only for the pull request text.
func textOnlyCommit(r store.Round, repo string) bool {
	n := r.Node("commit-" + repo)
	return n != nil && n.TextOnly
}

// prNumberOf returns the number at the end of the URL of a pull request, or 0.
func prNumberOf(url string) int {
	n, err := strconv.Atoi(url[strings.LastIndex(url, "/")+1:])
	if err != nil {
		return 0
	}
	return n
}

// publishRepo pushes the branch of a repo and makes its pull request match the round. It reads the pull request
// of the branch first. An open one gets the push and is never changed: its title and its body can hold the edits
// of the user. With none, or with a closed one, it pushes and opens a draft one, with the pull request text of the
// round. A merged one starts a move to a follow-up branch (see moveToFollowUp): then nothing is pushed in this
// call. A closed pull request with a number of forge pr add gets no push. It returns what it did, or the step
// that failed.
func publishRepo(run store.Run, d *Deps, r store.Round, rp store.Repo) (publishResult, *publishStep) {
	done := func(format string, a ...any) (publishResult, *publishStep) {
		return publishResult{summary: fmt.Sprintf(format, a...)}, nil
	}
	fail := func(command string, err error) (publishResult, *publishStep) {
		return publishResult{}, &publishStep{command: command, err: err}
	}
	branch, ok := publishBranch(rp)
	if !ok {
		return done("nothing to publish: the branch is the base branch")
	}
	committed, err := madeCommit(run, r, rp.Name)
	if err != nil {
		return fail("read the commit of this round", err)
	}
	ahead, err := unpushed(rp.Worktree)
	if err != nil {
		return fail("git rev-list --count HEAD --not --remotes=origin", err)
	}
	if !committed && ahead == 0 {
		return done("nothing to publish: this round made no commit, and every commit is on origin")
	}
	pr, has, failed := pullRequestOf(d, rp, branch)
	if failed != nil {
		return publishResult{}, failed
	}
	if has && pr.State == "MERGED" {
		return moveToFollowUp(rp, branch, pr)
	}
	if rp.PR > 0 && pr.State != "OPEN" {
		return done("no push to %s: the pull request #%d is not open (%s): %s. The commits stay in the worktree", branch, rp.PR, strings.ToLower(pr.State), pr.URL)
	}
	if _, err := runPublishCommand(rp.Worktree, "git", "push", "-u", "origin", "HEAD"); err != nil {
		return fail("git push -u origin HEAD", err)
	}
	if has && pr.State == "OPEN" {
		return done("pushed to %s. The pull request stays as it is: %s", branch, pr.URL)
	}
	// The pull request text of the round describes the commit of the round, or the commits that moved to a follow-up
	// branch. With neither, it is not used.
	title, body, hasText := "", "", false
	if committed || textOnlyCommit(r, rp.Name) {
		if title, body, hasText, err = prText(run, r, rp.Name); err != nil {
			return fail("read "+prPath(run, r, rp.Name), err)
		}
	}
	bodyPath := filepath.Join(run.RoundDir(r.N), "PR.body-"+rp.Name+".md")
	if hasText {
		if err := writeText(bodyPath, body); err != nil {
			return fail("write "+bodyPath, err)
		}
	}
	args := []string{"pr", "create", "--draft", "--base", strings.TrimPrefix(firstNonEmpty(rp.Base, "main"), "origin/"), "--head", branch}
	if hasText {
		args = append(args, "--title", title, "--body-file", bodyPath)
	} else {
		args = append(args, "--fill")
	}
	out, err := d.gh(rp.Worktree, args...)
	if err != nil {
		return fail("gh "+strings.Join(args, " "), err)
	}
	url := lastLine(out)
	res := publishResult{summary: fmt.Sprintf("pushed to %s, and a draft pull request is open: %s", branch, url)}
	if rp.FromPR {
		// An entry of forge pr add names its pull request by number. Its old one is merged, so it gets the new one.
		res.newPR = prNumberOf(url)
	}
	return res, nil
}

// firstFollowUp is the number of the first follow-up branch: the first branch of an entry counts as 1.
const firstFollowUp = 2

// commitID matches a full commit id of git: 40 hex characters, or 64 in a SHA-256 repo.
var commitID = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// followUpName returns the name and the number of the next follow-up branch of a repo: <first branch>-2, or the
// next number that neither the local repo nor origin has.
func followUpName(rp store.Repo, branch string) (string, int, *publishStep) {
	root := branch
	if rp.FollowUp > 0 {
		root = strings.TrimSuffix(branch, "-"+strconv.Itoa(rp.FollowUp))
	}
	for n := max(rp.FollowUp+1, firstFollowUp); ; n++ {
		name := root + "-" + strconv.Itoa(n)
		if _, err := gitx.Git(rp.Worktree, "show-ref", "--verify", "--quiet", "refs/heads/"+name); err == nil {
			continue
		}
		out, err := runPublishCommand(rp.Worktree, "git", "ls-remote", "origin", "refs/heads/"+name)
		if err != nil {
			return "", 0, &publishStep{command: "git ls-remote origin refs/heads/" + name, err: err}
		}
		if out == "" {
			return name, n, nil
		}
	}
}

// moveToFollowUp moves the commits of a repo to a follow-up branch, because the pull request of its branch is
// merged: a push to that branch would not reach the base, and a new pull request from it would hold the merged
// commits again. The follow-up branch starts at the base branch of origin, and gets the commits after the head of
// the merged pull request. A cherry-pick that fails is taken back: the worktree is on the old branch again, and the
// step that failed names the files with a conflict. Nothing is pushed here.
func moveToFollowUp(rp store.Repo, branch string, pr branchPR) (publishResult, *publishStep) {
	git := func(args ...string) (string, error) {
		return runPublishCommand(rp.Worktree, "git", args...)
	}
	fail := func(command string, err error) (publishResult, *publishStep) {
		return publishResult{}, &publishStep{command: command, err: err}
	}
	// The head goes to git as an argument, and it comes from GitHub. Only a full commit id is taken, so git can
	// never read it as an option.
	if !commitID.MatchString(pr.Head) {
		return fail("read the head commit of the merged pull request", fmt.Errorf("gh gave %q as the head commit of the pull request #%d, which is not a commit id", pr.Head, pr.Number))
	}
	base := strings.TrimPrefix(firstNonEmpty(rp.Base, "main"), "origin/")
	if _, err := git("fetch", "origin", base); err != nil {
		return fail("git fetch origin "+base, err)
	}
	baseCommit, err := git("rev-parse", "FETCH_HEAD")
	if err != nil {
		return fail("git rev-parse FETCH_HEAD", err)
	}
	// The head of the pull request can be a commit that the local repo lacks, when another person pushed to the
	// branch. GitHub keeps it under refs/pull/<n>/head. Another host may not, so the check below decides.
	pullRef := fmt.Sprintf("refs/pull/%d/head", pr.Number)
	_, fetchErr := git("fetch", "origin", pullRef)
	if _, err := git("cat-file", "-e", pr.Head+"^{commit}"); err != nil {
		return fail("git cat-file -e "+pr.Head, errors.Join(fmt.Errorf("the head of the merged pull request #%d is not in the local repo: %w", pr.Number, err), fetchErr))
	}
	list, err := git("rev-list", "--reverse", pr.Head+"..HEAD")
	if err != nil {
		return fail("git rev-list --reverse "+pr.Head+"..HEAD", err)
	}
	commits := strings.Fields(list)
	if len(commits) == 0 {
		return publishResult{summary: fmt.Sprintf("no push to %s: the pull request #%d is merged, and the branch has no commit after it: %s", branch, pr.Number, pr.URL)}, nil
	}
	name, number, failed := followUpName(rp, branch)
	if failed != nil {
		return publishResult{}, failed
	}
	if _, err := git("switch", "-c", name, "--no-track", baseCommit); err != nil {
		return fail("git switch -c "+name+" --no-track "+baseCommit, err)
	}
	// back puts the worktree on the old branch again and deletes the follow-up branch.
	back := func() error {
		if _, err := git("switch", branch); err != nil {
			return err
		}
		_, err := git("branch", "-D", name)
		return err
	}
	if _, err := git(append([]string{"cherry-pick", "--empty=drop"}, commits...)...); err != nil {
		files, filesErr := git("diff", "--name-only", "--diff-filter=U")
		_, abortErr := git("cherry-pick", "--abort")
		detail := errors.Join(fmt.Errorf("%w\nfiles with a conflict:\n%s", err, orNone(files)), filesErr, abortErr, back())
		return fail(fmt.Sprintf("git cherry-pick of %d commits of %s onto %s", len(commits), branch, base), detail)
	}
	count, err := git("rev-list", "--count", baseCommit+"..HEAD")
	if err != nil {
		return fail("git rev-list --count "+baseCommit+"..HEAD", errors.Join(err, back()))
	}
	moved, err := strconv.Atoi(count)
	if err != nil {
		return fail("git rev-list --count "+baseCommit+"..HEAD", errors.Join(fmt.Errorf("read the count of the moved commits: %q", count), back()))
	}
	if moved == 0 {
		// Each commit was empty on the base: the base has the changes already.
		if err := back(); err != nil {
			return fail("git switch "+branch, err)
		}
		return publishResult{summary: fmt.Sprintf("no push to %s: the pull request #%d is merged, and %s has the changes of the branch already: %s", branch, pr.Number, base, pr.URL)}, nil
	}
	return publishResult{moved: &followUp{from: pr, old: branch, branch: name, number: number, base: base, baseCommit: baseCommit, commits: moved}}, nil
}

// publishLines lists the result of each publish node of the round, for the report.
func publishLines(r store.Round) []string {
	var out []string
	for _, n := range r.Nodes {
		if n.Kind != store.KindPublish {
			continue
		}
		switch {
		case n.Status == store.NodeDone:
			out = append(out, n.Repo+": "+n.Summary)
		case n.LastError != "":
			out = append(out, n.Repo+": not published: "+firstLine(n.LastError))
		default:
			out = append(out, n.Repo+": not published yet")
		}
	}
	return out
}

// firstNonEmpty returns the first string that is not empty, or "".
func firstNonEmpty(items ...string) string {
	for _, it := range items {
		if it != "" {
			return it
		}
	}
	return ""
}

// lastLine returns the last line of text that is not empty.
func lastLine(text string) string {
	lines := splitLines(text)
	if len(lines) == 0 {
		return ""
	}
	return lines[len(lines)-1]
}

// repoLeftSummary is the summary of a publish node whose repo entry is no longer in the run.
const repoLeftSummary = "no push: the repo left the run. Its commits stay on its branch"

// runPublish runs one publish node to its end. A failed command writes the error file and stops the round: the
// user sees it in the chat of the run, fixes the cause, and forge resume runs the node again.
func runPublish(run *store.Run, d *Deps, r *store.Round, id string) error {
	node := r.Node(id)
	rp := repoByName(*run, node.Repo)
	node.Started = d.stamp()
	if err := logLine(run, d, r.N, id, "start", fmt.Sprintf("try %d", node.Tries+1)); err != nil {
		return err
	}
	if rp == nil {
		// The entry left the run after the round made this node, for example through forge pr clean after its pull
		// request was merged. Nothing can be pushed from here. The node ends, so that the round reaches its report:
		// an error here would end the driver at each resume.
		node.Ended = d.stamp()
		return publishDone(run, d, r, id, repoLeftSummary)
	}
	res, failed := publishRepo(*run, d, *r, *rp)
	node.Ended = d.stamp()
	if failed != nil {
		node.Tries++
		node.LastError = failed.err.Error()
		node.Status = store.NodeStopped
		path := PublishErrorPath(*run, r.N, id)
		text := fmt.Sprintf("# The publish of %s failed\n\nWorktree: %s\n\nCommand:\n\n    %s\n\nError:\n\n    %s\n\nFix the cause. Then run `forge resume --run %s`: the publish runs again.\n",
			rp.Name, rp.Worktree, failed.command, strings.ReplaceAll(failed.err.Error(), "\n", "\n    "), run.Dir)
		if err := writeText(path, text); err != nil {
			return err
		}
		if err := logLine(run, d, r.N, id, "failed", fmt.Sprintf("try %d: %s: %s", node.Tries, failed.command, firstLine(failed.err.Error()))); err != nil {
			return err
		}
		return stopRound(run, d, r, fmt.Sprintf("%s: %s: %s failed. Read %s", publishStop, rp.Name, failed.command, path))
	}
	if res.moved != nil {
		return applyFollowUp(run, d, r, id, rp.Name, *res.moved)
	}
	if res.newPR > 0 {
		rp.PR = res.newPR
		if err := store.SaveRun(*run); err != nil {
			return err
		}
	}
	return publishDone(run, d, r, id, res.summary)
}

// applyFollowUp records a move of a repo to a follow-up branch, and puts two nodes back in the queue. The entry of
// the repo gets the new branch and the new base commit, so that the pull request range of a commit node starts at
// the follow-up branch. The commit node of the repo runs again for the pull request text only: the text of the
// round describes the range of the merged pull request. The publish node runs again after it, and then it pushes
// the follow-up branch and opens its pull request.
func applyFollowUp(run *store.Run, d *Deps, r *store.Round, id, repo string, fu followUp) error {
	rp := repoByName(*run, repo)
	rp.Branch, rp.BaseCommit, rp.FollowUp, rp.MovedInRound = fu.branch, fu.baseCommit, fu.number, r.N
	// An entry of forge pr add named the merged pull request. It gets the number of the new one when that one opens.
	rp.PR = 0
	if err := store.SaveRun(*run); err != nil {
		return err
	}
	if r.BaseCommits == nil {
		r.BaseCommits = map[string]string{}
	}
	r.BaseCommits[repo] = fu.baseCommit
	commitID := "commit-" + repo
	// The commits of the round have new ids on the follow-up branch. The range of the commit node starts at the
	// follow-up branch, so the report lists the moved commits and no commit of the base branch.
	if err := writeText(commitStartHeadPath(*run, r.N, commitID), fu.baseCommit+"\n"); err != nil {
		return err
	}
	if c := r.Node(commitID); c != nil {
		c.TextOnly = true
		if err := bump(run, d, r, commitID); err != nil {
			return err
		}
	} else {
		var deps []string
		if r.Node("review") != nil {
			deps = []string{"review"}
		}
		c := newNode(commitID, store.StepExecute, store.KindCommit, deps)
		c.Repo, c.TextOnly = repo, true
		c.Title = tasks.Title("commit", "", "", "", "", commitTitleRepo(*run, repo))
		r.Upsert(c)
	}
	node := r.Node(id)
	addDep(node, commitID)
	node.Status = store.NodeWaiting
	note := fmt.Sprintf("the pull request #%d of %s is merged: %s. Moved %d commit(s) to the new branch %s, which starts at %s. The commit node writes the text of the new pull request, then the publish runs again",
		fu.from.Number, fu.old, fu.from.URL, fu.commits, fu.branch, fu.base)
	if err := logLine(run, d, r.N, id, "notice", note); err != nil {
		return err
	}
	// The note tells the agents of a later round why the repo is on another branch. A failed write is no reason to
	// stop the publish: the log has the same text.
	ref := fmt.Sprintf("%s: PR %s (repo %s, branch %s) is merged. Forge moved %d commit(s) of the run to the new branch %s, which starts at %s.",
		d.now().Format("2006-01-02"), fu.from.URL, repo, fu.old, fu.commits, fu.branch, fu.base)
	if _, err := refs.AddFrom(run.Dir, []string{ref}, run.Dir, refs.DefaultDeps()); err != nil {
		return logLine(run, d, r.N, id, "notice", "could not add the note of the move to the references: "+err.Error())
	}
	return nil
}

// publishDone ends a publish node as done, with the summary of what it did.
func publishDone(run *store.Run, d *Deps, r *store.Round, id, summary string) error {
	node := r.Node(id)
	node.Status = store.NodeDone
	node.Summary = summary
	node.LastError = ""
	if err := logLine(run, d, r.N, id, "notice", summary); err != nil {
		return err
	}
	return logLine(run, d, r.N, id, "done", node.Title)
}
