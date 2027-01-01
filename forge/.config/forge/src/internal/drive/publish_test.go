package drive

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"forge/internal/store"
)

// fakeGh plays gh for the publish node. It records each call, answers pr list with open, and fails the command
// named in failOn.
type fakeGh struct {
	calls  [][]string
	open   string
	failOn string
	// view is the answer to pr view, for a repo entry whose pull request has a number.
	view string
	// lists holds the answer to pr list for one head branch. A branch that is not here gets open.
	lists map[string]string
}

func (g *fakeGh) run(dir string, args ...string) (string, error) {
	g.calls = append(g.calls, args)
	if g.failOn != "" && len(args) > 1 && args[1] == g.failOn {
		return "", fmt.Errorf("gh pr %s: HTTP 401: Bad credentials", g.failOn)
	}
	if args[1] == "list" {
		for i, a := range args {
			if a == "--head" && i+1 < len(args) && g.lists[args[i+1]] != "" {
				return g.lists[args[i+1]], nil
			}
		}
		if g.open == "" {
			return "[]", nil
		}
		return g.open, nil
	}
	if args[1] == "view" {
		return g.view, nil
	}
	return "https://github.com/o/app/pull/7", nil
}

// called returns the arguments of the first gh pr <verb> call, or nil.
func (g *fakeGh) called(verb string) []string {
	for _, c := range g.calls {
		if len(c) > 1 && c[1] == verb {
			return c
		}
	}
	return nil
}

// publishEnv is an env whose repo has a bare origin and is on the branch fix/TEST-1, with a fake gh.
func publishEnv(t *testing.T) (*env, *fakeGh, string) {
	t.Helper()
	e := newEnv(t, "auto")
	e.config("true")
	origin := filepath.Join(t.TempDir(), "origin.git")
	gitRun(t, e.run.Main, "init", "-q", "--bare", origin)
	gitRun(t, e.run.Main, "remote", "add", "origin", origin)
	gitRun(t, e.run.Main, "push", "-q", "origin", "main")
	gitRun(t, e.run.Main, "checkout", "-q", "-b", "fix/TEST-1")
	gh := &fakeGh{}
	e.d.Gh = gh.run
	return e, gh, origin
}

// toPublish runs round 1 to the end of the commit node: the commit is made and the PR text is written.
func (e *env) toPublish() {
	e.t.Helper()
	e.toReview()
	e.out("review", "SKILLS: technical, code-review\n## Risks\n- none\nSUMMARY: review passed\nVERDICT: pass\nCOMPARE: match\nSTATUS: done\n")
	e.tick()
	e.commitAll()
	writeTo(e.t, e.run.PRPath(1), "# fix: add the row\n\n## What\nThe row is added.\n")
	e.out("commit-app", "SUMMARY: committed\nSTATUS: done\n")
	e.tick()
}

// TestPublishPushesAndOpensDraftPR checks the publish of a repo with no open pull request: the branch is on
// origin, and gh opens a draft pull request with the title and the body of the PR text of the round.
func TestPublishPushesAndOpensDraftPR(t *testing.T) {
	e, gh, origin := publishEnv(t)
	e.toPublish()
	if r := e.latest(); r.Status != store.RoundDone || e.node("publish-app").Status != store.NodeDone {
		t.Fatalf("round = %s, publish = %s; want both done", r.Status, e.node("publish-app").Status)
	}
	if got, want := gitOut(t, origin, "rev-parse", "refs/heads/fix/TEST-1"), gitOut(t, e.run.Worktree, "rev-parse", "HEAD"); got != want {
		t.Fatalf("origin has %s, want the HEAD %s", got, want)
	}
	create := strings.Join(gh.called("create"), " ")
	for _, want := range []string{"--draft", "--base main", "--head fix/TEST-1", "--title fix: add the row", "--body-file"} {
		if !strings.Contains(create, want) {
			t.Fatalf("gh pr create = %q, lacks %q", create, want)
		}
	}
	body, err := os.ReadFile(filepath.Join(e.run.RoundDir(1), "PR.body-app.md"))
	if err != nil || strings.Contains(string(body), "# fix: add the row") || !strings.Contains(string(body), "The row is added.") {
		t.Fatalf("body file = %q, %v; want the text with no title line", body, err)
	}
	if gh.called("edit") != nil {
		t.Fatal("gh pr edit ran with no open pull request")
	}
	report, _ := os.ReadFile(e.run.ReportPath(1))
	if !strings.Contains(string(report), "## Published") {
		t.Fatalf("the report has no Published section:\n%s", report)
	}
}

// TestPublishLeavesOpenPRAsItIs checks the publish of a repo whose branch has an open pull request: the commit
// is on origin, no new pull request is made, and the open one keeps its title and its body.
func TestPublishLeavesOpenPRAsItIs(t *testing.T) {
	e, gh, origin := publishEnv(t)
	gh.open = `[{"number":7,"state":"OPEN","url":"https://github.com/o/app/pull/7"}]`
	e.toPublish()
	if gh.called("create") != nil {
		t.Fatal("gh pr create ran for a branch with an open pull request")
	}
	if edit := gh.called("edit"); edit != nil {
		t.Fatalf("gh pr edit ran for an open pull request: %q", edit)
	}
	if got, want := gitOut(t, origin, "rev-parse", "refs/heads/fix/TEST-1"), gitOut(t, e.run.Worktree, "rev-parse", "HEAD"); got != want {
		t.Fatalf("origin has %s, want the HEAD %s", got, want)
	}
	if got := e.node("publish-app").Summary; !strings.Contains(got, "stays as it is: https://github.com/o/app/pull/7") {
		t.Fatalf("publish summary = %q", got)
	}
}

// TestPublishFailureStopsRoundAndResumeRunsItAgain checks a failed publish: the round stops and waits for the
// user with the error file, and a resume runs the publish node again.
func TestPublishFailureStopsRoundAndResumeRunsItAgain(t *testing.T) {
	e, gh, _ := publishEnv(t)
	gh.failOn = "create"
	e.toPublish()
	r := e.latest()
	if !WaitsForPublish(r) {
		t.Fatalf("round = %s, reason %q; want a round that waits after a failed publish", r.Status, r.StopReason)
	}
	paths := PublishErrorPaths(e.run, r)
	if len(paths) != 1 {
		t.Fatalf("error files = %v, want 1", paths)
	}
	text, _ := os.ReadFile(paths[0])
	for _, want := range []string{"gh pr create", "Bad credentials", "forge resume"} {
		if !strings.Contains(string(text), want) {
			t.Fatalf("the error file lacks %q:\n%s", want, text)
		}
	}
	gh.failOn = ""
	if err := Resume(e.run); err != nil {
		t.Fatal(err)
	}
	e.tick()
	if r := e.latest(); r.Status != store.RoundDone || e.node("publish-app").Status != store.NodeDone {
		t.Fatalf("after the resume: round = %s, publish = %s; want both done", r.Status, e.node("publish-app").Status)
	}
}

// TestNoPublishNodeOnBaseBranchOrWithoutOrigin checks the two repos that are never published: a repo on its base
// branch, and a repo with no origin remote.
func TestNoPublishNodeOnBaseBranchOrWithoutOrigin(t *testing.T) {
	t.Run("on the base branch", func(t *testing.T) {
		e, gh, _ := publishEnv(t)
		gitRun(t, e.run.Main, "checkout", "-q", "main")
		e.finishSimple()
		if r := e.latest(); r.Node("publish-app") != nil || r.Status != store.RoundDone {
			t.Fatalf("round on main: publish node = %v, status = %s", r.Node("publish-app"), r.Status)
		}
		if len(gh.calls) != 0 {
			t.Fatalf("gh ran for a repo on its base branch: %v", gh.calls)
		}
	})
	t.Run("no origin", func(t *testing.T) {
		e := newEnv(t, "auto")
		e.config("true")
		gitRun(t, e.run.Main, "checkout", "-q", "-b", "fix/TEST-1")
		e.finishSimple()
		if r := e.latest(); r.Node("publish-app") != nil || r.Status != store.RoundDone {
			t.Fatalf("round with no origin: publish node = %v, status = %s", r.Node("publish-app"), r.Status)
		}
	})
}

// TestPublishSkipsRepoWithNoCommitAndNothingToPush checks a repo whose commit node ended with no commit and whose
// commits are all on origin: nothing is pushed, and the pull request text of the round is not used.
func TestPublishSkipsRepoWithNoCommitAndNothingToPush(t *testing.T) {
	e, gh, _ := publishEnv(t)
	gitRun(t, e.run.Main, "push", "-q", "-u", "origin", "fix/TEST-1")
	e.toReview()
	e.out("review", "SKILLS: technical, code-review\n## Risks\n- none\nSUMMARY: review passed\nVERDICT: pass\nCOMPARE: match\nSTATUS: done\n")
	e.tick()
	if err := os.Remove(filepath.Join(e.run.Worktree, "x.txt")); err != nil {
		t.Fatal(err)
	}
	writeTo(t, e.run.PRPath(1), "# fix: add the row\n\nbody\n")
	e.out("commit-app", "STATUS: done\n")
	e.tick()
	if got := e.node("publish-app"); got.Status != store.NodeDone || !strings.Contains(got.Summary, "nothing to publish") {
		t.Fatalf("publish = %s, %q; want done with nothing to publish", got.Status, got.Summary)
	}
	if len(gh.calls) != 0 {
		t.Fatalf("gh ran with nothing to publish: %v", gh.calls)
	}
}

// numberedPR gives the repo of the run the number of a pull request, as forge pr add does.
func (e *env) numberedPR(n int) {
	e.t.Helper()
	e.run.Repos[0].PR = n
	if err := store.SaveRun(e.run); err != nil {
		e.t.Fatal(err)
	}
}

// originHas reports whether the bare origin has the branch.
func originHas(origin, branch string) bool {
	return exec.Command("git", "-C", origin, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch).Run() == nil
}

// TestPublishPushesToAnAddedPullRequestAndOpensNoOther checks the publish of a repo entry whose pull request has a
// number: the program asks for that pull request by its number, pushes, and never opens or lists another one.
func TestPublishPushesToAnAddedPullRequestAndOpensNoOther(t *testing.T) {
	e, gh, origin := publishEnv(t)
	e.numberedPR(7)
	gh.view = `{"state":"OPEN","url":"https://github.com/o/app/pull/7"}`
	e.toPublish()
	if view := strings.Join(gh.called("view"), " "); !strings.Contains(view, "pr view 7 --json number,state,url,headRefOid") {
		t.Fatalf("gh pr view = %q, want the pull request 7", view)
	}
	if gh.called("create") != nil || gh.called("list") != nil {
		t.Fatalf("gh ran %v, want no create and no list for a pull request with a number", gh.calls)
	}
	if got, want := gitOut(t, origin, "rev-parse", "refs/heads/fix/TEST-1"), gitOut(t, e.run.Worktree, "rev-parse", "HEAD"); got != want {
		t.Fatalf("origin has %s, want the HEAD %s", got, want)
	}
	if got := e.node("publish-app").Summary; !strings.Contains(got, "pushed to fix/TEST-1. The pull request stays as it is: https://github.com/o/app/pull/7") {
		t.Fatalf("publish summary = %q", got)
	}
}

// TestPublishDoesNotPushToAPullRequestThatIsClosed checks a repo entry whose pull request was closed with no merge:
// the program does not push, opens no new pull request, and the round ends with the reason in the publish summary.
func TestPublishDoesNotPushToAPullRequestThatIsClosed(t *testing.T) {
	e, gh, origin := publishEnv(t)
	e.numberedPR(7)
	gh.view = `{"state":"CLOSED","url":"https://github.com/o/app/pull/7"}`
	e.toPublish()
	if r := e.latest(); r.Status != store.RoundDone || e.node("publish-app").Status != store.NodeDone {
		t.Fatalf("round = %s, publish = %s; want both done", r.Status, e.node("publish-app").Status)
	}
	if originHas(origin, "fix/TEST-1") {
		t.Fatal("the branch is on origin: the program pushed to a pull request that is not open")
	}
	if gh.called("create") != nil {
		t.Fatal("gh pr create ran for a repo entry whose pull request has a number")
	}
	if got := e.node("publish-app").Summary; !strings.Contains(got, "no push to fix/TEST-1: the pull request #7 is not open (closed)") {
		t.Fatalf("publish summary = %q", got)
	}
}

// TestPublishOfARepoThatLeftTheRunEndsTheRound checks a publish node whose repo entry left the run after the
// publish failed, as forge pr clean does for a merged pull request: a resume ends the node with the reason, and
// the round reaches its report.
func TestPublishOfARepoThatLeftTheRunEndsTheRound(t *testing.T) {
	e, gh, _ := publishEnv(t)
	gh.failOn = "create"
	e.toPublish()
	if r := e.latest(); !WaitsForPublish(r) {
		t.Fatalf("round = %s, reason %q; want a round that waits after a failed publish", r.Status, r.StopReason)
	}
	run, err := store.LoadRun(e.run.Dir)
	if err != nil {
		t.Fatal(err)
	}
	run.Repos = nil
	if err := store.SaveRun(run); err != nil {
		t.Fatal(err)
	}
	if err := Resume(e.run); err != nil {
		t.Fatal(err)
	}
	e.tick()
	got := e.node("publish-app")
	if r := e.latest(); r.Status != store.RoundDone || got.Status != store.NodeDone {
		t.Fatalf("after the resume: round = %s, publish = %s; want both done", r.Status, got.Status)
	}
	if !strings.Contains(got.Summary, "no push: the repo left the run") {
		t.Fatalf("publish summary = %q, want the reason that the repo left the run", got.Summary)
	}
	report, _ := os.ReadFile(e.run.ReportPath(1))
	if !strings.Contains(string(report), "app: no push: the repo left the run") {
		t.Fatalf("the report does not say that the repo was not pushed:\n%s", report)
	}
}

// TestPublishFailureFileHoldsTheOutputOfAPrePushHook checks a push that a pre-push hook of the repo refuses: the
// hook prints its cause to stdout, and the error file shows that text, not only the last line of git.
func TestPublishFailureFileHoldsTheOutputOfAPrePushHook(t *testing.T) {
	e, _, _ := publishEnv(t)
	hooks := filepath.Join(t.TempDir(), "hooks")
	writeTo(t, filepath.Join(hooks, "pre-push"), "#!/bin/sh\necho 'unused export: oldHelper'\nexit 1\n")
	if err := os.Chmod(filepath.Join(hooks, "pre-push"), 0o755); err != nil {
		t.Fatal(err)
	}
	gitRun(t, e.run.Main, "config", "core.hooksPath", hooks)
	e.toPublish()
	r := e.latest()
	if !WaitsForPublish(r) {
		t.Fatalf("round = %s, reason %q; want a round that waits after a failed publish", r.Status, r.StopReason)
	}
	paths := PublishErrorPaths(e.run, r)
	if len(paths) != 1 {
		t.Fatalf("error files = %v, want 1", paths)
	}
	text, _ := os.ReadFile(paths[0])
	for _, want := range []string{"git push -u origin HEAD", "unused export: oldHelper"} {
		if !strings.Contains(string(text), want) {
			t.Fatalf("the error file lacks %q:\n%s", want, text)
		}
	}
}

// mergedPullRequest makes the state after a merge of the pull request #7 of fix/TEST-1: the branch is on origin with
// one commit, and main of origin has the same change as one new commit, as a squash merge makes it. extra is one
// more file that main of origin gets, as path and text, or "" for none. It returns the gh answer for that pull
// request, with the head commit of the branch.
func mergedPullRequest(t *testing.T, e *env, extraPath, extraText string) string {
	t.Helper()
	main := e.run.Main
	// The program runs git cherry-pick, which makes commits: the repo of the test needs a committer.
	gitRun(t, main, "config", "user.name", "t")
	gitRun(t, main, "config", "user.email", "t@t")
	writeTo(t, filepath.Join(main, "old.txt"), "old work\n")
	gitRun(t, main, "add", "-A")
	gitRun(t, main, "commit", "-q", "-m", "fix: the old work")
	gitRun(t, main, "push", "-q", "origin", "fix/TEST-1")
	head := gitOut(t, main, "rev-parse", "HEAD")
	gitRun(t, main, "checkout", "-q", "main")
	writeTo(t, filepath.Join(main, "old.txt"), "old work\n")
	if extraPath != "" {
		writeTo(t, filepath.Join(main, extraPath), extraText)
	}
	gitRun(t, main, "add", "-A")
	gitRun(t, main, "commit", "-q", "-m", "fix: the old work (#7)")
	gitRun(t, main, "push", "-q", "origin", "main")
	gitRun(t, main, "checkout", "-q", "fix/TEST-1")
	return fmt.Sprintf(`{"number":7,"state":"MERGED","url":"https://github.com/o/app/pull/7","headRefOid":%q,"createdAt":"2026-11-01T00:00:00Z"}`, head)
}

// repoOfRun returns the first repo entry of the run, as run.json has it now.
func (e *env) repoOfRun() store.Repo {
	e.t.Helper()
	run, err := store.LoadRun(e.run.Dir)
	if err != nil {
		e.t.Fatal(err)
	}
	return run.Repos[0]
}

// TestPublishMovesToAFollowUpBranchAfterAMerge checks a repo whose pull request was merged before the round made
// its commit: the commit moves to the branch fix/TEST-1-2, which starts at main of origin, the commit node runs
// again for the text of the new pull request, and the publish then pushes that branch and opens its pull request.
// The merged branch gets no push.
func TestPublishMovesToAFollowUpBranchAfterAMerge(t *testing.T) {
	e, gh, origin := publishEnv(t)
	merged := mergedPullRequest(t, e, "", "")
	mergedHead := gitOut(t, origin, "rev-parse", "refs/heads/fix/TEST-1")
	gh.lists = map[string]string{"fix/TEST-1": "[" + merged + "]"}
	e.toPublish()

	rp := e.repoOfRun()
	mainHead := gitOut(t, origin, "rev-parse", "refs/heads/main")
	if rp.Branch != "fix/TEST-1-2" || rp.FollowUp != 2 || rp.MovedInRound != 1 || rp.BaseCommit != mainHead {
		t.Fatalf("entry = branch %q, follow-up %d, moved in round %d, base commit %q; want fix/TEST-1-2, 2, 1, and the head of main %s", rp.Branch, rp.FollowUp, rp.MovedInRound, rp.BaseCommit, mainHead)
	}
	if got := gitOut(t, e.run.Worktree, "branch", "--show-current"); got != "fix/TEST-1-2" {
		t.Fatalf("the worktree is on %q, want fix/TEST-1-2", got)
	}
	if originHas(origin, "fix/TEST-1-2") {
		t.Fatal("the follow-up branch is on origin before the commit node wrote the pull request text")
	}
	task := e.lastStart("commit-app").Task
	for _, want := range []string{"Nothing is left to commit", "git log " + mainHead + "..HEAD", "Branch: fix/TEST-1-2"} {
		if !strings.Contains(task, want) {
			t.Fatalf("the second commit task lacks %q:\n%s", want, task)
		}
	}

	writeTo(t, e.run.PRPath(1), "# fix: add the row after the merge\n\n## What\nOnly the new row.\n")
	e.out("commit-app", "## Commit\nnothing to commit\nSUMMARY: wrote the pull request text\nSTATUS: done\n")
	e.tick()
	if r := e.latest(); r.Status != store.RoundDone || e.node("publish-app").Status != store.NodeDone {
		t.Fatalf("round = %s, publish = %s (%s); want both done", r.Status, e.node("publish-app").Status, e.node("publish-app").LastError)
	}
	if got := gitOut(t, origin, "rev-parse", "refs/heads/fix/TEST-1"); got != mergedHead {
		t.Fatalf("origin has %s for the merged branch, want it as it was: %s", got, mergedHead)
	}
	if got := gitOut(t, origin, "rev-parse", "refs/heads/fix/TEST-1-2~1"); got != mainHead {
		t.Fatalf("the follow-up branch of origin starts at %s, want the head of main %s", got, mainHead)
	}
	if got := gitOut(t, origin, "show", "refs/heads/fix/TEST-1-2:x.txt"); got != "row" {
		t.Fatalf("the follow-up branch of origin has x.txt = %q, want the change of the round", got)
	}
	create := strings.Join(gh.called("create"), " ")
	for _, want := range []string{"--draft", "--base main", "--head fix/TEST-1-2", "--title fix: add the row after the merge", "--body-file"} {
		if !strings.Contains(create, want) {
			t.Fatalf("gh pr create = %q, lacks %q", create, want)
		}
	}
	if got := e.node("publish-app").Summary; !strings.Contains(got, "pushed to fix/TEST-1-2, and a draft pull request is open") {
		t.Fatalf("publish summary = %q", got)
	}
}

// TestPublishTakesBackAMoveWithAConflict checks a move whose commit does not apply on the base branch: the round
// stops with the files of the conflict, and the worktree, the branches, and the entry are as before the move.
func TestPublishTakesBackAMoveWithAConflict(t *testing.T) {
	e, gh, origin := publishEnv(t)
	merged := mergedPullRequest(t, e, "x.txt", "another row\n")
	gh.lists = map[string]string{"fix/TEST-1": "[" + merged + "]"}
	e.toPublish()

	r := e.latest()
	if !WaitsForPublish(r) {
		t.Fatalf("round = %s, reason %q; want a round that waits after a failed publish", r.Status, r.StopReason)
	}
	text, _ := os.ReadFile(PublishErrorPath(e.run, 1, "publish-app"))
	for _, want := range []string{"git cherry-pick of 1 commits of fix/TEST-1 onto main", "files with a conflict", "x.txt"} {
		if !strings.Contains(string(text), want) {
			t.Fatalf("the error file lacks %q:\n%s", want, text)
		}
	}
	if got := gitOut(t, e.run.Worktree, "branch", "--show-current"); got != "fix/TEST-1" {
		t.Fatalf("the worktree is on %q, want the old branch fix/TEST-1", got)
	}
	if got := gitOut(t, e.run.Worktree, "status", "--porcelain"); got != "" {
		t.Fatalf("the worktree has changes after the move was taken back:\n%s", got)
	}
	if got := gitOut(t, e.run.Worktree, "show", "HEAD:x.txt"); got != "row" {
		t.Fatalf("HEAD has x.txt = %q, want the commit of the round", got)
	}
	if got := gitOut(t, e.run.Worktree, "branch", "--list", "fix/TEST-1-2"); got != "" {
		t.Fatalf("the follow-up branch stays after a failed move: %q", got)
	}
	if rp := e.repoOfRun(); rp.Branch != "fix/TEST-1" || rp.FollowUp != 0 {
		t.Fatalf("entry = branch %q, follow-up %d; want the entry as before the move", rp.Branch, rp.FollowUp)
	}
	if originHas(origin, "fix/TEST-1-2") {
		t.Fatal("the follow-up branch is on origin after a failed move")
	}
}

// TestPublishMovesAnAddedPullRequestThatIsMerged checks an entry of forge pr add whose pull request is merged: it
// moves as any other entry, the name of the follow-up branch skips a number that a branch has already, and the
// entry gets the number of the new pull request.
func TestPublishMovesAnAddedPullRequestThatIsMerged(t *testing.T) {
	e, gh, origin := publishEnv(t)
	gh.view = mergedPullRequest(t, e, "", "")
	gitRun(t, e.run.Main, "branch", "fix/TEST-1-2", "main")
	e.run.Repos[0].PR, e.run.Repos[0].FromPR = 5, true
	if err := store.SaveRun(e.run); err != nil {
		t.Fatal(err)
	}
	e.toPublish()
	if rp := e.repoOfRun(); rp.Branch != "fix/TEST-1-3" || rp.FollowUp != 3 || rp.PR != 0 {
		t.Fatalf("entry after the move = branch %q, follow-up %d, pull request %d; want fix/TEST-1-3, 3, and no number yet", rp.Branch, rp.FollowUp, rp.PR)
	}
	writeTo(t, e.run.PRPath(1), "# fix: add the row after the merge\n\nbody\n")
	e.out("commit-app", "## Commit\nnothing to commit\nSTATUS: done\n")
	e.tick()
	if r := e.latest(); r.Status != store.RoundDone {
		t.Fatalf("round = %s, publish = %s (%s); want a done round", r.Status, e.node("publish-app").Status, e.node("publish-app").LastError)
	}
	if !originHas(origin, "fix/TEST-1-3") {
		t.Fatal("the follow-up branch fix/TEST-1-3 is not on origin")
	}
	if rp := e.repoOfRun(); rp.PR != 7 {
		t.Fatalf("the entry names the pull request %d, want the new one, 7", rp.PR)
	}
}

// TestCommitTaskDoesNotReadThePullRequestTextOfAMergedBranch checks the input of a commit node after a move: the
// pull request text of a round before the move describes the merged pull request, so it is no input.
func TestCommitTaskDoesNotReadThePullRequestTextOfAMergedBranch(t *testing.T) {
	e, _, _ := publishEnv(t)
	e.toPublish()
	if r := e.latest(); r.Status != store.RoundDone {
		t.Fatalf("round = %s, want a done round 1 with a pull request text", r.Status)
	}
	next := store.Round{N: 2}
	if got, err := earlierPRPath(e.run, next, "app"); err != nil || got != e.run.PRPath(1) {
		t.Fatalf("earlier text = %q, %v; want the text of round 1 while the repo did not move", got, err)
	}
	e.run.Repos[0].MovedInRound = 2
	if got, err := earlierPRPath(e.run, next, "app"); err != nil || got != "" {
		t.Fatalf("earlier text = %q, %v; want none after a move in round 2", got, err)
	}
}

// TestPublishAfterAMergeWritesTheTextAlsoWithNoCommitNode checks a round that has commits to publish and no commit
// node, because the worktree was clean when the review ended: after the move, a commit node is made for the pull
// request text, and its agent runs although nothing is left to commit.
func TestPublishAfterAMergeWritesTheTextAlsoWithNoCommitNode(t *testing.T) {
	e, gh, origin := publishEnv(t)
	merged := mergedPullRequest(t, e, "", "")
	gh.lists = map[string]string{"fix/TEST-1": "[" + merged + "]"}
	e.toReview()
	e.commitAll()
	e.out("review", "SKILLS: technical, code-review\n## Risks\n- none\nSUMMARY: review passed\nVERDICT: pass\nCOMPARE: match\nSTATUS: done\n")
	e.tick()
	if rp := e.repoOfRun(); rp.Branch != "fix/TEST-1-2" {
		t.Fatalf("entry = branch %q, want the follow-up branch fix/TEST-1-2", rp.Branch)
	}
	if task := e.lastStart("commit-app").Task; !strings.Contains(task, "Nothing is left to commit") {
		t.Fatalf("the commit task does not say that it writes the text only:\n%s", task)
	}
	writeTo(t, e.run.PRPath(1), "# fix: add the row after the merge\n\nbody\n")
	e.out("commit-app", "## Commit\nnothing to commit\nSTATUS: done\n")
	e.tick()
	if r := e.latest(); r.Status != store.RoundDone {
		t.Fatalf("round = %s, publish = %s (%s); want a done round", r.Status, e.node("publish-app").Status, e.node("publish-app").LastError)
	}
	if !originHas(origin, "fix/TEST-1-2") {
		t.Fatal("the follow-up branch is not on origin")
	}
	if create := strings.Join(gh.called("create"), " "); !strings.Contains(create, "--title fix: add the row after the merge") {
		t.Fatalf("gh pr create = %q, want the title of the pull request text", create)
	}
}

// TestPublishRefusesAHeadThatIsNoCommitID checks the head commit that gh gives for a merged pull request: it goes
// to git as an argument, so a text that is no commit id stops the round, and the repo stays on its branch.
func TestPublishRefusesAHeadThatIsNoCommitID(t *testing.T) {
	e, gh, _ := publishEnv(t)
	mergedPullRequest(t, e, "", "")
	gh.lists = map[string]string{"fix/TEST-1": `[{"number":7,"state":"MERGED","url":"https://github.com/o/app/pull/7","headRefOid":"--upload-pack=x"}]`}
	e.toPublish()
	r := e.latest()
	if !WaitsForPublish(r) {
		t.Fatalf("round = %s, reason %q; want a round that waits after a failed publish", r.Status, r.StopReason)
	}
	text, _ := os.ReadFile(PublishErrorPath(e.run, 1, "publish-app"))
	if !strings.Contains(string(text), "is not a commit id") {
		t.Fatalf("the error file does not name the bad head commit:\n%s", text)
	}
	if rp := e.repoOfRun(); rp.Branch != "fix/TEST-1" {
		t.Fatalf("entry = branch %q, want the branch as before", rp.Branch)
	}
}
