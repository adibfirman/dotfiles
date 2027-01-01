package tasks

import (
	"fmt"
	"strings"
	"testing"
)

// assertContains fails the test for each wanted text that the got text lacks.
func assertContains(t *testing.T, got string, wants []string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(got, w) {
			t.Errorf("text lacks %q\n--- text ---\n%s", w, got)
		}
	}
}

// assertNotContains fails the test for each text that must be absent from got.
func assertNotContains(t *testing.T, got string, banned []string) {
	t.Helper()
	for _, b := range banned {
		if strings.Contains(got, b) {
			t.Errorf("text has %q but must not", b)
		}
	}
}

// TestWithRetryScreen checks that the screen section appears only when the retry has screen lines.
func TestWithRetryScreen(t *testing.T) {
	r := &Retry{Try: 2, Error: "the agent ended its turn with no output file", Hint: "write the output", Screen: "Usage limit reached"}
	if got := WithRetry("# Task", r); !strings.Contains(got, "## The last lines of the screen of the last try\nUsage limit reached\n") {
		t.Errorf("no screen section:\n%s", got)
	}
	r.Screen = ""
	if got := WithRetry("# Task", r); strings.Contains(got, "The last lines of the screen") {
		t.Error("a screen section with no screen")
	}
}

func TestWithRetry(t *testing.T) {
	const task = "# Task: code T1\n\nDo the change."
	tests := []struct {
		name  string
		retry *Retry
		want  []string
	}{
		{
			name:  "no retry gives the task as given",
			retry: nil,
			want:  []string{task},
		},
		{
			name: "two earlier tries show both lines, the last error, and the hint",
			retry: &Retry{
				Try:   3,
				Error: "tests failed",
				Hint:  "run the test file alone",
				Earlier: []Earlier{
					{Try: 1, Error: "build failed", Hint: "add the import"},
					{Try: 2, Error: "lint failed", Hint: "remove the unused var"},
				},
			},
			want: []string{
				task,
				"## Earlier tries",
				"This is try 3. Read this section first. Do not repeat what failed.",
				"- Try 1 failed with: build failed. Hint then: add the import.",
				"- Try 2 failed with: lint failed. Hint then: remove the unused var.",
				"## The last error\ntests failed",
				"## Hint for this try\nrun the test file alone",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := WithRetry(task, tt.retry)
			assertContains(t, got, tt.want)
			if tt.retry == nil && got != task {
				t.Errorf("nil retry changed the task: %q", got)
			}
		})
	}
}

func TestExplore(t *testing.T) {
	repos := []RepoRef{{Name: "app", Path: "/ws/app", Worktree: "/ws/wt/app"}}
	tests := []struct {
		name   string
		in     ExploreInput
		want   []string
		unwant []string
	}{
		{
			name: "auto mode names every path and the mode",
			in: ExploreInput{
				Mode: "auto", RequestPath: "/run/request.md", SpecPath: "/run/SPEC.md",
				OutputPath: "/run/rounds/001/out/explore.md", Worktree: "/ws/wt/app", Repos: repos,
			},
			want: []string{
				"Mode: auto", "Never ask.", "/run/request.md", "/run/SPEC.md",
				"/run/rounds/001/out/explore.md", "/ws/wt/app", "- app: worktree /ws/wt/app (main checkout /ws/app)",
			},
			unwant: []string{"## Follow-up", "Mode: me"},
		},
		{
			name: "me mode never asks in the terminal",
			in: ExploreInput{
				Mode: "me", RequestPath: "/run/request.md", SpecPath: "/run/SPEC.md",
				OutputPath: "/run/out.md", Worktree: "/ws/wt/app", Repos: repos,
			},
			want:   []string{"Mode: me", "Never ask in your terminal", "MORE: answers"},
			unwant: []string{"Never ask."},
		},
		{
			name: "follow-up gives the text and the note location, with no source label",
			in: ExploreInput{
				Mode: "auto", RequestPath: "/run/request.md", SpecPath: "/run/SPEC.md",
				OutputPath: "/run/out.md", Worktree: "/ws/wt/app", Repos: repos,
				Followup: &FollowupText{Text: "refunds go to the card"},
			},
			want: []string{
				"Text: refunds go to the card",
				"already added this note under `## Follow-ups`",
			},
			unwant: []string{"Source:"},
		},
		{
			name: "workspace names the root, the repo folders, and the scope rule",
			in: ExploreInput{
				Mode: "auto", RequestPath: "/run/request.md", SpecPath: "/run/SPEC.md",
				OutputPath: "/run/out.md", Worktree: "/ws/wt/app", Repos: repos,
				Workspace: true, Root: "/ws", RepoFolders: []string{"app", "api"},
			},
			want: []string{
				"This run is in a workspace. Root: /ws",
				"Repo folders of the workspace: app (/ws/app), api (/ws/api)",
				"A repo with no worktree yet is still in scope",
				"the program makes its worktree after the plan",
			},
			unwant: []string{"## Follow-up"},
		},
		{
			name: "old spec of an earlier run is named",
			in: ExploreInput{
				Mode: "auto", RequestPath: "/run/request.md", SpecPath: "/run/SPEC.md",
				OutputPath: "/run/out.md", Worktree: "/ws/wt/app", Repos: repos,
				OldSpecPath: "/old/.forge/tickets/test-1/SPEC.md",
			},
			want: []string{"/old/.forge/tickets/test-1/SPEC.md", "Do not copy it blind"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Explore(tt.in)
			assertContains(t, got, tt.want)
			assertNotContains(t, got, tt.unwant)
		})
	}
}

func TestLaws(t *testing.T) {
	files := []string{"/run/laws/laws.md", "/run/laws/MODEL.bend", "/run/laws/one-window/LAWS.bend"}
	base := LawsInput{
		SpecPath: "/run/SPEC.md", LawsDir: "/run/laws", Files: files,
		OutputPath: "/run/rounds/001/out/laws.md", ExistingSlugs: []string{"one-window", "no-double-refund"},
	}
	tests := []struct {
		name   string
		mutate func(in *LawsInput)
		want   []string
	}{
		{
			name:   "first round names the files and the existing slugs",
			mutate: func(in *LawsInput) {},
			want: append([]string{
				"/run/SPEC.md", "/run/laws", "/run/rounds/001/out/laws.md",
				"Existing law slugs (never delete one of these): one-window, no-double-refund",
			}, files...),
		},
		{
			name: "mismatch case tells the agent the CODE: wrong line",
			mutate: func(in *LawsInput) {
				in.Mismatch = "R2, /ws/wt/app/x.go:10: the code refunds twice"
			},
			want: []string{
				"## Mismatch from the review", "the code refunds twice",
				"When the code is wrong and the rule is right, change nothing and add the line `CODE: wrong` to your output.",
			},
		},
		{
			name: "fix case gives the law, the result kind, and the use case",
			mutate: func(in *LawsInput) {
				in.Fixes = []LawFix{{Slug: "one-window", Kind: "counterexample", UseCase: "a customer opens two windows"}}
			},
			want: []string{
				"Law: one-window", "Result: counterexample", "Use case: a customer opens two windows",
				"Never change a (user) decision", "Do not choose a fix by yourself", "make the law a test line",
			},
		},
		{
			name: "two fix cases give both laws and both use cases",
			mutate: func(in *LawsInput) {
				in.Fixes = []LawFix{
					{Slug: "one-window", Kind: "counterexample", UseCase: "a customer opens two windows"},
					{Slug: "draft-keeps-row", Kind: "untestable", UseCase: "a draft is saved twice"},
				}
			},
			want: []string{
				"Law: one-window", "Use case: a customer opens two windows",
				"Law: draft-keeps-row", "Result: untestable", "Use case: a draft is saved twice",
				"one line under `## Changes` for each case",
			},
		},
		{
			name: "follow-up at PROVE changes SPEC.md first and marks user decisions",
			mutate: func(in *LawsInput) {
				in.Followup = &FollowupText{Text: "orders close after 5 minutes"}
			},
			want: []string{
				"Text: orders close after 5 minutes",
				"Change the touched rules in SPEC.md first.", "with the mark (user).",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := base
			tt.mutate(&in)
			assertContains(t, Laws(in), tt.want)
		})
	}
}

// TestPBT checks the numbers, the defs, and the paths of the task of a random test, and that the note of the user is in
// it only when there is one.
func TestPBT(t *testing.T) {
	in := PBTInput{
		Slug: "one-window", LawTitle: "At most one window is open", LawDir: "/run/laws/one-window",
		ModelPath: "/run/laws/MODEL.bend", SpecPath: "/run/SPEC.md", OutputPath: "/run/rounds/001/out/pbt-one-window.md",
		Defs: []string{"open", "close"}, Runs: 15000, MinHits: 70,
	}
	got := PBT(in)
	assertContains(t, got, []string{
		"test the law one-window with random inputs: At most one window is open",
		"/run/laws/one-window/LAWS.bend",
		"/run/laws/one-window/NOTE.md",
		"/run/laws/one-window/pbt.mjs",
		"/run/laws/MODEL.bend",
		"/run/SPEC.md",
		"/run/rounds/001/out/pbt-one-window.md",
		"check your script: open, close\n",
		"Inputs to try: 15000. Inputs that must reach the condition of the law: 70.",
		"`forge pbt /run/laws/one-window`",
	})
	if strings.Contains(got, "Note from the user") {
		t.Errorf("the task has a note of the user with no note:\n%s", got)
	}
	in.Note = "one-window: test long lists"
	assertContains(t, PBT(in), []string{"## Note from the user\none-window: test long lists\n"})
}

func TestProof(t *testing.T) {
	in := ProofInput{
		Slug: "one-window", LawTitle: "At most one window is open", LawDir: "/run/laws/one-window",
		ModelPath: "/run/laws/MODEL.bend", CheckCommand: "bend PROOF.bend --verdict",
		Files: []string{"/run/laws/one-window/PROOF.bend", "/run/laws/one-window/result.md"},
	}
	got := Proof(in)
	assertContains(t, got, []string{
		"prove the law one-window: At most one window is open",
		"Law folder: /run/laws/one-window",
		"/run/laws/one-window/LAWS.bend",
		"/run/laws/MODEL.bend",
		"/run/laws/one-window/PROOF.bend",
		"/run/laws/one-window/result.md",
		"bend PROOF.bend --verdict",
	})
}

func TestPlan(t *testing.T) {
	t.Run("workspace names the root, the repo folders, and each package line", func(t *testing.T) {
		got := Plan(PlanInput{
			SpecPath: "/run/SPEC.md", LawsPath: "/run/laws/laws.md", PlanPath: "/run/rounds/001/plan.impl.md",
			OutputPath: "/run/rounds/001/out/plan.md", Workspace: true, Root: "/ws",
			RepoFolders: []string{"app", "api"},
			Repos: []RepoCmd{
				{RepoRef: RepoRef{Name: "app", Path: "/ws/app", Worktree: "/ws/wt/app"}, PackageManager: "pnpm test"},
				{RepoRef: RepoRef{Name: "api", Path: "/ws/api", Worktree: "/ws/wt/api"}},
			},
		})
		assertContains(t, got, []string{
			"Mode: workspace. Workspace root: /ws",
			"Repo folders that a task can name: app, api",
			"Package manager command: pnpm test (worktree /ws/wt/app)",
			"Package manager command: no package.json (worktree /ws/wt/api)",
			"/run/rounds/001/plan.impl.md",
			"A task can name any repo folder above.",
			"A repo with no worktree yet is still allowed",
			"the program makes its worktree after the plan",
		})
	})
	t.Run("repo mode and a follow-up give the text and the last plan", func(t *testing.T) {
		got := Plan(PlanInput{
			SpecPath: "/run/SPEC.md", LawsPath: "/run/laws/laws.md", PlanPath: "/run/rounds/002/plan.impl.md",
			OutputPath:   "/run/rounds/002/out/plan.md",
			Repos:        []RepoCmd{{RepoRef: RepoRef{Name: "app", Path: "/ws/app", Worktree: "/ws/wt/app"}, PackageManager: "npm test"}},
			Followup:     &FollowupText{Text: "add the button"},
			LastPlanPath: "/run/rounds/001/plan.impl.md",
		})
		assertContains(t, got, []string{
			"Mode: repo.", "Package manager command: npm test (worktree /ws/wt/app)",
			"Text: add the button", "Last plan: /run/rounds/001/plan.impl.md",
		})
		assertNotContains(t, got, []string{"Mode: workspace"})
	})
}

func TestCode(t *testing.T) {
	got := Code(CodeInput{
		TaskID: "T1", TaskTitle: "Add the notice", TaskBody: "### T1: Add the notice\nRepo: app",
		Repo:           RepoRef{Name: "app", Path: "/ws/app", Worktree: "/ws/wt/app"},
		PackageManager: "bun test", SpecPath: "/run/SPEC.md", LawsPath: "/run/laws/laws.md",
		PlanPath: "/run/rounds/001/plan.impl.md", OutputPath: "/run/rounds/001/out/code-T1.md",
	})
	assertContains(t, got, []string{
		"code T1: Add the notice", "### T1: Add the notice\nRepo: app",
		"Worktree (working folder): /ws/wt/app", "/run/SPEC.md", "/run/laws/laws.md",
		"/run/rounds/001/plan.impl.md", "/run/rounds/001/out/code-T1.md",
		"Package manager command: bun test (worktree /ws/wt/app)",
	})
}

func TestFix(t *testing.T) {
	repos := []RepoCmd{{RepoRef: RepoRef{Name: "app", Path: "/ws/app", Worktree: "/ws/wt/app"}, PackageManager: "npm test"}}
	base := FixInput{
		SpecPath: "/run/SPEC.md", PlanPath: "/run/rounds/001/plan.impl.md",
		OutputPath: "/run/rounds/001/out/fix.md", Repos: repos,
	}

	var numbered []string
	for i := 1; i <= 100; i++ {
		numbered = append(numbered, fmt.Sprintf("L%03d", i))
	}

	tests := []struct {
		name   string
		mutate func(in *FixInput)
		want   []string
		unwant []string
	}{
		{
			name: "tests kind gives the output path and only the last 60 lines",
			mutate: func(in *FixInput) {
				in.Kind = "tests"
				in.TestOutputPath = "/run/rounds/001/tests/app.txt"
				in.TestOutput = strings.Join(numbered, "\n")
			},
			want:   []string{"failing tests", "/run/rounds/001/tests/app.txt", "L041", "L100"},
			unwant: []string{"L040"},
		},
		{
			name: "review kind gives the must-fix text",
			mutate: func(in *FixInput) {
				in.Kind = "review"
				in.MustFix = "- /ws/wt/app/x.ts:12: the check is inverted"
			},
			want:   []string{"review findings", "- /ws/wt/app/x.ts:12: the check is inverted"},
			unwant: []string{"failing tests"},
		},
		{
			name: "counterexample kind gives the law and the use case",
			mutate: func(in *FixInput) {
				in.Kind = "counterexample"
				in.Law = "one-window"
				in.UseCase = "a customer opens two windows"
			},
			want: []string{"counterexample", "Law: one-window", "Use case: a customer opens two windows"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := base
			tt.mutate(&in)
			got := Fix(in)
			assertContains(t, got, append(tt.want,
				"/run/SPEC.md", "/run/rounds/001/plan.impl.md", "/ws/wt/app", "Package manager command: npm test (worktree /ws/wt/app)"))
			assertNotContains(t, got, tt.unwant)
		})
	}
}

func TestReview(t *testing.T) {
	repos := []ReviewRepo{{RepoRef: RepoRef{Name: "app", Worktree: "/ws/wt/app"}}}
	tests := []struct {
		name  string
		tests TestResult
		want  []string
	}{
		{
			name:  "passed tests",
			tests: TestResult{Status: "passed", OutputPaths: []string{"/run/rounds/001/tests/app.txt"}},
			want:  []string{"Test result: passed", "Test output: /run/rounds/001/tests/app.txt"},
		},
		{
			name:  "failed tests",
			tests: TestResult{Status: "failed", OutputPaths: []string{"/run/rounds/001/tests/app.txt"}},
			want:  []string{"Test result: failed"},
		},
		{
			name:  "tests not run give the reason",
			tests: TestResult{Status: "not run", Reason: "node_modules is missing"},
			want:  []string{"Test result: not run", "Reason: node_modules is missing"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Review(ReviewInput{
				Repos: repos, SpecPath: "/run/SPEC.md", LawsPath: "/run/laws/laws.md",
				OutputPath: "/run/rounds/001/out/review.md", Tests: tt.tests,
			})
			assertContains(t, got, append(tt.want,
				"/ws/wt/app", "`git diff HEAD`", "Review only these uncommitted changes.", "/run/SPEC.md", "/run/laws/laws.md", "/run/rounds/001/out/review.md"))
			assertNotContains(t, got, []string{"Base commit"})
		})
	}
}

func TestReviewListsChangedFiles(t *testing.T) {
	repos := []ReviewRepo{{
		RepoRef:      RepoRef{Name: "app", Worktree: "/ws/wt/app"},
		ChangedFiles: []string{"src/new_rule.go", "src/existing.go"},
	}}
	got := Review(ReviewInput{
		Repos: repos, SpecPath: "/run/SPEC.md", LawsPath: "/run/laws/laws.md",
		OutputPath: "/run/rounds/001/out/review.md", Tests: TestResult{Status: "passed"},
	})
	assertContains(t, got, []string{
		"Changed files of the round (uncommitted; some can be new and not tracked by git, so `git diff` does not show them: read those files in full):",
		"  src/new_rule.go\n",
		"  src/existing.go\n",
	})
}

// TestReviewListsTheConformanceTests checks that the review task names the conformance tests in their own list,
// because git ignores them and no diff shows them. A repo with no conformance test gets no such list.
func TestReviewListsTheConformanceTests(t *testing.T) {
	in := ReviewInput{
		Repos: []ReviewRepo{{
			RepoRef:      RepoRef{Name: "app", Worktree: "/ws/wt/app"},
			ChangedFiles: []string{"src/order.go"},
			ConformTests: []string{"src/cancel_forgeconf_test.go"},
		}},
		SpecPath: "/run/SPEC.md", LawsPath: "/run/laws/laws.md",
		OutputPath: "/run/rounds/001/out/review.md", Tests: TestResult{Status: "passed"},
	}
	assertContains(t, Review(in), []string{
		"Conformance tests of the round (git ignores them, so they are in no diff and in no commit: read each one in full, and check it as the role file says):\n  src/cancel_forgeconf_test.go\n",
	})
	in.Repos[0].ConformTests = nil
	assertNotContains(t, Review(in), []string{"Conformance tests of the round"})
}

func TestCommit(t *testing.T) {
	var subjects []string
	for i := 1; i <= 12; i++ {
		subjects = append(subjects, fmt.Sprintf("commit-%02d", i))
	}
	got := Commit(CommitInput{
		Repo:           RepoRef{Name: "app", Worktree: "/ws/wt/app"},
		Branch:         "fix/TEST-639",
		BaseCommit:     "abc123",
		ChangedFiles:   []string{"src/notice.ts", "src/notice.test.ts"},
		RecentSubjects: subjects,
		TestLine:       "npm test passed",
		PRPath:         "/run/rounds/001/PR.md",
		OutputPath:     "/run/rounds/001/out/commit-app.md",
	})
	assertContains(t, got, []string{
		"- src/notice.ts", "- src/notice.test.ts",
		"Commit every file of this list.",
		"commit-10", "Test result for PR.md: npm test passed",
		"/run/rounds/001/PR.md", "/run/rounds/001/out/commit-app.md", "/ws/wt/app", "fix/TEST-639", "abc123",
	})
	assertNotContains(t, got, []string{"commit-11"})
}

func TestTitle(t *testing.T) {
	tests := []struct {
		name                                         string
		kind, law, lawTitle, taskID, taskTitle, repo string
		want                                         string
	}{
		{name: "explore", kind: "explore", want: "Write the spec"},
		{name: "laws", kind: "laws", want: "Write the laws"},
		{name: "proof with a law title", kind: "proof", law: "one-window", lawTitle: "At most one window is open", want: "Prove: At most one window is open"},
		{name: "proof without a law title uses the slug", kind: "proof", law: "draft-file-keeps-row", want: "Prove: draft file keeps row"},
		{name: "plan", kind: "plan", want: "Plan the work"},
		{name: "code with a task title", kind: "code", taskID: "T1", taskTitle: "Add the notice", want: "Code: Add the notice"},
		{name: "code without a task title uses the id", kind: "code", taskID: "T2", want: "Code: T2"},
		{name: "setup", kind: "setup", want: "Get the worktrees ready"},
		{name: "tests", kind: "tests", want: "Run the tests"},
		{name: "review", kind: "review", want: "Review the changes"},
		{name: "commit with a repo", kind: "commit", repo: "api", want: "Commit api"},
		{name: "commit with one repo", kind: "commit", want: "Commit the changes"},
		{name: "report", kind: "report", want: "Write the report"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Title(tt.kind, tt.law, tt.lawTitle, tt.taskID, tt.taskTitle, tt.repo)
			if got != tt.want {
				t.Errorf("Title = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestModelTask checks the task text of the model node: its paths, the code folder, and the fix case with the rule
// that the model changes only when the use case shows a difference.
func TestModelTask(t *testing.T) {
	text := Model(ModelInput{
		SpecPath:    "/run/SPEC.md",
		LawsDir:     "/run/laws",
		ModelPath:   "/run/laws/MODEL.bend",
		MapPath:     "/run/laws/model.md",
		OutputPath:  "/run/out/model.md",
		CodeFolders: []string{"/work/app"},
		Fixes:       []LawFix{{Slug: "no-loss", Kind: "counterexample", UseCase: "A coin is lost."}},
	})
	for _, want := range []string{
		"# Task: write the model",
		"Model to write: /run/laws/MODEL.bend",
		"Map to write: /run/laws/model.md",
		"Your output file: /run/out/model.md",
		"/work/app",
		"Law: no-loss",
		"Use case: A coin is lost.",
		"Change the model only when a use case shows that the model differs",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("the model task lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "## Mismatch from the review") {
		t.Fatalf("the model task has a mismatch section with no mismatch:\n%s", text)
	}
}

// TestLawsTaskSaysThatTheModelIsFixed checks that the laws task names the model as fixed, and that a fix case does
// not offer a change of the model.
func TestLawsTaskSaysThatTheModelIsFixed(t *testing.T) {
	text := Laws(LawsInput{
		SpecPath:   "/run/SPEC.md",
		LawsDir:    "/run/laws",
		OutputPath: "/run/out/laws.md",
		Fixes:      []LawFix{{Slug: "no-loss", Kind: "counterexample", UseCase: "A coin is lost."}},
	})
	for _, want := range []string{
		"Shared model, fixed: /run/laws/MODEL.bend",
		"Map of the model: /run/laws/model.md",
		"never change MODEL.bend",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("the laws task lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "the law, or the model") {
		t.Fatalf("the laws task still offers a change of the model:\n%s", text)
	}
}

// TestModelTaskShowsTheMapFormAndTheChangedRules checks that the model task shows the form of each map section,
// and that it lists the rules that are new or changed in the round only when there are some.
func TestModelTaskShowsTheMapFormAndTheChangedRules(t *testing.T) {
	in := ModelInput{SpecPath: "/run/SPEC.md", LawsDir: "/run/laws", ModelPath: "/run/laws/MODEL.bend", MapPath: "/run/laws/model.md", OutputPath: "/run/out/model.md"}
	plain := Model(in)
	for _, want := range []string{
		"## Defs\n- <def name> | <path:line of the code, or R<n>, or model>",
		"## States\n- <Type.Constructor> | <path:line of the code, or R<n>>\n## Left out",
		"## Left out\n- <name> | <path:line of the code, or R<n>> | <reason>",
	} {
		if !strings.Contains(plain, want) {
			t.Fatalf("the model task lacks %q:\n%s", want, plain)
		}
	}
	if strings.Contains(plain, "Rules that are new or changed") {
		t.Fatalf("the model task lists changed rules, and the input has none:\n%s", plain)
	}
	in.ChangedRules = []string{"R7", "R9"}
	changed := Model(in)
	if !strings.Contains(changed, "## Rules that are new or changed in this round\nR7, R9\n") || !strings.Contains(changed, "Read the code of each of these rules again.") {
		t.Fatalf("the model task does not list the changed rules:\n%s", changed)
	}
}

// TestPlanTaskListsTheConformanceTables checks that the plan task names each table with its source, its path, and
// its rows, says what the plan needs for a table, and lists the operations with no table.
func TestPlanTaskListsTheConformanceTables(t *testing.T) {
	base := PlanInput{SpecPath: "/run/SPEC.md", LawsPath: "/run/laws/laws.md", PlanPath: "/run/rounds/001/plan.impl.md", OutputPath: "/run/rounds/001/out/plan.md"}
	with := base
	with.Tables = []TableRef{{Def: "cancel", Source: "src/order.ts:42", Path: "/run/laws/tables/cancel.json", Rows: 5}}
	with.NoTable = []string{"add_fee: the parameter total has the type Nat"}
	assertContains(t, Plan(with), []string{
		"## Conformance tables",
		"- cancel (source: src/order.ts:42): /run/laws/tables/cancel.json, 5 rows",
		"`- <def> | <repo> | <path of the test file in the repo>`",
		"No copy of it goes into a repo.",
		"`$FORGE_RUN/laws/tables/<def>.json`",
		"The file name of the test has the word `forgeconf`",
		"One task that names the test path in `Files:`.",
		"A helper that only the conformance tests use is a file of its own, with the word `forgeconf` in its file name",
		"## Operations of the model with no table",
		"- add_fee: the parameter total has the type Nat",
	})
	assertNotContains(t, Plan(base), []string{"## Conformance tables", "## Operations of the model with no table"})
}

// TestBranchNoteNamesTheBranchAndThePullRequest checks the note that tells two entries of one repo apart. An entry
// with no branch gets no note, so its line has no empty branch name.
func TestBranchNoteNamesTheBranchAndThePullRequest(t *testing.T) {
	for _, c := range []struct {
		repo RepoRef
		want string
	}{
		{RepoRef{Name: "app"}, ""},
		{RepoRef{Name: "app", PR: 7}, ""},
		{RepoRef{Name: "app", Branch: "feat/run"}, ", branch feat/run"},
		{RepoRef{Name: "app-pr-7", Branch: "feat/x", PR: 7}, ", branch feat/x, pull request #7"},
	} {
		if got := branchNote(c.repo); got != c.want {
			t.Errorf("branchNote(%+v) = %q, want %q", c.repo, got, c.want)
		}
	}
}

// TestExploreVaultBlock checks that the explore task asks for the vault note only when the vault is on, and that
// the block names the folders of the vault.
func TestExploreVaultBlock(t *testing.T) {
	base := ExploreInput{
		Mode: "auto", RequestPath: "/run/request.md", SpecPath: "/run/SPEC.md",
		OutputPath: "/run/out.md", Worktree: "/ws/wt/app",
	}
	if got := Explore(base); strings.Contains(got, "Vault note") {
		t.Errorf("the task names the vault note with the vault off:\n%s", got)
	}
	ask := "Vault note: write the section `## Vault note` in the spec."
	tests := []struct {
		name   string
		ref    VaultRef
		want   string
		unwant string
	}{
		{"folders", VaultRef{Folders: []string{"__WORK__/auth", "__WORK__/payment"}}, "Folders that exist in the vault:\n- __WORK__/auth\n- __WORK__/payment\n", "could not read"},
		{"no folder yet", VaultRef{}, "The vault has no module folder yet.", "Folders that exist"},
		{"folders not read", VaultRef{Unknown: true}, "The program could not read the folders of the vault.", "has no module folder"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := base
			in.Vault = &tt.ref
			got := Explore(in)
			assertContains(t, got, []string{ask, tt.want})
			if strings.Contains(got, tt.unwant) {
				t.Errorf("the task has %q:\n%s", tt.unwant, got)
			}
			if !strings.HasSuffix(got, endRule+"\n") {
				t.Errorf("the end rule is not the last line:\n%s", got)
			}
		})
	}
}

// TestTasksNameTheFacts checks that each task names the facts that its agent must judge, cover, or repair, and that a
// run with no such fact has no such part.
func TestTasksNameTheFacts(t *testing.T) {
	audit := Audit(AuditInput{OwnFacts: []string{"F1", "F4"}})
	assertContains(t, audit, []string{"## Facts with the label own\nF1, F4\n", "`## Raised facts`"})
	assertNotContains(t, Audit(AuditInput{}), []string{"Raised facts"})

	laws := Laws(LawsInput{OutsideFacts: []string{"F2", "F3"}, UnknownFacts: []string{"F5"}})
	assertContains(t, laws, []string{"- Label outside: F2, F3. ", "- Label unknown: F5. Name each one in a test line or in a line under `## Risks`."})
	assertNotContains(t, Laws(LawsInput{}), []string{"Facts that need a line"})

	problems := []string{"fact F1 has no REF"}
	want := []string{"## Facts to repair\n", "- fact F1 has no REF\n"}
	assertContains(t, Explore(ExploreInput{Mode: "auto", FactProblems: problems}), want)
	assertContains(t, Spec(SpecInput{FactProblems: problems}), want)
	assertNotContains(t, Explore(ExploreInput{Mode: "auto"}), []string{"Facts to repair"})
}

// TestFixOfTheChecksShowsTheFirstNewLines checks that a check with many new lines does not fill the task: the task shows
// the first ones, says how many more there are, and names the file with all of them.
func TestFixOfTheChecksShowsTheFirstNewLines(t *testing.T) {
	var lines []string
	for i := 1; i <= checkLinesLimit+3; i++ {
		lines = append(lines, fmt.Sprintf("%d: a.ts: error E%d.", i, i))
	}
	got := Fix(FixInput{Kind: "checks", Checks: []FailedCheck{{Repo: "app", Name: "lint", Command: "npm run lint", NewLines: strings.Join(lines, "\n"), NewPath: "/r/new.txt", OutputPath: "/r/out.txt"}}})
	for _, want := range []string{"app, lint: `npm run lint`", fmt.Sprintf("error E%d.\n... and 3 more lines", checkLinesLimit), "/r/new.txt", "/r/out.txt"} {
		if !strings.Contains(got, want) {
			t.Errorf("the task lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, fmt.Sprintf("error E%d.", checkLinesLimit+1)) {
		t.Errorf("the task shows more than %d lines", checkLinesLimit)
	}
}
