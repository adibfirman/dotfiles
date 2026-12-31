package view

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"forge/internal/store"
)

// mkNode returns a store node with its title set to its id.
func mkNode(id string, step store.Step, kind store.NodeKind, status store.NodeStatus, tries int) store.Node {
	return store.Node{ID: id, Step: step, Kind: kind, Title: id, Status: status, Tries: tries}
}

// nodeIDs returns the ids of the nodes, in order.
func nodeIDs(nodes []NodeInfo) []string {
	out := make([]string, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, n.ID)
	}
	return out
}

// findNode returns the node with the given id, and fails the test when it is missing.
func findNode(t *testing.T, st Status, id string) NodeInfo {
	t.Helper()
	for _, n := range st.Nodes {
		if n.ID == id {
			return n
		}
	}
	t.Fatalf("node %q is not in the status; nodes are %v", id, nodeIDs(st.Nodes))
	return NodeInfo{}
}

// statusOfStep returns the status of the named step.
func statusOfStep(t *testing.T, st Status, name string) string {
	t.Helper()
	for _, s := range st.Steps {
		if s.Name == name {
			return s.Status
		}
	}
	t.Fatalf("step %q is not in the status", name)
	return ""
}

// writeTestFile writes content to path, and creates the folders above it.
func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("make folders for %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestBuildOrdersProofsAndFoldsTries(t *testing.T) {
	round := store.Round{N: 1, Start: store.StepExplore, Status: store.RoundRunning, Step: store.StepProve, Nodes: []store.Node{
		mkNode("explore", store.StepExplore, store.KindExplore, store.NodeDone, 1),
		mkNode("laws", store.StepProve, store.KindLaws, store.NodeDone, 1),
		{ID: "proof-beta", Step: store.StepProve, Kind: store.KindProof, Title: "Prove: beta", Law: "beta",
			Status: store.NodeFailed, Tries: 1, LastError: "counterexample found"},
		{ID: "proof-alpha", Step: store.StepProve, Kind: store.KindProof, Title: "Prove: alpha", Law: "alpha",
			Status: store.NodeRunning, Tries: 2,
			Decisions: []store.Decision{{At: "2026-11-23T10:00:00Z", Try: 1, Kind: store.DecisionRetry, Reason: "needs a hint"}}},
		{ID: "proof-gamma", Step: store.StepProve, Kind: store.KindProof, Title: "Prove: gamma", Law: "gamma",
			Status: store.NodeDone, Tries: 1},
		mkNode("plan", store.StepPlan, store.KindPlan, store.NodeWaiting, 0),
	}}

	st := Build(store.Run{ID: "run-1", Dir: "/runs/run-1"}, []store.Round{round}, 0, "")

	wantIDs := []string{"explore", "laws", "proof-alpha", "proof-beta", "proof-gamma", "plan"}
	if got := nodeIDs(st.Nodes); !reflect.DeepEqual(got, wantIDs) {
		t.Errorf("node order = %v, want %v", got, wantIDs)
	}
	wantSteps := map[string]string{"explore": "done", "prove": "failed", "plan": "waiting", "execute": "waiting"}
	for name, want := range wantSteps {
		if got := statusOfStep(t, st, name); got != want {
			t.Errorf("step %s = %q, want %q", name, got, want)
		}
	}
	if got := findNode(t, st, "proof-alpha").Note; got != "2 tries, Coordinator: try again: needs a hint" {
		t.Errorf("alpha note = %q", got)
	}
	if got := findNode(t, st, "proof-beta").Note; got != "counterexample found" {
		t.Errorf("beta note = %q, want the last error", got)
	}
	if got := findNode(t, st, "proof-gamma").Note; got != "" {
		t.Errorf("gamma note = %q, want empty for one try with no decision", got)
	}
	wantEdges := [][2]string{
		{"explore", "laws"},
		{"laws", "proof-alpha"}, {"laws", "proof-beta"}, {"laws", "proof-gamma"},
		{"proof-alpha", "plan"}, {"proof-beta", "plan"}, {"proof-gamma", "plan"},
	}
	if !reflect.DeepEqual(st.Edges, wantEdges) {
		t.Errorf("edges = %v, want %v", st.Edges, wantEdges)
	}
}

func TestDoneNodeNoteShowsOnlyTries(t *testing.T) {
	round := store.Round{N: 1, Start: store.StepExplore, Status: store.RoundRunning, Nodes: []store.Node{
		{ID: "code-1", Step: store.StepExecute, Kind: store.KindCode, Title: "code-1", Status: store.NodeDone, Tries: 2,
			Decisions: []store.Decision{{At: "2026-11-23T10:00:00Z", Try: 1, Kind: store.DecisionStop, Reason: "old stop"}}},
	}}

	st := Build(store.Run{ID: "run-1"}, []store.Round{round}, 0, "")

	if got := findNode(t, st, "code-1").Note; got != "2 tries" {
		t.Errorf("done node note = %q, want %q", got, "2 tries")
	}
}

func TestBuildFoldsTestFixIntoTests(t *testing.T) {
	round := store.Round{N: 1, Start: store.StepExplore, Status: store.RoundRunning, Nodes: []store.Node{
		mkNode("plan", store.StepPlan, store.KindPlan, store.NodeDone, 1),
		mkNode("code-1", store.StepExecute, store.KindCode, store.NodeDone, 1),
		mkNode("tests", store.StepExecute, store.KindTests, store.NodeFailed, 1),
		{ID: "fix-tests", Step: store.StepExecute, Kind: store.KindFix, Status: store.NodeRunning, Tries: 1, Deps: []string{"tests"}},
	}}

	st := Build(store.Run{ID: "run-1"}, []store.Round{round}, 0, "")

	for _, n := range st.Nodes {
		if n.Kind == string(store.KindFix) {
			t.Errorf("fix node %q is in the status, want it folded", n.ID)
		}
	}
	tests := findNode(t, st, "tests")
	if tests.Status != "running" {
		t.Errorf("tests status = %q, want running while the fix runs", tests.Status)
	}
	if tests.Tries != 2 {
		t.Errorf("tests tries = %d, want 2 (its own try plus the fix try)", tests.Tries)
	}
	if !strings.HasPrefix(tests.Note, "fixing") {
		t.Errorf("tests note = %q, want it to start with fixing", tests.Note)
	}
	if got := statusOfStep(t, st, "execute"); got != "running" {
		t.Errorf("execute step = %q, want running", got)
	}
}

func TestBuildFoldsFixByTaskBeforeDeps(t *testing.T) {
	round := store.Round{N: 1, Start: store.StepExplore, Status: store.RoundRunning, Nodes: []store.Node{
		mkNode("tests", store.StepExecute, store.KindTests, store.NodeDone, 1),
		mkNode("review", store.StepExecute, store.KindReview, store.NodeFailed, 1),
		// The Task names the review. The Deps name the tests, which must not win.
		{ID: "fix-review", Step: store.StepExecute, Kind: store.KindFix, Status: store.NodeRunning, Tries: 1,
			Task: "review", Deps: []string{"tests"}},
	}}

	st := Build(store.Run{ID: "run-1"}, []store.Round{round}, 0, "")

	review := findNode(t, st, "review")
	if review.Status != "running" || review.Tries != 2 || !strings.HasPrefix(review.Note, "fixing") {
		t.Errorf("review = status %q, tries %d, note %q; want running, 2 tries, note starting with fixing",
			review.Status, review.Tries, review.Note)
	}
	if got := findNode(t, st, "tests"); got.Tries != 1 || got.Status != "done" {
		t.Errorf("tests = status %q, tries %d; want done with 1 try, the fix must not attach to it", got.Status, got.Tries)
	}
	if got := len(st.Nodes); got != 2 {
		t.Errorf("node count = %d, want 2 (the fix is folded)", got)
	}
}

func TestBuildStepsWithoutNodesAreDone(t *testing.T) {
	t.Run("done round shows empty steps as done", func(t *testing.T) {
		round := store.Round{N: 1, Start: store.StepExplore, Step: store.StepDone, Status: store.RoundDone, Nodes: []store.Node{
			mkNode("explore", store.StepExplore, store.KindExplore, store.NodeDone, 1),
		}}
		st := Build(store.Run{ID: "run-1"}, []store.Round{round}, 0, "")
		for _, name := range []string{"explore", "prove", "plan", "execute"} {
			if got := statusOfStep(t, st, name); got != "done" {
				t.Errorf("step %s = %q, want done in a done round", name, got)
			}
		}
	})
	t.Run("empty steps before the round step are done", func(t *testing.T) {
		round := store.Round{N: 1, Start: store.StepExplore, Step: store.StepExecute, Status: store.RoundRunning, Nodes: []store.Node{
			mkNode("explore", store.StepExplore, store.KindExplore, store.NodeDone, 1),
		}}
		st := Build(store.Run{ID: "run-1"}, []store.Round{round}, 0, "")
		for _, name := range []string{"prove", "plan"} {
			if got := statusOfStep(t, st, name); got != "done" {
				t.Errorf("step %s = %q, want done (before round step execute)", name, got)
			}
		}
		if got := statusOfStep(t, st, "execute"); got != "waiting" {
			t.Errorf("execute step = %q, want waiting (it is the round step, with no nodes)", got)
		}
	})
}

func TestBuildRoundStartedAtExecuteMarksEarlierStepsDone(t *testing.T) {
	round := store.Round{N: 1, Start: store.StepExecute, Status: store.RoundRunning, Nodes: []store.Node{
		mkNode("code-1", store.StepExecute, store.KindCode, store.NodeRunning, 1),
	}}

	st := Build(store.Run{ID: "run-1"}, []store.Round{round}, 0, "")

	for _, name := range []string{"explore", "prove", "plan"} {
		if got := statusOfStep(t, st, name); got != "done" {
			t.Errorf("step %s = %q, want done for a round that started at execute", name, got)
		}
	}
	if got := statusOfStep(t, st, "execute"); got != "running" {
		t.Errorf("execute step = %q, want running", got)
	}
}

// TestBuildLinksARandomTestToTheProofOfItsLaw checks the arrows of the random tests: to the proof of the same law, to
// the plan for a law with no proof in the round, and to the report in a round with no plan.
func TestBuildLinksARandomTestToTheProofOfItsLaw(t *testing.T) {
	nodes := []store.Node{
		mkNode("laws", store.StepProve, store.KindLaws, store.NodeDone, 1),
		mkNode("pbt-a", store.StepProve, store.KindPBT, store.NodeDone, 1),
		mkNode("pbt-b", store.StepProve, store.KindPBT, store.NodeDone, 1),
		mkNode("proof-b", store.StepProve, store.KindProof, store.NodeDone, 1),
		mkNode("proof-c", store.StepProve, store.KindProof, store.NodeDone, 1),
	}
	for _, last := range []store.Node{
		mkNode("plan", store.StepPlan, store.KindPlan, store.NodeDone, 1),
		mkNode("report", store.StepProve, store.KindReport, store.NodeDone, 1),
	} {
		round := store.Round{N: 1, Start: store.StepProve, Status: store.RoundRunning, Nodes: append(slices.Clone(nodes), last)}
		st := Build(store.Run{ID: "run-1"}, []store.Round{round}, 0, "")
		want := [][2]string{{"laws", "pbt-a"}, {"laws", "pbt-b"}, {"pbt-a", last.ID}, {"pbt-b", "proof-b"}, {"laws", "proof-c"}, {"proof-b", last.ID}, {"proof-c", last.ID}}
		if !reflect.DeepEqual(st.Edges, want) {
			t.Errorf("edges to %s = %v, want %v", last.ID, st.Edges, want)
		}
	}
}

func TestBuildProoflessRoundLinksLawsToPlan(t *testing.T) {
	round := store.Round{N: 1, Start: store.StepProve, Status: store.RoundRunning, Nodes: []store.Node{
		mkNode("laws", store.StepProve, store.KindLaws, store.NodeDone, 1),
		mkNode("plan", store.StepPlan, store.KindPlan, store.NodeDone, 1),
		mkNode("code-1", store.StepExecute, store.KindCode, store.NodeDone, 1),
	}}

	st := Build(store.Run{ID: "run-1"}, []store.Round{round}, 0, "")

	want := [][2]string{{"laws", "plan"}, {"plan", "code-1"}}
	if !reflect.DeepEqual(st.Edges, want) {
		t.Errorf("edges = %v, want %v", st.Edges, want)
	}
}

func TestTextShowsMarksAndResumeLineForStoppedRound(t *testing.T) {
	round := store.Round{N: 1, Start: store.StepExplore, Status: store.RoundStopped, StopReason: "a tool failed", Nodes: []store.Node{
		mkNode("explore", store.StepExplore, store.KindExplore, store.NodeDone, 1),
		{ID: "laws", Step: store.StepProve, Kind: store.KindLaws, Title: "Write the laws", Status: store.NodeRunning, Tries: 1},
		{ID: "proof-a", Step: store.StepProve, Kind: store.KindProof, Title: "Prove: alpha", Law: "alpha",
			Status: store.NodeFailed, Tries: 1, LastError: "x"},
		{ID: "proof-b", Step: store.StepProve, Kind: store.KindProof, Title: "Prove: beta", Law: "beta",
			Status: store.NodeStopped, Tries: 1},
		{ID: "proof-c", Step: store.StepProve, Kind: store.KindProof, Title: "Prove: gamma", Law: "gamma",
			Status: store.NodeWaiting, Tries: 0},
	}}

	text := Text(Build(store.Run{ID: "run-1", Dir: "/runs/run-1"}, []store.Round{round}, 0, ""))

	wantLines := []string{
		"  ✓ explore",
		"  ● Write the laws",
		"  ✗ Prove: alpha [x]",
		"  ■ Prove: beta",
		"  · Prove: gamma",
		"Stop reason: a tool failed",
		"Run: forge resume --run /runs/run-1",
	}
	for _, line := range wantLines {
		if !strings.Contains(text, line) {
			t.Errorf("text does not contain %q:\n%s", line, text)
		}
	}
}

func TestBuildOldReadsCyclesAsRounds(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "run.json"), `{"ticket":"local-old-run","branch":"main"}`)
	writeTestFile(t, filepath.Join(dir, "context.md"), "# Fix the draft row\n\nMore text\n")
	writeTestFile(t, filepath.Join(dir, "cycles", "001-first", "events.jsonl"), strings.Join([]string{
		`{"kind":"cycle_open","phase":"grill","data":{"start":"grill"}}`,
		`{"kind":"node_add","phase":"grill","node":"grill-r1","data":{"role":"grill"}}`,
		`{"kind":"node_start","phase":"grill","node":"grill-r1","data":{"role":"grill","name":"term-1"}}`,
		`{"kind":"node_done","phase":"grill","node":"grill-r1","data":{"outcome":{"kind":"More"},"summary":"facts written"}}`,
		`{"kind":"phase_done","phase":"grill","data":{}}`,
		`{"kind":"node_add","phase":"verify","node":"prove-draft-keeps-row-c1","data":{"role":"law-proof"}}`,
		`{"kind":"node_start","phase":"verify","node":"prove-draft-keeps-row-c1","data":{"role":"law-proof","name":"term-2"}}`,
		`{"kind":"node_fail","phase":"verify","node":"prove-draft-keeps-row-c1","data":{"sig":"counterexample"}}`,
		`{"kind":"node_start","phase":"verify","node":"prove-draft-keeps-row-c1","data":{"role":"law-proof","name":"term-3"}}`,
		`{"kind":"node_done","phase":"verify","node":"prove-draft-keeps-row-c1","data":{"outcome":{"kind":"Pass"},"summary":"proved"}}`,
		`{"kind":"phase_done","phase":"verify","data":{}}`,
		`not json and must be skipped`,
	}, "\n"))
	writeTestFile(t, filepath.Join(dir, "cycles", "002-second", "events.jsonl"), strings.Join([]string{
		`{"kind":"cycle_open","phase":"exec","data":{"start":"exec"}}`,
		`{"kind":"node_add","phase":"exec","node":"code-1","data":{"role":"code"}}`,
		`{"kind":"node_start","phase":"exec","node":"code-1","data":{"role":"code","name":"term-4"}}`,
		`{"kind":"node_done","phase":"exec","node":"code-1","data":{"summary":"code done"}}`,
		`{"kind":"phase_done","phase":"exec","data":{}}`,
	}, "\n"))

	newest, err := BuildOld(dir, 0)
	if err != nil {
		t.Fatalf("BuildOld newest: %v", err)
	}
	if !newest.Run.Old {
		t.Errorf("run.old = false, want true")
	}
	if newest.Run.Title != "Fix the draft row" {
		t.Errorf("title = %q, want the first line of context.md", newest.Run.Title)
	}
	if len(newest.Rounds) != 2 || newest.Rounds[0].N != 1 || newest.Rounds[1].N != 2 {
		t.Errorf("rounds = %+v, want cycles 1 and 2", newest.Rounds)
	}
	if newest.Round != 2 {
		t.Errorf("newest round = %d, want 2", newest.Round)
	}
	if got := statusOfStep(t, newest, "execute"); got != "done" {
		t.Errorf("execute step of cycle 2 = %q, want done", got)
	}
	if got := findNode(t, newest, "code-1").Title; got != "Code" {
		t.Errorf("code node title = %q, want Code", got)
	}

	first, err := BuildOld(dir, 1)
	if err != nil {
		t.Fatalf("BuildOld pick 1: %v", err)
	}
	if first.Round != 1 {
		t.Errorf("picked round = %d, want 1", first.Round)
	}
	proof := findNode(t, first, "prove-draft-keeps-row-c1")
	if proof.Title != "Prove: draft keeps row" {
		t.Errorf("proof title = %q, want the law name with spaces", proof.Title)
	}
	if proof.Step != "prove" || proof.Kind != "proof" {
		t.Errorf("proof step/kind = %q/%q, want prove/proof", proof.Step, proof.Kind)
	}
	if proof.Tries != 2 || proof.Note != "2 tries" {
		t.Errorf("proof tries/note = %d/%q, want 2 and \"2 tries\"", proof.Tries, proof.Note)
	}
	if got := findNode(t, first, "grill-r1").Title; got != "Grill" {
		t.Errorf("grill node title = %q, want Grill", got)
	}
	// Cycle 1 is done, so its step with no nodes shows done.
	if got := statusOfStep(t, first, "plan"); got != "done" {
		t.Errorf("plan step of done cycle 1 = %q, want done (no plan nodes, round done)", got)
	}
	wantEdges := [][2]string{{"grill-r1", "prove-draft-keeps-row-c1"}}
	if !reflect.DeepEqual(first.Edges, wantEdges) {
		t.Errorf("edges = %v, want %v", first.Edges, wantEdges)
	}
}

func TestIsOldRunAndOldSpecPath(t *testing.T) {
	t.Run("old run has no format and a cycles folder", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "run.json"), `{"ticket":"a"}`)
		if err := os.MkdirAll(filepath.Join(dir, "cycles"), 0o755); err != nil {
			t.Fatal(err)
		}
		if !IsOldRun(dir) {
			t.Errorf("IsOldRun = false, want true")
		}
	})
	t.Run("format 3 is a new run", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "run.json"), `{"format":3,"id":"b"}`)
		if err := os.MkdirAll(filepath.Join(dir, "cycles"), 0o755); err != nil {
			t.Fatal(err)
		}
		if IsOldRun(dir) {
			t.Errorf("IsOldRun = true for format 3, want false")
		}
	})
	t.Run("no cycles folder is not an old run", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, filepath.Join(dir, "run.json"), `{"ticket":"c"}`)
		if IsOldRun(dir) {
			t.Errorf("IsOldRun = true without a cycles folder, want false")
		}
	})
	t.Run("grill spec wins over a newer gate spec", func(t *testing.T) {
		dir := t.TempDir()
		grill := filepath.Join(dir, "cycles", "001-a", "grill", "SPEC.md")
		writeTestFile(t, grill, "# a")
		writeTestFile(t, filepath.Join(dir, "cycles", "002-b", "gate", "SPEC.md"), "# b")
		if got := OldSpecPath(dir); got != grill {
			t.Errorf("OldSpecPath = %q, want %q", got, grill)
		}
	})
	t.Run("gate spec is used when there is no grill spec", func(t *testing.T) {
		dir := t.TempDir()
		gate := filepath.Join(dir, "cycles", "001-a", "gate", "SPEC.md")
		writeTestFile(t, gate, "# a")
		if got := OldSpecPath(dir); got != gate {
			t.Errorf("OldSpecPath = %q, want %q", got, gate)
		}
	})
	t.Run("no spec gives empty path", func(t *testing.T) {
		dir := t.TempDir()
		if got := OldSpecPath(dir); got != "" {
			t.Errorf("OldSpecPath = %q, want empty", got)
		}
	})
}

func TestBuildPartialUntilRoundLeavesLaterStepsWaiting(t *testing.T) {
	round := store.Round{
		N:      1,
		Start:  store.StepExplore,
		Until:  store.StepPlan,
		Step:   store.StepDone,
		Status: store.RoundDone,
		Nodes: []store.Node{
			mkNode("spec", store.StepExplore, store.KindSpec, store.NodeDone, 1),
			mkNode("model", store.StepProve, store.KindModel, store.NodeDone, 1),
			mkNode("laws", store.StepProve, store.KindLaws, store.NodeDone, 1),
			mkNode("plan", store.StepPlan, store.KindPlan, store.NodeDone, 1),
			mkNode("report", store.StepPlan, store.KindReport, store.NodeDone, 1),
		},
	}

	st := Build(store.Run{ID: "run-1"}, []store.Round{round}, 0, "")

	if len(st.Rounds) != 1 || st.Rounds[0].Until != "plan" {
		t.Fatalf("rounds = %+v, want Until=plan", st.Rounds)
	}
	wantSteps := map[string]string{"explore": "done", "prove": "done", "plan": "done", "execute": "waiting"}
	for name, want := range wantSteps {
		if got := statusOfStep(t, st, name); got != want {
			t.Errorf("step %s = %q, want %q", name, got, want)
		}
	}
	wantEdges := [][2]string{{"spec", "model"}, {"model", "laws"}, {"laws", "plan"}, {"plan", "report"}}
	if !reflect.DeepEqual(st.Edges, wantEdges) {
		t.Errorf("edges = %v, want %v", st.Edges, wantEdges)
	}
}
