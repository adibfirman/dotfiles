package view

import (
	"path/filepath"
	"reflect"
	"testing"

	"forge/internal/store"
)

// TestBuildFactNodesBetweenQuestionsAndExplore checks the order and the arrows of a round with
// a questions node, two fact nodes, and the explore node.
func TestBuildFactNodesBetweenQuestionsAndExplore(t *testing.T) {
	round := store.Round{N: 1, Start: store.StepExplore, Status: store.RoundRunning, Step: store.StepExplore, Nodes: []store.Node{
		mkNode("questions", store.StepExplore, store.KindQuestions, store.NodeDone, 1),
		mkNode("fact-r1-q2", store.StepExplore, store.KindFact, store.NodeDone, 1),
		mkNode("fact-r2-q1", store.StepExplore, store.KindFact, store.NodeDone, 1),
		mkNode("fact-r1-q1", store.StepExplore, store.KindFact, store.NodeDone, 1),
		mkNode("explore", store.StepExplore, store.KindExplore, store.NodeRunning, 1),
		mkNode("laws", store.StepProve, store.KindLaws, store.NodeWaiting, 0),
	}}

	st := Build(store.Run{ID: "run-1"}, []store.Round{round}, 0, "")

	wantIDs := []string{"questions", "fact-r1-q1", "fact-r1-q2", "fact-r2-q1", "explore", "laws"}
	if got := nodeIDs(st.Nodes); !reflect.DeepEqual(got, wantIDs) {
		t.Errorf("node order = %v, want %v", got, wantIDs)
	}
	wantEdges := [][2]string{
		{"questions", "fact-r1-q1"}, {"questions", "fact-r1-q2"}, {"questions", "fact-r2-q1"},
		{"fact-r1-q1", "explore"}, {"fact-r1-q2", "explore"}, {"fact-r2-q1", "explore"},
		{"explore", "laws"},
	}
	if !reflect.DeepEqual(st.Edges, wantEdges) {
		t.Errorf("edges = %v, want %v", st.Edges, wantEdges)
	}
}

// TestBuildQuestionsWithoutFactsLinksToExplore checks the arrow from questions when a round has no fact node.
func TestBuildQuestionsWithoutFactsLinksToExplore(t *testing.T) {
	round := store.Round{N: 1, Start: store.StepExplore, Status: store.RoundRunning, Step: store.StepExplore, Nodes: []store.Node{
		mkNode("questions", store.StepExplore, store.KindQuestions, store.NodeDone, 1),
		mkNode("explore", store.StepExplore, store.KindExplore, store.NodeRunning, 1),
	}}
	st := Build(store.Run{ID: "run-1"}, []store.Round{round}, 0, "")
	want := [][2]string{{"questions", "explore"}}
	if !reflect.DeepEqual(st.Edges, want) {
		t.Errorf("edges = %v, want %v", st.Edges, want)
	}
}

// TestBuildOutputOfNodes checks the output field: an agent node, a proof, the questions, a fact,
// the explore node with its spec, and a node with no file gives an empty output.
func TestBuildOutputOfNodes(t *testing.T) {
	dir := t.TempDir()
	run := store.Run{ID: "run-1", Dir: dir}
	writeTestFile(t, filepath.Join(dir, "explore", "questions-r1.md"), "Q1 [fact]: x\n")
	writeTestFile(t, filepath.Join(dir, "explore", "facts", "r1-q1.md"), "ANSWER: y\nREF: a.go:1\n")
	writeTestFile(t, filepath.Join(dir, "SPEC.md"), "# Spec\n")
	writeTestFile(t, filepath.Join(dir, "laws", "alpha", "result.md"), "proved\n")
	writeTestFile(t, filepath.Join(dir, "rounds", "001", "out", "review.md"), "VERDICT: pass\n")
	round := store.Round{N: 1, Start: store.StepExplore, Status: store.RoundRunning, Step: store.StepExecute, Nodes: []store.Node{
		mkNode("questions", store.StepExplore, store.KindQuestions, store.NodeDone, 1),
		mkNode("fact-r1-q1", store.StepExplore, store.KindFact, store.NodeDone, 1),
		mkNode("fact-r1-q2", store.StepExplore, store.KindFact, store.NodeFailed, 1),
		mkNode("explore", store.StepExplore, store.KindExplore, store.NodeDone, 1),
		{ID: "proof-alpha", Step: store.StepProve, Kind: store.KindProof, Title: "Prove: alpha", Law: "alpha", Status: store.NodeDone, Tries: 1},
		mkNode("plan", store.StepPlan, store.KindPlan, store.NodeWaiting, 0),
		mkNode("review", store.StepExecute, store.KindReview, store.NodeDone, 1),
	}}

	st := Build(run, []store.Round{round}, 0, "")

	want := map[string]string{
		"questions":   filepath.Join(dir, "explore", "questions-r1.md"),
		"fact-r1-q1":  filepath.Join(dir, "explore", "facts", "r1-q1.md"),
		"fact-r1-q2":  "",
		"explore":     filepath.Join(dir, "SPEC.md"),
		"proof-alpha": filepath.Join(dir, "laws", "alpha", "result.md"),
		"plan":        "",
		"review":      filepath.Join(dir, "rounds", "001", "out", "review.md"),
	}
	for id, path := range want {
		if got := findNode(t, st, id).Output; got != path {
			t.Errorf("%s output = %q, want %q", id, got, path)
		}
	}
}

// TestBuildOutputEmptyWithoutRunDir checks that an old run with no folder gives no output.
func TestBuildOutputEmptyWithoutRunDir(t *testing.T) {
	round := store.Round{N: 1, Start: store.StepExplore, Status: store.RoundDone, Step: store.StepDone, Nodes: []store.Node{
		mkNode("explore", store.StepExplore, store.KindExplore, store.NodeDone, 1),
	}}
	st := Build(store.Run{ID: "run-1"}, []store.Round{round}, 0, "")
	if got := findNode(t, st, "explore").Output; got != "" {
		t.Errorf("output = %q, want empty", got)
	}
}

// TestBuildCodeEdgesFollowDeps checks the arrows of three code nodes where T3 depends on T1 and T2.
func TestBuildCodeEdgesFollowDeps(t *testing.T) {
	round := store.Round{N: 1, Start: store.StepExplore, Status: store.RoundRunning, Step: store.StepExecute, Nodes: []store.Node{
		mkNode("explore", store.StepExplore, store.KindExplore, store.NodeDone, 1),
		mkNode("laws", store.StepProve, store.KindLaws, store.NodeDone, 1),
		mkNode("plan", store.StepPlan, store.KindPlan, store.NodeDone, 1),
		{ID: "code-T1", Step: store.StepExecute, Kind: store.KindCode, Title: "Code: T1", Task: "T1", Status: store.NodeDone, Deps: []string{"plan"}},
		{ID: "code-T2", Step: store.StepExecute, Kind: store.KindCode, Title: "Code: T2", Task: "T2", Status: store.NodeDone, Deps: []string{"plan"}},
		{ID: "code-T3", Step: store.StepExecute, Kind: store.KindCode, Title: "Code: T3", Task: "T3", Status: store.NodeWaiting, Deps: []string{"plan", "code-T1", "code-T2"}},
		mkNode("tests", store.StepExecute, store.KindTests, store.NodeWaiting, 0),
	}}

	st := Build(store.Run{ID: "run-1"}, []store.Round{round}, 0, "")

	wantEdges := [][2]string{
		{"explore", "laws"}, {"laws", "plan"},
		{"code-T1", "code-T3"}, {"code-T2", "code-T3"},
		{"plan", "code-T1"}, {"plan", "code-T2"},
		{"code-T3", "tests"},
	}
	if !reflect.DeepEqual(st.Edges, wantEdges) {
		t.Errorf("edges = %v, want %v", st.Edges, wantEdges)
	}
}

// TestBuildSetupEdges checks that a round with a setup node draws plan → setup → code, and puts the setup
// node before the code node.
func TestBuildSetupEdges(t *testing.T) {
	round := store.Round{N: 1, Start: store.StepExplore, Status: store.RoundRunning, Step: store.StepExecute, Nodes: []store.Node{
		mkNode("explore", store.StepExplore, store.KindExplore, store.NodeDone, 1),
		mkNode("laws", store.StepProve, store.KindLaws, store.NodeDone, 1),
		mkNode("plan", store.StepPlan, store.KindPlan, store.NodeDone, 1),
		{ID: "code-T1", Step: store.StepExecute, Kind: store.KindCode, Title: "Code: T1", Task: "T1", Status: store.NodeWaiting, Deps: []string{"setup"}},
		{ID: "setup", Step: store.StepExecute, Kind: store.KindSetup, Title: "Get the worktrees ready", Status: store.NodeDone, Deps: []string{"plan"}},
		mkNode("review", store.StepExecute, store.KindReview, store.NodeWaiting, 0),
		mkNode("tests", store.StepExecute, store.KindTests, store.NodeWaiting, 0),
	}}

	// A round from before the checks node goes from the tests to the review.
	old := [][2]string{
		{"explore", "laws"}, {"laws", "plan"},
		{"plan", "setup"}, {"setup", "code-T1"},
		{"code-T1", "tests"}, {"tests", "review"},
	}
	if st := Build(store.Run{ID: "run-1"}, []store.Round{round}, 0, ""); !reflect.DeepEqual(st.Edges, old) {
		t.Errorf("edges with no checks node = %v, want %v", st.Edges, old)
	}
	round.Nodes = append(round.Nodes, mkNode("checks", store.StepExecute, store.KindChecks, store.NodeWaiting, 0))

	st := Build(store.Run{ID: "run-1"}, []store.Round{round}, 0, "")

	wantEdges := [][2]string{
		{"explore", "laws"}, {"laws", "plan"},
		{"plan", "setup"}, {"setup", "code-T1"},
		{"code-T1", "tests"}, {"tests", "checks"}, {"checks", "review"},
	}
	if !reflect.DeepEqual(st.Edges, wantEdges) {
		t.Errorf("edges = %v, want %v", st.Edges, wantEdges)
	}
	setupAt, codeAt := -1, -1
	for i, n := range st.Nodes {
		switch n.ID {
		case "setup":
			setupAt = i
		case "code-T1":
			codeAt = i
		}
	}
	if setupAt < 0 || codeAt < 0 || setupAt > codeAt {
		t.Errorf("node order: setup at %d, code-T1 at %d, want setup first", setupAt, codeAt)
	}
}

// TestBuildPublishEdges checks the arrows of a round with a publish node: commit → publish → report, and no
// arrow from the commit straight to the report.
func TestBuildPublishEdges(t *testing.T) {
	round := store.Round{N: 1, Start: store.StepExecute, Status: store.RoundRunning, Step: store.StepExecute, Nodes: []store.Node{
		mkNode("review", store.StepExecute, store.KindReview, store.NodeDone, 1),
		mkNode("commit-app", store.StepExecute, store.KindCommit, store.NodeDone, 1),
		mkNode("publish-app", store.StepExecute, store.KindPublish, store.NodeWaiting, 0),
		mkNode("report", store.StepExecute, store.KindReport, store.NodeWaiting, 0),
	}}
	st := Build(store.Run{ID: "run-1"}, []store.Round{round}, 0, "")
	want := [][2]string{{"review", "commit-app"}, {"commit-app", "publish-app"}, {"publish-app", "report"}}
	if !reflect.DeepEqual(st.Edges, want) {
		t.Errorf("edges = %v, want %v", st.Edges, want)
	}
}
