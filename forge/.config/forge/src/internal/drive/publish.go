package drive

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"forge/internal/gitx"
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

// openPR is the open pull request of a branch, from gh pr list.
type openPR struct {
	Number int    `json:"number"`
	URL    string `json:"url"`
}

// publishStep is one command of a publish, for the error file.
type publishStep struct {
	command string
	err     error
}

// publishRepo pushes the branch of a repo and makes its pull request match the round. It pushes HEAD to origin.
// With no open pull request for the branch, it opens a draft one, with the pull request text of the round. An
// open pull request is never changed: its title and its body can hold the edits of the user. It returns the
// summary of what it did, or the step that failed.
func publishRepo(run store.Run, d *Deps, r store.Round, rp store.Repo) (string, *publishStep) {
	fail := func(command string, err error) (string, *publishStep) {
		return "", &publishStep{command: command, err: err}
	}
	branch, ok := publishBranch(rp)
	if !ok {
		return "nothing to publish: the branch is the base branch", nil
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
		return "nothing to publish: this round made no commit, and every commit is on origin", nil
	}
	if rp.PR > 0 {
		return publishToPR(d, rp, branch)
	}
	if _, err := runPublishCommand(rp.Worktree, "git", "push", "-u", "origin", "HEAD"); err != nil {
		return fail("git push -u origin HEAD", err)
	}
	listArgs := []string{"pr", "list", "--head", branch, "--state", "open", "--json", "number,url", "--limit", "1"}
	out, err := d.gh(rp.Worktree, listArgs...)
	if err != nil {
		return fail("gh "+strings.Join(listArgs, " "), err)
	}
	var open []openPR
	if err := json.Unmarshal([]byte(out), &open); err != nil {
		return fail("gh "+strings.Join(listArgs, " "), fmt.Errorf("the answer is not JSON: %w", err))
	}
	if len(open) > 0 {
		return fmt.Sprintf("pushed to %s. The pull request stays as it is: %s", branch, open[0].URL), nil
	}
	// The pull request text of the round describes the commit of the round. With no commit, it is not used.
	title, body, hasText := "", "", false
	if committed {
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
	url, err := d.gh(rp.Worktree, args...)
	if err != nil {
		return fail("gh "+strings.Join(args, " "), err)
	}
	return fmt.Sprintf("pushed to %s, and a draft pull request is open: %s", branch, lastLine(url)), nil
}

// publishToPR publishes a repo entry whose pull request has a number: the user added that pull request to the run
// with forge pr add. The program pushes to it only while it is open, and it never opens a new pull request for
// the entry. For a merged or closed pull request the commits stay in the worktree, and the summary says so.
func publishToPR(d *Deps, rp store.Repo, branch string) (string, *publishStep) {
	viewArgs := []string{"pr", "view", strconv.Itoa(rp.PR), "--json", "state,url"}
	command := "gh " + strings.Join(viewArgs, " ")
	out, err := d.gh(rp.Worktree, viewArgs...)
	if err != nil {
		return "", &publishStep{command: command, err: err}
	}
	var pr struct {
		State string `json:"state"`
		URL   string `json:"url"`
	}
	if err := json.Unmarshal([]byte(out), &pr); err != nil {
		return "", &publishStep{command: command, err: fmt.Errorf("the answer is not JSON: %w", err)}
	}
	if pr.State != "OPEN" {
		return fmt.Sprintf("no push to %s: the pull request #%d is not open (%s): %s. The commits stay in the worktree", branch, rp.PR, strings.ToLower(pr.State), pr.URL), nil
	}
	if _, err := runPublishCommand(rp.Worktree, "git", "push", "-u", "origin", "HEAD"); err != nil {
		return "", &publishStep{command: "git push -u origin HEAD", err: err}
	}
	return fmt.Sprintf("pushed to %s. The pull request stays as it is: %s", branch, pr.URL), nil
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
	summary, failed := publishRepo(*run, d, *r, *rp)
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
	return publishDone(run, d, r, id, summary)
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
