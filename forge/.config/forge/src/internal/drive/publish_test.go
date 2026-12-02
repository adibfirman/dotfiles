package drive

import (
	"fmt"
	"os"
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
}

func (g *fakeGh) run(dir string, args ...string) (string, error) {
	g.calls = append(g.calls, args)
	if g.failOn != "" && len(args) > 1 && args[1] == g.failOn {
		return "", fmt.Errorf("gh pr %s: HTTP 401: Bad credentials", g.failOn)
	}
	if args[1] == "list" {
		if g.open == "" {
			return "[]", nil
		}
		return g.open, nil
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

// publishEnv is an env whose repo has a bare origin and is on the branch fix/INT-1, with a fake gh.
func publishEnv(t *testing.T) (*env, *fakeGh, string) {
	t.Helper()
	e := newEnv(t, "auto")
	e.config("true")
	origin := filepath.Join(t.TempDir(), "origin.git")
	gitRun(t, e.run.Main, "init", "-q", "--bare", origin)
	gitRun(t, e.run.Main, "remote", "add", "origin", origin)
	gitRun(t, e.run.Main, "push", "-q", "origin", "main")
	gitRun(t, e.run.Main, "checkout", "-q", "-b", "fix/INT-1")
	gh := &fakeGh{}
	e.d.Gh = gh.run
	return e, gh, origin
}

// toPublish runs round 1 to the end of the commit node: the commit is made and the PR text is written.
func (e *env) toPublish() {
	e.t.Helper()
	e.toReview()
	e.out("review", "SKILLS: technical, code-review\nSUMMARY: review passed\nVERDICT: pass\nCOMPARE: match\nSTATUS: done\n")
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
	if got, want := gitOut(t, origin, "rev-parse", "refs/heads/fix/INT-1"), gitOut(t, e.run.Worktree, "rev-parse", "HEAD"); got != want {
		t.Fatalf("origin has %s, want the HEAD %s", got, want)
	}
	create := strings.Join(gh.called("create"), " ")
	for _, want := range []string{"--draft", "--base main", "--head fix/INT-1", "--title fix: add the row", "--body-file"} {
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
	gh.open = `[{"number":7,"url":"https://github.com/o/app/pull/7"}]`
	e.toPublish()
	if gh.called("create") != nil {
		t.Fatal("gh pr create ran for a branch with an open pull request")
	}
	if edit := gh.called("edit"); edit != nil {
		t.Fatalf("gh pr edit ran for an open pull request: %q", edit)
	}
	if got, want := gitOut(t, origin, "rev-parse", "refs/heads/fix/INT-1"), gitOut(t, e.run.Worktree, "rev-parse", "HEAD"); got != want {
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
		gitRun(t, e.run.Main, "checkout", "-q", "-b", "fix/INT-1")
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
	gitRun(t, e.run.Main, "push", "-q", "-u", "origin", "fix/INT-1")
	e.toReview()
	e.out("review", "SKILLS: technical, code-review\nSUMMARY: review passed\nVERDICT: pass\nCOMPARE: match\nSTATUS: done\n")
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
