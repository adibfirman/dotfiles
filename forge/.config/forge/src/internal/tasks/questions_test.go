package tasks

import "testing"

func TestQuestions(t *testing.T) {
	repos := []RepoRef{{Name: "app", Path: "/ws/app", Worktree: "/ws/wt/app"}}
	t.Run("first round names every path and the rule", func(t *testing.T) {
		got := Questions(QuestionsInput{
			Mode: "auto", RequestPath: "/run/request.md", RefsIndexPath: "/run/refs/index.md",
			Worktree: "/ws/wt/app", Repos: repos, QuestionsPath: "/run/explore/questions-r1.md",
			OutputPath: "/run/rounds/001/out/questions.md",
		})
		assertContains(t, got, []string{
			"Mode: auto", "/run/request.md", "/run/refs/index.md", "/ws/wt/app",
			"- app: worktree /ws/wt/app (main checkout /ws/app)",
			"/run/explore/questions-r1.md", "/run/rounds/001/out/questions.md",
			"List the questions. Answer none of them. The fact nodes find the facts.",
			"`Q<n> [fact]: <text>`", "`Q<n> [choice]: <text>`",
		})
		assertNotContains(t, got, []string{"## Follow-up", "Earlier spec from an old run"})
	})
	t.Run("follow-up gives the text and the old spec, with no source label", func(t *testing.T) {
		got := Questions(QuestionsInput{
			Mode: "me", RequestPath: "/run/request.md", Worktree: "/ws/wt/app", Repos: repos,
			QuestionsPath: "/run/explore/questions-r1.md", OutputPath: "/run/out.md",
			Followup: &FollowupText{Text: "refunds go to the card"}, OldSpecPath: "/old/SPEC.md",
		})
		assertContains(t, got, []string{
			"Text: refunds go to the card", "ask only what the follow-up opens",
			"/old/SPEC.md",
		})
		assertNotContains(t, got, []string{"Source:"})
	})
	t.Run("workspace names the root and the repo folders", func(t *testing.T) {
		got := Questions(QuestionsInput{
			Mode: "auto", RequestPath: "/run/request.md", Worktree: "/ws/wt/app", Repos: repos,
			Workspace: true, Root: "/ws", RepoFolders: []string{"app", "api"},
			QuestionsPath: "/run/q.md", OutputPath: "/run/out.md",
		})
		assertContains(t, got, []string{
			"This run is in a workspace. Root: /ws",
			"Repo folders of the workspace: app (/ws/app), api (/ws/api)",
		})
	})
}

func TestFact(t *testing.T) {
	repos := []RepoRef{{Name: "app", Path: "/ws/app", Worktree: "/ws/wt/app"}}
	got := Fact(FactInput{
		Number: 3, Question: "Where is the login check?", FactPath: "/run/explore/facts/r1-q3.md",
		RequestPath: "/run/request.md", RefsIndexPath: "/run/refs/index.md",
		Worktree: "/ws/wt/app", Repos: repos, OutputPath: "/run/rounds/002/out/fact-r1-q3.md",
	})
	assertContains(t, got, []string{
		"Question Q3 [fact]: Where is the login check?",
		"/run/explore/facts/r1-q3.md", "/run/request.md", "/run/refs/index.md", "/ws/wt/app",
		"- app: worktree /ws/wt/app (main checkout /ws/app)", "/run/rounds/002/out/fact-r1-q3.md",
		"`ANSWER: <", "`REF: <", "## Detail", "SUMMARY:", "`technical` skill",
	})
	gotNoRefs := Fact(FactInput{Number: 1, Question: "x", FactPath: "/f.md", RequestPath: "/r.md", Worktree: "/w", OutputPath: "/o.md"})
	assertNotContains(t, gotNoRefs, []string{"References index:"})
}

func TestExploreFactFlow(t *testing.T) {
	repos := []RepoRef{{Name: "app", Path: "/ws/app", Worktree: "/ws/wt/app"}}
	base := ExploreInput{
		Mode: "auto", RequestPath: "/run/request.md", SpecPath: "/run/SPEC.md",
		OutputPath: "/run/out.md", Worktree: "/ws/wt/app", Repos: repos,
		QuestionsPaths: []string{"/run/explore/questions-r1.md"},
		FactsDir:       "/run/explore/facts",
		FactFiles:      []string{"/run/explore/facts/r1-q1.md", "/run/explore/facts/r1-q2.md"},
		AnswersPath:    "/run/explore/answers.md",
		FactRound:      1,
	}
	t.Run("not the last round asks for MORE facts", func(t *testing.T) {
		in := base
		in.NextQuestionsPath = "/run/explore/questions-r2.md"
		got := Explore(in)
		assertContains(t, got, []string{
			"Fact round: 1", "/run/explore/questions-r1.md", "/run/explore/facts",
			"/run/explore/facts/r1-q1.md", "/run/explore/facts/r1-q2.md",
			"write them to `/run/explore/questions-r2.md` as `Q<n> [fact]: ...` lines",
			"add the line `MORE: facts` to your output, and do not write the spec yet.",
			"Do no deep code search yourself",
		})
		assertNotContains(t, got, []string{"This is the last fact round"})
	})
	t.Run("last round writes the spec now", func(t *testing.T) {
		in := base
		in.FactRound = 2
		in.LastRound = true
		got := Explore(in)
		assertContains(t, got, []string{
			"Fact round: 2",
			"This is the last fact round. Write the spec now. An open fact goes under `## Assumptions`.",
		})
		assertNotContains(t, got, []string{"MORE: facts"})
	})
	t.Run("mode me writes the choice questions to the asks file and reads the answers file", func(t *testing.T) {
		in := base
		in.Mode = "me"
		in.AsksPath = "/run/explore/questions-for-you.md"
		in.NextQuestionsPath = "/run/explore/questions-r2.md"
		got := Explore(in)
		assertContains(t, got, []string{
			"Never ask in your terminal",
			"Add the line `MORE: answers` to your output and write no spec",
			"Asks file (you write your open choice questions here): /run/explore/questions-for-you.md",
			"Answers file (the chat of the run writes it, you only read it): /run/explore/answers.md",
		})
	})
	t.Run("mode auto names no asks file and no answers file", func(t *testing.T) {
		in := base
		in.AsksPath = "/run/explore/questions-for-you.md"
		got := Explore(in)
		assertNotContains(t, got, []string{"questions-for-you.md", "answers.md", "MORE: answers"})
	})
}

func TestCodeParallelParagraph(t *testing.T) {
	in := CodeInput{
		TaskID: "T1", TaskTitle: "Add the notice", TaskBody: "### T1: Add the notice\nRepo: app",
		Repo: RepoRef{Name: "app", Path: "/ws/app", Worktree: "/ws/wt/app"},
	}
	assertNotContains(t, Code(in), []string{"Other tasks can change other files"})
	in.Parallel = true
	assertContains(t, Code(in), []string{
		"Other tasks can change other files of this worktree at the same time.",
		"Touch only the files of your task.",
	})
}

func TestTitleFactFlow(t *testing.T) {
	tests := []struct {
		name, kind, taskTitle, want string
	}{
		{name: "questions", kind: "questions", want: "List the questions"},
		{name: "fact cut at ten words", kind: "fact", taskTitle: "one two three four five six seven eight nine ten eleven", want: "Find: one two three four five six seven eight nine ten …"},
		{name: "fact short", kind: "fact", taskTitle: "Where is it?", want: "Find: Where is it?"},
		{name: "explore is the spec node", kind: "explore", want: "Write the spec"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Title(tt.kind, "", "", "", tt.taskTitle, ""); got != tt.want {
				t.Errorf("Title = %q, want %q", got, tt.want)
			}
		})
	}
}
