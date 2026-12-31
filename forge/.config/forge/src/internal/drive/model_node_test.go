package drive

import (
	"path/filepath"
	"strings"
	"testing"

	"forge/internal/store"
)

// checkModelNow runs the model check on the newest round and returns its problem text.
func checkModelNow(e *env) string {
	e.t.Helper()
	problem, err := checkModel(e.run, e.d, e.latest())
	if err != nil {
		e.t.Fatalf("checkModel: %v", err)
	}
	return problem
}

// writeModel writes MODEL.bend and model.md of the run.
func (e *env) writeModel(model, mapText string) {
	writeTo(e.t, filepath.Join(e.run.LawsDir(), "MODEL.bend"), model)
	writeTo(e.t, filepath.Join(e.run.LawsDir(), "model.md"), mapText)
}

// TestModelNodeRunsBetweenExploreAndLaws checks that the model node starts after the explore node, and that the laws
// node is added only when the model node is done.
func TestModelNodeRunsBetweenExploreAndLaws(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExplore()
	e.writeSpec(specText)
	e.out("explore", "STATUS: done\n")
	e.tick()
	if e.node("model").Status != store.NodeRunning {
		t.Fatalf("model status = %s, want running after the explore node", e.node("model").Status)
	}
	r := e.latest()
	if r.Node("laws") != nil {
		t.Fatalf("the laws node exists before the model node is done")
	}
	e.modelDone()
	if e.node("model").Status != store.NodeDone {
		t.Fatalf("model status = %s, want done", e.node("model").Status)
	}
	laws := e.node("laws")
	if laws.Status != store.NodeRunning || !contains(laws.Deps, "audit") {
		t.Fatalf("laws status = %s, deps = %v, want running with the dep audit", laws.Status, laws.Deps)
	}
	if role := e.lastStart("model").Role; role != "model" {
		t.Fatalf("the model node started with the role %q, want model", role)
	}
	if task := e.lastStart("model").Task; !strings.Contains(task, "# Task: write the model") || !strings.Contains(task, "Map to write: ") {
		t.Fatalf("the model task lacks its header or the map path:\n%s", task)
	}
}

// TestModelCheckPassesAndSavesACopy checks that a good model and map pass, and that the round keeps a copy of the model.
func TestModelCheckPassesAndSavesACopy(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExplore()
	e.writeSpec(specText)
	e.writeModel(testModel, testModelMap)
	if problem := checkModelNow(e); problem != "" {
		t.Fatalf("problem = %q, want none", problem)
	}
	if got := readFile(t, modelCopyPath(e.run, e.latest().N)); got != testModel {
		t.Fatalf("the copy of the model = %q, want %q", got, testModel)
	}
}

// TestModelCheckRefuses checks each reason for which the program refuses a model or its map, and two good sources.
func TestModelCheckRefuses(t *testing.T) {
	cases := []struct {
		name    string
		model   string
		mapText string
		want    string // a part of the problem, or "" for no problem
	}{
		{"a source in the code that exists", testModel, "## Defs\n- draft_keeps | README.md:1\n\n## States\n\n## Left out\n", ""},
		{"a rule of the spec as the source", testModel, "## Defs\n- draft_keeps | R1\n\n## States\n\n## Left out\n", ""},
		{"no map", testModel, "", "laws/model.md is missing"},
		{"@unsafe in the model", "@unsafe\n" + testModel, testModelMap, "@unsafe"},
		{"a float in the model", testModel + "\ntype Order is Data:\n  O{total: F32}\n", "## Defs\n- draft_keeps | model\n\n## States\n- Order.O | R1\n\n## Left out\n", "F32"},
		{"a def with no map line", testModel + "\ndef extra(s) -> Bool:\n  Nat.is_ge(s.row, 3n)\n", testModelMap, "no line under Defs for the def extra"},
		{"a state with no map line", testModel + "\ntype Status is Data:\n  Pending{}\n", testModelMap, "no line under States for the state Status.Pending"},
		{"a file that is not there", testModel, "## Defs\n- draft_keeps | nofile.go:3\n\n## States\n\n## Left out\n", "model.md: draft_keeps names nofile.go"},
		{"a line past the end of the file", testModel, "## Defs\n- draft_keeps | README.md:9\n\n## States\n\n## Left out\n", "README.md:9, and that file has only 1 lines"},
		{"a rule that the spec does not have", testModel, "## Defs\n- draft_keeps | R99\n\n## States\n\n## Left out\n", "names R99, and SPEC.md has no such rule"},
		{"a state with the model source", testModel + "\ntype Status is Data:\n  Pending{}\n", "## Defs\n- draft_keeps | model\n\n## States\n- Status.Pending | model\n\n## Left out\n", "model.md: Status.Pending has the source model under States"},
		{"a state with a rule as the source", testModel + "\ntype Status is Data:\n  Pending{}\n", "## Defs\n- draft_keeps | model\n\n## States\n- Status.Pending | R1\n\n## Left out\n", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t, "auto")
			e.toExplore()
			e.writeSpec(specText)
			e.writeModel(tc.model, tc.mapText)
			problem := checkModelNow(e)
			if tc.want == "" {
				if problem != "" {
					t.Fatalf("problem = %q, want none", problem)
				}
				return
			}
			if !strings.Contains(problem, tc.want) {
				t.Fatalf("problem = %q, want it to have %q", problem, tc.want)
			}
		})
	}
}

// TestLawsTryThatChangesTheModelGetsTheCheckedModelBack checks that only the model node writes the model: a laws try
// that changed MODEL.bend fails, and the program puts the checked model back.
func TestLawsTryThatChangesTheModelGetsTheCheckedModelBack(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExplore()
	e.writeSpec(specText)
	e.writeModel(testModel, testModelMap)
	if problem := checkModelNow(e); problem != "" {
		t.Fatalf("model check: %q", problem)
	}
	e.writeLaws(oneLawText, "draft-keeps-row")
	modelPath := filepath.Join(e.run.LawsDir(), "MODEL.bend")
	writeTo(t, modelPath, testModel+"\ndef easier(s) -> Bool:\n  True{}\n")
	if problem := checkLawsNow(e); !strings.Contains(problem, "the laws node changed MODEL.bend") {
		t.Fatalf("problem = %q, want the changed model", problem)
	}
	if got := readFile(t, modelPath); got != testModel {
		t.Fatalf("MODEL.bend = %q, want the checked model back", got)
	}
	if problem := checkLawsNow(e); problem != "" {
		t.Fatalf("after the restore: problem = %q, want none", problem)
	}
}

// TestCounterexampleRunsTheModelNodeBeforeTheLawsNode checks the pair rule: after the note of the user on a proof
// case the model node runs again first, with the fix case in its task, and the laws node waits for it.
func TestCounterexampleRunsTheModelNodeBeforeTheLawsNode(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExplore()
	e.writeSpec(specText)
	e.out("explore", "STATUS: done\n")
	e.tick()
	e.writeLaws(oneLawText, "draft-keeps-row")
	e.out("laws", "STATUS: done\n")
	e.tick()
	e.writeProof("draft-keeps-row", "VERDICT: COUNTEREXAMPLE\nMUTATION: n/a\n## Use case\nA draft with two rows.\nSTATUS: done\n")
	e.tick()
	if err := ResumeWithNote(e.run, "change the law for this case"); err != nil {
		t.Fatal(err)
	}
	e.tick()
	if e.node("model").Status != store.NodeRunning || e.node("laws").Status != store.NodeWaiting {
		t.Fatalf("model = %s, laws = %s, want the model running and the laws waiting", e.node("model").Status, e.node("laws").Status)
	}
	if task := e.lastStart("model").Task; !strings.Contains(task, "Law: draft-keeps-row") || !strings.Contains(task, "Use case: A draft with two rows.") {
		t.Fatalf("the model task lacks the fix case:\n%s", task)
	}
	e.modelDone()
	if e.node("laws").Status != store.NodeRunning {
		t.Fatalf("laws status = %s, want running after the model node", e.node("laws").Status)
	}
	if task := e.lastStart("laws").Task; !strings.Contains(task, "Law: draft-keeps-row") {
		t.Fatalf("the laws task lacks the fix case:\n%s", task)
	}
}

// TestOldRoundGetsAModelNodeWhenTheLawsRunAgain checks that a round from before the model node, with a done laws
// node and no model node, gets a model node when the laws are queued again.
func TestOldRoundGetsAModelNodeWhenTheLawsRunAgain(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExplore()
	r := e.latest()
	laws := newNode("laws", store.StepProve, store.KindLaws, []string{"explore"})
	laws.Status = store.NodeDone
	r.Upsert(laws)
	if err := queueModelAndLaws(&e.run, e.d, &r); err != nil {
		t.Fatal(err)
	}
	model := r.Node("model")
	if model == nil || model.Status != store.NodeWaiting {
		t.Fatalf("model node = %+v, want a waiting model node", model)
	}
	if got := r.Node("laws"); got.Status != store.NodeWaiting || !contains(got.Deps, "model") {
		t.Fatalf("laws status = %s, deps = %v, want waiting with the dep model", got.Status, got.Deps)
	}
}

// TestChangedRulesOfTheRound checks that the model task names the rules that are new or have another text than at
// the start of the explore node, and names none when the round has no earlier rule.
func TestChangedRulesOfTheRound(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExplore()
	n := e.latest().N
	if got, err := changedRules(e.run, n); err != nil || got != nil {
		t.Fatalf("with no earlier rule: changed rules = %v, %v, want none", got, err)
	}
	writeTo(t, specBeforePath(e.run, n), "# Test run\n## Rules\nR1: the draft keeps its row.\nR2: the name shows.\n")
	e.writeSpec("# Test run\n## Rules\nR1: the draft keeps its row.\nR2: the name shows in the header.\nR3: a cancelled order stays cancelled.\n")
	got, err := changedRules(e.run, n)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, ",") != "R2,R3" {
		t.Fatalf("changed rules = %v, want R2 (another text) and R3 (new)", got)
	}
	task, err := buildModel(e.run, e.latest(), newNode("model", store.StepProve, store.KindModel, nil))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(task, "## Rules that are new or changed in this round\nR2, R3\n") {
		t.Fatalf("the model task does not list the changed rules:\n%s", task)
	}
}
