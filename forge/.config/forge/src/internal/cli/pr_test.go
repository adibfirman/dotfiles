package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"forge/internal/hc"
	"forge/internal/store"
)

// prURL is the URL of the pull request of the tests. The origin of the repo app is acme/app.
const prURL = "https://github.com/acme/app/pull/7"

// prSetup makes a workspace with the repo app, whose origin is the bare repo acme/app.git, and a workspace run on
// the branch feat/run. The branch feat/x is only on origin: the repo has no local branch and no fetched copy of
// it. It returns the Env, the workspace, the main checkout of app, the run folder, and the commit of feat/x. The
// fake gh answers for prURL with the given head branch.
func prSetup(t *testing.T, head string) (Env, *recHC, string, string, string, string) {
	t.Helper()
	ws, app := newWorkspace(t)
	bare := filepath.Join(t.TempDir(), "acme", "app.git")
	gitIn(t, ws, "init", "--bare", "-b", "main", bare)
	gitIn(t, app, "remote", "add", "origin", bare)
	gitIn(t, app, "push", "-u", "origin", "main")
	gitIn(t, app, "checkout", "-b", "feat/x")
	writeFile(t, filepath.Join(app, "x.txt"), "the work of the pull request\n")
	gitIn(t, app, "add", "x.txt")
	gitIn(t, app, "commit", "-m", "the pull request")
	tip := gitIn(t, app, "rev-parse", "HEAD")
	gitIn(t, app, "push", "origin", "feat/x")
	gitIn(t, app, "checkout", "main")
	gitIn(t, app, "branch", "-D", "feat/x")
	gitIn(t, app, "update-ref", "-d", "refs/remotes/origin/feat/x")

	e, h := testEnv(t, ws, nil)
	e.Herdr = func(string, ...string) (string, error) { return "", errors.New("no herdr in tests") }
	e.Gh = func(_ string, args ...string) (string, error) {
		if len(args) > 2 && args[0] == "pr" && args[1] == "view" && args[2] == prURL {
			return `{"state":"OPEN","headRefName":"` + head + `","baseRefName":"main","isCrossRepository":false}`, nil
		}
		return "", errors.New("no such pull request")
	}
	req := filepath.Join(t.TempDir(), "req.md")
	writeFile(t, req, "# The run\n")
	code, out, errOut := runCmd(e, "start", req, "--branch", "feat/run", "--repo", "app", "--no-drive")
	if code != 0 {
		t.Fatalf("start exit %d: %s", code, errOut)
	}
	return e, h, ws, app, lastLine(out), tip
}

// prEntry returns the repo entry of the run with the name, or fails the test.
func prEntry(t *testing.T, dir, name string) store.Repo {
	t.Helper()
	for _, rp := range loadRunFile(t, dir).Repos {
		if rp.Name == name {
			return rp
		}
	}
	t.Fatalf("the run has no repo %s: %+v", name, loadRunFile(t, dir).Repos)
	return store.Repo{}
}

// TestPrAddGivesTheRunTheWorktreeOfThePullRequest checks forge pr add for a branch that is only on origin. The run
// gets a new repo entry with the branch, the base, and the number of the pull request, and a worktree at the commit
// of the pull request. forge runs --json gives the number, so the Pull request tab can ask for that pull request.
// A second add of the same pull request changes nothing.
func TestPrAddGivesTheRunTheWorktreeOfThePullRequest(t *testing.T) {
	e, _, ws, app, dir, tip := prSetup(t, "feat/x")
	code, out, errOut := runCmd(e, "pr", "add", prURL, "--run", dir)
	if code != 0 {
		t.Fatalf("pr add exit %d: %s", code, errOut)
	}
	id := loadRunFile(t, dir).ID
	want := store.Repo{
		Name: "app-pr-7", Path: app, Worktree: filepath.Join(ws, "worktrees", id, "app-pr-7"),
		Branch: "feat/x", Base: "main", BaseCommit: tip, OwnWorktree: true, PR: 7, FromPR: true,
	}
	if got := prEntry(t, dir, "app-pr-7"); got != want {
		t.Fatalf("entry = %+v\nwant    %+v", got, want)
	}
	if got := gitIn(t, want.Worktree, "rev-parse", "HEAD"); got != tip {
		t.Fatalf("the worktree is at %s, want the commit %s of the pull request", got, tip)
	}
	if !strings.Contains(out, "added pull request #7 of acme/app (open) as repo app-pr-7") {
		t.Fatalf("stdout = %q, want the added pull request", out)
	}
	var row repoRow
	for _, r := range rowFor(t, runRowsOf(t, e), dir).Repos {
		if r.Name == "app-pr-7" {
			row = r
		}
	}
	if row.PR != 7 || row.Remote != "acme/app" || row.Branch != "feat/x" {
		t.Fatalf("the row of forge runs = %+v, want pull request 7 of acme/app on feat/x", row)
	}
	// The chat of the run must know which entry is which, so its prompt names the branch and the pull request.
	writeFile(t, filepath.Join(e.Home, "roles", "chat.md"), "CHAT ROLE TEXT\n")
	prompt, err := e.chatPrompt(loadRunFile(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"- Repo app-pr-7: " + want.Worktree + " (branch feat/x, pull request #7)\n", "(branch feat/run)\n"} {
		if !strings.Contains(prompt, line) {
			t.Fatalf("the chat prompt lacks %q:\n%s", line, prompt)
		}
	}

	code, out, errOut = runCmd(e, "pr", "add", prURL, "--run", dir)
	if code != 0 || !strings.Contains(out, "is already in the run, as repo app-pr-7") {
		t.Fatalf("second pr add: exit %d, %q, %q", code, out, errOut)
	}
	if n := len(loadRunFile(t, dir).Repos); n != 2 {
		t.Fatalf("the run has %d repo entries after the second add, want 2", n)
	}
}

// TestPrAddOnTheBranchOfTheRunOnlyRecordsTheNumber checks a pull request whose branch is the branch of the run: the
// run works there already, so it gets no new entry and no new worktree. forge pr remove then takes only the number
// away, and the worktree of the run stays.
func TestPrAddOnTheBranchOfTheRunOnlyRecordsTheNumber(t *testing.T) {
	e, _, _, _, dir, _ := prSetup(t, "feat/run")
	if code, _, errOut := runCmd(e, "pr", "add", prURL, "--run", dir); code != 0 {
		t.Fatalf("pr add exit %d: %s", code, errOut)
	}
	run := loadRunFile(t, dir)
	if len(run.Repos) != 1 || run.Repos[0].PR != 7 || run.Repos[0].FromPR || run.Repos[0].Name != "app" {
		t.Fatalf("repos = %+v, want the one entry of the run with the number 7", run.Repos)
	}
	wt := run.Repos[0].Worktree

	code, out, errOut := runCmd(e, "pr", "remove", prURL, "--run", dir)
	if code != 0 || !strings.Contains(out, "repo app no longer names pull request #7") {
		t.Fatalf("pr remove: exit %d, %q, %q", code, out, errOut)
	}
	run = loadRunFile(t, dir)
	if len(run.Repos) != 1 || run.Repos[0].PR != 0 || !pathExists(wt) {
		t.Fatalf("after pr remove: repos = %+v, worktree exists = %v, want the entry with no number and its worktree", run.Repos, pathExists(wt))
	}
}

// TestPrAddIsRefused checks each case where forge pr add must change nothing.
func TestPrAddIsRefused(t *testing.T) {
	refused := func(t *testing.T, e Env, dir, want string, args ...string) {
		t.Helper()
		before := len(loadRunFile(t, dir).Repos)
		code, _, errOut := runCmd(e, append([]string{"pr", "add", "--run", dir}, args...)...)
		if code == 0 || !strings.Contains(errOut, want) {
			t.Fatalf("exit %d, stderr %q, want a refusal with %q", code, errOut, want)
		}
		if after := len(loadRunFile(t, dir).Repos); after != before {
			t.Fatalf("the run has %d repo entries after the refusal, want %d", after, before)
		}
	}
	t.Run("a text that is no pull request URL", func(t *testing.T) {
		e, _, _, _, dir, _ := prSetup(t, "feat/x")
		refused(t, e, dir, "is not the URL of a pull request", "https://github.com/acme/app/issues/7")
	})
	t.Run("a repo that is not in the workspace", func(t *testing.T) {
		e, _, _, _, dir, _ := prSetup(t, "feat/x")
		refused(t, e, dir, "no repo folder of the workspace", "https://github.com/acme/other/pull/7")
	})
	t.Run("a pull request from a fork", func(t *testing.T) {
		e, _, _, _, dir, _ := prSetup(t, "feat/x")
		e.Gh = func(string, ...string) (string, error) {
			return `{"state":"OPEN","headRefName":"feat/x","baseRefName":"main","isCrossRepository":true}`, nil
		}
		refused(t, e, dir, "comes from a fork", prURL)
	})
	t.Run("a branch name that git can read as an option", func(t *testing.T) {
		for _, answer := range []string{
			`{"state":"OPEN","headRefName":"--upload-pack=x","baseRefName":"main","isCrossRepository":false}`,
			`{"state":"OPEN","headRefName":"feat/x","baseRefName":"-b","isCrossRepository":false}`,
		} {
			e, _, _, _, dir, _ := prSetup(t, "feat/x")
			e.Gh = func(string, ...string) (string, error) { return answer, nil }
			refused(t, e, dir, "has a branch name that forge does not pass to git", prURL)
		}
	})
	t.Run("a branch that is in the main checkout", func(t *testing.T) {
		e, _, _, _, dir, _ := prSetup(t, "main")
		refused(t, e, dir, "is checked out in the main checkout", prURL)
	})
	t.Run("a branch that is nowhere", func(t *testing.T) {
		e, _, _, _, dir, _ := prSetup(t, "feat/gone")
		refused(t, e, dir, "the branch feat/gone is not in the repo", prURL)
	})
	t.Run("a round that runs", func(t *testing.T) {
		e, _, _, _, dir, _ := prSetup(t, "feat/x")
		if err := store.SaveRound(loadRunFile(t, dir), store.Round{N: 1, Status: store.RoundRunning, Step: store.StepExplore}); err != nil {
			t.Fatal(err)
		}
		refused(t, e, dir, "the round is running", prURL)
	})
	t.Run("an agent", func(t *testing.T) {
		e, _, _, _, dir, _ := prSetup(t, "feat/x")
		e.Getenv = func(k string) string { return map[string]string{"FORGE_NODE": "code-t1"}[k] }
		refused(t, e, dir, "this command is for the user, not for an agent", prURL)
	})
	t.Run("a run in repo mode", func(t *testing.T) {
		e, _ := testEnv(t, newRepo(t), nil)
		dir := startNoDrive(t, e, "# A repo run\n")
		refused(t, e, dir, "forge pr works only in a workspace run", prURL)
	})
}

// TestPrAddMovesALocalBranchThatIsBehindOrigin checks a branch that is local and behind origin: the new worktree
// is at the commit of origin, so a round does not start from old code. A local branch with its own commit stays
// as it is, and the command says so.
func TestPrAddMovesALocalBranchThatIsBehindOrigin(t *testing.T) {
	t.Run("behind", func(t *testing.T) {
		e, _, _, app, dir, tip := prSetup(t, "feat/x")
		gitIn(t, app, "branch", "feat/x", "main")
		if code, _, errOut := runCmd(e, "pr", "add", prURL, "--run", dir); code != 0 {
			t.Fatalf("pr add exit %d: %s", code, errOut)
		}
		if got := gitIn(t, prEntry(t, dir, "app-pr-7").Worktree, "rev-parse", "HEAD"); got != tip {
			t.Fatalf("the worktree is at %s, want the commit %s of origin", got, tip)
		}
	})
	t.Run("diverged", func(t *testing.T) {
		e, _, _, app, dir, tip := prSetup(t, "feat/x")
		gitIn(t, app, "checkout", "-b", "feat/x", "main")
		writeFile(t, filepath.Join(app, "local.txt"), "a local commit\n")
		gitIn(t, app, "add", "local.txt")
		gitIn(t, app, "commit", "-m", "local work")
		local := gitIn(t, app, "rev-parse", "HEAD")
		gitIn(t, app, "checkout", "main")
		code, out, errOut := runCmd(e, "pr", "add", prURL, "--run", dir)
		if code != 0 || !strings.Contains(out, "the local branch feat/x and origin/feat/x each have a commit that the other lacks") {
			t.Fatalf("pr add: exit %d, %q, %q, want the note on the local branch", code, out, errOut)
		}
		if got := gitIn(t, prEntry(t, dir, "app-pr-7").Worktree, "rev-parse", "HEAD"); got != local || got == tip {
			t.Fatalf("the worktree is at %s, want the local commit %s", got, local)
		}
	})
}

// TestRemoveDeletesTheWorktreeOfAnAddedPullRequestThatWasThereBefore checks the delete rule of an added pull
// request. The branch had a worktree before forge pr add, so the run uses that one. forge remove deletes it with
// the run, because the pull request is part of the run. The branch stays.
func TestRemoveDeletesTheWorktreeOfAnAddedPullRequestThatWasThereBefore(t *testing.T) {
	e, _, _, app, dir, _ := prSetup(t, "feat/x")
	parent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	own := filepath.Join(parent, "my-worktree")
	gitIn(t, app, "fetch", "origin", "feat/x")
	gitIn(t, app, "worktree", "add", "--track", "-b", "feat/x", own, "origin/feat/x")

	code, out, errOut := runCmd(e, "pr", "add", prURL, "--run", dir)
	if code != 0 || !strings.Contains(out, "the worktree that the branch had already at "+own) {
		t.Fatalf("pr add: exit %d, %q, %q", code, out, errOut)
	}
	if got := prEntry(t, dir, "app-pr-7"); got.Worktree != own || got.OwnWorktree || !got.FromPR {
		t.Fatalf("entry = %+v, want the worktree %s, not made by forge, from a pull request", got, own)
	}

	if code, _, errOut := runCmd(e, "remove", "--run", dir, "--yes"); code != 0 {
		t.Fatalf("remove exit %d: %s", code, errOut)
	}
	if pathExists(own) {
		t.Fatalf("the worktree %s of the added pull request is still there after forge remove", own)
	}
	if !branchExists(app, "feat/x") {
		t.Fatalf("the branch feat/x is gone after forge remove")
	}
}

// TestPrRemoveDeletesTheWorktreeAndKeepsTheBranch checks forge pr remove for an entry that forge pr add made: the
// entry and its worktree go away, and the branch stays. A worktree with uncommitted changes needs --force.
func TestPrRemoveDeletesTheWorktreeAndKeepsTheBranch(t *testing.T) {
	e, _, _, app, dir, _ := prSetup(t, "feat/x")
	if code, _, errOut := runCmd(e, "pr", "add", prURL, "--run", dir); code != 0 {
		t.Fatalf("pr add exit %d: %s", code, errOut)
	}
	wt := prEntry(t, dir, "app-pr-7").Worktree
	writeFile(t, filepath.Join(wt, "wip.txt"), "not committed\n")

	code, _, errOut := runCmd(e, "pr", "remove", prURL, "--run", dir)
	if code != 1 || !strings.Contains(errOut, "has 1 uncommitted changes") {
		t.Fatalf("pr remove with changes: exit %d, %q, want a refusal", code, errOut)
	}
	if !pathExists(wt) || len(loadRunFile(t, dir).Repos) != 2 {
		t.Fatalf("a refused pr remove changed the run or the worktree")
	}

	code, out, errOut := runCmd(e, "pr", "remove", prURL, "--run", dir, "--force")
	if code != 0 || !strings.Contains(out, "removed pull request #7 of acme/app from the run") {
		t.Fatalf("pr remove --force: exit %d, %q, %q", code, out, errOut)
	}
	if pathExists(wt) || worktreeListed(t, app, wt) {
		t.Fatalf("the worktree %s is still there after pr remove", wt)
	}
	run := loadRunFile(t, dir)
	if len(run.Repos) != 1 || run.Repos[0].Name != "app" {
		t.Fatalf("repos = %+v, want only the entry of the run", run.Repos)
	}
	if !branchExists(app, "feat/x") {
		t.Fatalf("the branch feat/x is gone after pr remove")
	}
	if code, _, errOut := runCmd(e, "pr", "remove", prURL, "--run", dir); code != 1 || !strings.Contains(errOut, "the run has no pull request #7 of acme/app") {
		t.Fatalf("second pr remove: exit %d, %q, want a refusal", code, errOut)
	}
}

// TestPrRemoveKeepsAWorktreeThatAPaneUses checks that forge pr remove takes the entry out of the run and leaves a
// worktree alone when a terminal is open in it.
func TestPrRemoveKeepsAWorktreeThatAPaneUses(t *testing.T) {
	e, h, _, _, dir, _ := prSetup(t, "feat/x")
	if code, _, errOut := runCmd(e, "pr", "add", prURL, "--run", dir); code != 0 {
		t.Fatalf("pr add exit %d: %s", code, errOut)
	}
	wt := prEntry(t, dir, "app-pr-7").Worktree
	h.terms = []hc.Terminal{{Address: "t3", State: "live", Cwd: wt, Labels: map[string]string{}}}

	code, out, errOut := runCmd(e, "pr", "remove", prURL, "--run", dir)
	if code != 0 || !strings.Contains(out, "keep worktree "+wt+": "+keepOtherPane) {
		t.Fatalf("pr remove: exit %d, %q, %q, want the kept worktree", code, out, errOut)
	}
	if !pathExists(wt) || len(loadRunFile(t, dir).Repos) != 1 {
		t.Fatalf("want the worktree kept and the entry gone")
	}
}

// TestPrRemoveWorksWhenTheWorktreeFolderIsGone checks an entry whose worktree folder was deleted by hand: forge pr
// remove takes the entry out of the run, and git no longer lists the worktree.
func TestPrRemoveWorksWhenTheWorktreeFolderIsGone(t *testing.T) {
	e, _, _, app, dir, _ := prSetup(t, "feat/x")
	if code, _, errOut := runCmd(e, "pr", "add", prURL, "--run", dir); code != 0 {
		t.Fatalf("pr add exit %d: %s", code, errOut)
	}
	wt := prEntry(t, dir, "app-pr-7").Worktree
	if err := os.RemoveAll(wt); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := runCmd(e, "pr", "remove", prURL, "--run", dir); code != 0 {
		t.Fatalf("pr remove exit %d: %s", code, errOut)
	}
	if len(loadRunFile(t, dir).Repos) != 1 || worktreeListed(t, app, wt) {
		t.Fatalf("want the entry gone, and no worktree %s in the list of git", wt)
	}
}

// followupLines returns the lines of followups.jsonl of a run, or none.
func followupLines(t *testing.T, dir string) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "followups.jsonl"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimRight(string(data), "\n"), "\n")
}

// TestAFollowUpOfARunWithTwoEntriesOfOneRepoNeedsItsTargets checks the question that each follow-up must answer in
// a run with a choice: which repo entries does it change? The run has the repo app two times, on the branch of the
// run and on the branch of an added pull request. With no target the command is refused, and it lists the repos with
// their branches and pull requests. A target that the run does not have is refused. A good target is saved with the
// follow-up, one time. A repo folder of the workspace that the run does not have yet is a good target too.
func TestAFollowUpOfARunWithTwoEntriesOfOneRepoNeedsItsTargets(t *testing.T) {
	e, _, ws, _, dir, _ := prSetup(t, "feat/x")
	if code, _, errOut := runCmd(e, "pr", "add", prURL, "--run", dir); code != 0 {
		t.Fatalf("pr add exit %d: %s", code, errOut)
	}
	web := filepath.Join(ws, "web")
	writeFile(t, filepath.Join(web, "README.md"), "web\n")
	gitIn(t, web, "init", "-b", "main")

	code, _, errOut := runCmd(e, "followup", dir, "fix the review comment")
	for _, want := range []string{"the run has 2 entries of the repo app, each on its own branch", "--target <repo>", "app (branch feat/run)", "app-pr-7 (branch feat/x, pull request #7)"} {
		if code != 1 || !strings.Contains(errOut, want) {
			t.Fatalf("follow-up with no target: exit %d, stderr %q, want %q", code, errOut, want)
		}
	}
	code, _, errOut = runCmd(e, "followup", dir, "fix the review comment", "--target", "nope")
	if code != 1 || !strings.Contains(errOut, `the target "nope" is not a repo of the run`) {
		t.Fatalf("follow-up with a wrong target: exit %d, stderr %q", code, errOut)
	}
	if lines := followupLines(t, dir); len(lines) != 0 {
		t.Fatalf("a refused follow-up was saved: %q", lines)
	}

	code, _, errOut = runCmd(e, "followup", dir, "fix the review comment", "--target", "app-pr-7", "--target", "app-pr-7", "--target", "web")
	if code != 0 {
		t.Fatalf("follow-up with targets: exit %d, %q", code, errOut)
	}
	lines := followupLines(t, dir)
	if len(lines) != 1 || !strings.Contains(lines[0], `"targets":["app-pr-7","web"]`) {
		t.Fatalf("followups.jsonl = %q, want one follow-up with the targets app-pr-7 and web", lines)
	}
}

// TestAFollowUpThatStartsANewRunFromAnOldRunTakesNoTarget checks the one follow-up that is a request: the first
// round of the new run has no targets, so the flag is refused and no run is made.
func TestAFollowUpThatStartsANewRunFromAnOldRunTakesNoTarget(t *testing.T) {
	repo := newRepo(t)
	e, _ := testEnv(t, repo, nil)
	oldDir := writeOldRun(t, e, repo, "old-2", "fix/old-2")
	code, _, errOut := runCmd(e, "followup", oldDir, "Fix the rest", "--target", "app")
	if code != 1 || !strings.Contains(errOut, "--target is for a follow-up of a run of the new format") {
		t.Fatalf("exit %d, stderr %q, want a refusal", code, errOut)
	}
	if pathExists(filepath.Join(repo, ".forge", "runs", "fix-old-2")) {
		t.Fatal("the refused follow-up made a run")
	}
}

// TestAFollowUpOfARunWithOneEntryForEachRepoNeedsNoTarget checks a workspace run with two repos and one branch for
// each: there is no choice between two branches of one repo, so a follow-up with no target is saved, as before the
// targets. A target is still allowed, and a wrong one is still refused.
func TestAFollowUpOfARunWithOneEntryForEachRepoNeedsNoTarget(t *testing.T) {
	ws, _ := newWorkspace(t)
	web := filepath.Join(ws, "web")
	writeFile(t, filepath.Join(web, "README.md"), "web\n")
	gitIn(t, web, "init", "-b", "main")
	gitIn(t, web, "add", "README.md")
	gitIn(t, web, "commit", "-m", "init")
	e, _ := testEnv(t, ws, nil)
	req := filepath.Join(t.TempDir(), "req.md")
	writeFile(t, req, "# The run\n")
	code, out, errOut := runCmd(e, "start", req, "--branch", "feat/run", "--repo", "app", "--repo", "web", "--no-drive")
	if code != 0 {
		t.Fatalf("start exit %d: %s", code, errOut)
	}
	dir := lastLine(out)
	if n := len(loadRunFile(t, dir).Repos); n != 2 {
		t.Fatalf("the run has %d repos, want 2", n)
	}

	if code, _, errOut := runCmd(e, "followup", dir, "add the name"); code != 0 {
		t.Fatalf("follow-up with no target: exit %d, %q, want it saved", code, errOut)
	}
	if code, _, errOut := runCmd(e, "followup", dir, "add the name", "--target", "nope"); code != 1 || !strings.Contains(errOut, `the target "nope" is not a repo of the run`) {
		t.Fatalf("follow-up with a wrong target: exit %d, stderr %q", code, errOut)
	}
	if code, _, errOut := runCmd(e, "followup", dir, "only the web", "--target", "web"); code != 0 {
		t.Fatalf("follow-up with a target: exit %d, %q", code, errOut)
	}
	lines := followupLines(t, dir)
	if len(lines) != 2 || strings.Contains(lines[0], "targets") || !strings.Contains(lines[1], `"targets":["web"]`) {
		t.Fatalf("followups.jsonl = %q, want one follow-up with no target and one with the target web", lines)
	}
}

// cleanGh answers gh for forge pr clean. branches maps a head branch to the state of its pull request #9, and
// numbers maps a pull request number to its state. Other calls go to the fake gh of prSetup.
func cleanGh(e Env, branches map[string]string, numbers map[int]string) func(string, ...string) (string, error) {
	add := e.Gh
	return func(dir string, args ...string) (string, error) {
		if len(args) > 2 && args[0] == "pr" && args[1] == "list" {
			for i, a := range args {
				if a == "--head" && i+1 < len(args) {
					if state, ok := branches[args[i+1]]; ok {
						return `[{"number":9,"state":"` + state + `","url":"https://github.com/acme/app/pull/9"}]`, nil
					}
					return "[]", nil
				}
			}
		}
		if len(args) > 2 && args[0] == "pr" && args[1] == "view" {
			if n, err := strconv.Atoi(args[2]); err == nil {
				if state, ok := numbers[n]; ok {
					return `{"number":` + args[2] + `,"state":"` + state + `","url":"https://github.com/acme/app/pull/` + args[2] + `"}`, nil
				}
			}
		}
		return add(dir, args...)
	}
}

// TestPrCleanDeletesTheWorktreeOfAMergedPullRequest checks forge pr clean for the entry of the run, whose branch has
// a merged pull request. --plan lists it and changes nothing. --yes deletes the worktree and takes the entry out of
// the run. The branch stays, and the references get a note with the URL.
func TestPrCleanDeletesTheWorktreeOfAMergedPullRequest(t *testing.T) {
	e, _, _, app, dir, _ := prSetup(t, "feat/x")
	e.Gh = cleanGh(e, map[string]string{"feat/run": "MERGED"}, nil)
	wt := prEntry(t, dir, "app").Worktree

	code, out, errOut := runCmd(e, "pr", "clean", "--run", dir, "--plan")
	if code != 0 {
		t.Fatalf("pr clean --plan exit %d: %s", code, errOut)
	}
	var plan cleanPlan
	if err := json.Unmarshal([]byte(out), &plan); err != nil {
		t.Fatalf("plan %q: %v", out, err)
	}
	if len(plan.Delete) != 1 || plan.Delete[0].Repo != "app" || plan.Delete[0].PR != 9 || plan.Delete[0].Path != wt {
		t.Fatalf("plan.Delete = %+v, want the entry app with pull request #9", plan.Delete)
	}
	if !pathExists(wt) || len(loadRunFile(t, dir).Repos) != 1 {
		t.Fatalf("pr clean --plan changed the run or the worktree")
	}

	code, out, errOut = runCmd(e, "pr", "clean", "--run", dir, "--yes")
	if code != 0 || !strings.Contains(out, "cleaned pull request #9 of repo app") {
		t.Fatalf("pr clean --yes: exit %d, %q, %q", code, out, errOut)
	}
	if pathExists(wt) || worktreeListed(t, app, wt) {
		t.Fatalf("the worktree %s is still there after pr clean", wt)
	}
	if run := loadRunFile(t, dir); len(run.Repos) != 0 {
		t.Fatalf("repos = %+v, want none", run.Repos)
	}
	if !branchExists(app, "feat/run") {
		t.Fatalf("the branch feat/run is gone after pr clean")
	}
	_, list, _ := runCmd(e, "refs", "list", "--run", dir)
	if !strings.Contains(list, "PR https://github.com/acme/app/pull/9") {
		t.Fatalf("refs list = %q, want the note of pull request #9", list)
	}
}

// TestPrCleanKeepsChangesAndOpenPullRequests checks that forge pr clean deletes only merged pull requests: an added
// pull request that is open stays, and the merged entry with uncommitted changes stays without --force. --force
// deletes it.
func TestPrCleanKeepsChangesAndOpenPullRequests(t *testing.T) {
	e, _, _, _, dir, _ := prSetup(t, "feat/x")
	if code, _, errOut := runCmd(e, "pr", "add", prURL, "--run", dir); code != 0 {
		t.Fatalf("pr add exit %d: %s", code, errOut)
	}
	e.Gh = cleanGh(e, map[string]string{"feat/run": "MERGED"}, map[int]string{7: "OPEN"})
	wt := prEntry(t, dir, "app").Worktree
	added := prEntry(t, dir, "app-pr-7").Worktree
	writeFile(t, filepath.Join(wt, "wip.txt"), "not committed\n")

	code, out, errOut := runCmd(e, "pr", "clean", "--run", dir, "--yes")
	if code != 0 || !strings.Contains(out, "keep worktree "+wt+": "+keepDirty) {
		t.Fatalf("pr clean --yes with changes: exit %d, %q, %q, want the kept worktree", code, out, errOut)
	}
	if !pathExists(wt) || !pathExists(added) || len(loadRunFile(t, dir).Repos) != 2 {
		t.Fatalf("pr clean without --force changed the run or a worktree")
	}

	code, out, errOut = runCmd(e, "pr", "clean", "--run", dir, "--yes", "--force")
	if code != 0 || !strings.Contains(out, "cleaned pull request #9 of repo app") {
		t.Fatalf("pr clean --yes --force: exit %d, %q, %q", code, out, errOut)
	}
	run := loadRunFile(t, dir)
	if pathExists(wt) || !pathExists(added) || len(run.Repos) != 1 || run.Repos[0].Name != "app-pr-7" {
		t.Fatalf("repos = %+v, want only the open pull request, with its worktree", run.Repos)
	}
}

// stoppedAtPublish saves round 1 of the run as a round that stopped at the publish node of a repo.
func stoppedAtPublish(t *testing.T, dir, repo string) {
	t.Helper()
	round := store.Round{N: 1, Status: store.RoundStopped, Step: store.StepExecute, StopReason: "the publish waits for you", Nodes: []store.Node{
		{ID: "commit-" + repo, Kind: store.KindCommit, Repo: repo, Status: store.NodeDone},
		{ID: "publish-" + repo, Kind: store.KindPublish, Repo: repo, Status: store.NodeStopped},
	}}
	if err := store.SaveRound(loadRunFile(t, dir), round); err != nil {
		t.Fatal(err)
	}
}

// TestPrCleanKeepsAnEntryThatTheOpenRoundNeeds checks forge pr clean while a round is stopped at the publish node of
// the merged repo: the entry and its worktree stay, with the reason, so that a resume can finish the round.
func TestPrCleanKeepsAnEntryThatTheOpenRoundNeeds(t *testing.T) {
	e, _, _, _, dir, _ := prSetup(t, "feat/x")
	e.Gh = cleanGh(e, map[string]string{"feat/run": "MERGED"}, nil)
	wt := prEntry(t, dir, "app").Worktree
	stoppedAtPublish(t, dir, "app")

	code, out, errOut := runCmd(e, "pr", "clean", "--run", dir, "--yes")
	if code != 0 || !strings.Contains(out, "keep worktree "+wt+": "+keepRoundNeeds) {
		t.Fatalf("pr clean --yes with a round that needs the repo: exit %d, %q, %q, want the kept worktree with the reason", code, out, errOut)
	}
	if !pathExists(wt) || len(loadRunFile(t, dir).Repos) != 1 {
		t.Fatal("pr clean took away an entry or a worktree that the open round needs")
	}
}

// TestPrRemoveRefusesAnEntryThatTheOpenRoundNeeds checks forge pr remove for an added pull request while a round is
// stopped at its publish node: the command is refused, and the entry and its worktree stay.
func TestPrRemoveRefusesAnEntryThatTheOpenRoundNeeds(t *testing.T) {
	e, _, _, _, dir, _ := prSetup(t, "feat/x")
	if code, _, errOut := runCmd(e, "pr", "add", prURL, "--run", dir); code != 0 {
		t.Fatalf("pr add exit %d: %s", code, errOut)
	}
	added := prEntry(t, dir, "app-pr-7").Worktree
	stoppedAtPublish(t, dir, "app-pr-7")

	code, _, errOut := runCmd(e, "pr", "remove", prURL, "--run", dir)
	if code != 1 || !strings.Contains(errOut, "repo app-pr-7 stays in the run") {
		t.Fatalf("pr remove with a round that needs the repo: exit %d, stderr %q, want a refusal", code, errOut)
	}
	if !pathExists(added) || len(loadRunFile(t, dir).Repos) != 2 {
		t.Fatal("pr remove took away an entry or a worktree that the open round needs")
	}
}
