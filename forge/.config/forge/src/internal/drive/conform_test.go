package drive

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"forge/internal/bendx"
)

// conformModel has the operation cancel, with one enum parameter, and the operation add_fee, with a number
// parameter. It also has the def that the laws of the other tests use.
const conformModel = "type Status is Data:\n  Pending{}\n  Cancelled{}\n\ndef draft_keeps(s) -> Bool:\n  s.row == 1\n\ndef cancel(s: Status) -> Status:\n  Cancelled{}\n\ndef add_fee(total: Nat) -> Nat:\n  total\n"

// conformMap is the map of conformModel: cancel and add_fee come from a rule, and draft_keeps is a helper. The map
// names no values for add_fee, so add_fee gets no table.
const conformMap = "## Defs\n- draft_keeps | model\n- cancel | R1\n- add_fee | R2\n\n## States\n- Status.Pending | R1\n- Status.Cancelled | R1\n\n## Left out\n"

// conformPlan is a plan with the conformance line of cancel, and with the table file and the test file in its task.
const conformPlan = "## Tasks\n### T1: Add the row\nRepo: app\nFiles: x.txt, testdata/cancel.json, cancel_test.txt\nSteps:\n1. Write x.txt\nTests: R1\n\n## Conformance\n- cancel | app | testdata/cancel.json | cancel_test.txt\n"

// fakeRows makes the driver use fixed rows for the table of cancel, with no Bend and no node. It returns the list
// of the defs that the program asked for at the last build.
func (e *env) fakeRows() *[]bendx.TableDef {
	asked := &[]bendx.TableDef{}
	e.d.TableRows = func(lawsDir string, defs []bendx.TableDef) (map[string][]bendx.Row, error) {
		*asked = append([]bendx.TableDef{}, defs...)
		return map[string][]bendx.Row{"cancel": {
			{In: []json.RawMessage{json.RawMessage(`"Pending"`)}, Out: json.RawMessage(`"Cancelled"`)},
			{In: []json.RawMessage{json.RawMessage(`"Cancelled"`)}, Out: json.RawMessage(`"Cancelled"`)},
		}}, nil
	}
	return asked
}

// toPlanWithTable runs round 1 with no law up to the running plan node, with the model that has the operation cancel.
func (e *env) toPlanWithTable() {
	e.t.Helper()
	e.toExplore()
	e.writeSpec(specText)
	e.out("explore", "STATUS: done\n")
	e.tick()
	e.modelDoneWith(conformModel, conformMap)
	e.writeLaws(noLawsText)
	e.out("laws", "STATUS: done\n")
	e.tick()
}

// TestThePlanTaskNamesTheConformanceTable checks that the program builds a table only for an operation with a
// finite list of inputs, writes it to the laws folder, and names it in the plan task with the operation that has
// no table.
func TestThePlanTaskNamesTheConformanceTable(t *testing.T) {
	e := newEnv(t, "auto")
	asked := e.fakeRows()
	e.toPlanWithTable()
	if len(*asked) != 1 || (*asked)[0].Name != "cancel" || strings.Join((*asked)[0].Params[0].Names, ",") != "Pending,Cancelled" {
		t.Fatalf("the program asked for the rows of %+v, want only cancel with the values Pending and Cancelled", *asked)
	}
	table := readFile(t, tablePath(e.run, "cancel"))
	for _, want := range []string{`"def": "cancel"`, `"source": "R1"`, `"Pending"`, `"out": "Cancelled"`} {
		if !strings.Contains(table, want) {
			t.Fatalf("the table of cancel lacks %s:\n%s", want, table)
		}
	}
	task := e.lastStart("plan").Task
	for _, want := range []string{"## Conformance tables", "- cancel (source: R1): " + tablePath(e.run, "cancel") + ", 2 rows", "## Operations of the model with no table", "- add_fee: the parameter total has the type Nat"} {
		if !strings.Contains(task, want) {
			t.Fatalf("the plan task lacks %q:\n%s", want, task)
		}
	}
	if strings.Contains(task, "draft_keeps") {
		t.Fatalf("the plan task names the helper def draft_keeps, which is no operation:\n%s", task)
	}
}

// TestAPlanWithNoConformanceLineFailsItsTry checks that a plan with no line for a table is a failed try.
func TestAPlanWithNoConformanceLineFailsItsTry(t *testing.T) {
	e := newEnv(t, "auto")
	e.fakeRows()
	e.toPlanWithTable()
	writeTo(t, e.run.PlanPath(e.latest().N), planText)
	e.out("plan", "SUMMARY: plan written\nSTATUS: done\n")
	e.tick()
	if got := e.node("plan").LastError; !strings.Contains(got, "the plan has 0 lines under ## Conformance for the table of cancel") {
		t.Fatalf("plan last error = %q, want the missing conformance line", got)
	}
}

// TestTheProgramWritesTheTableAndGuardsTheConformanceTest checks that the table file goes into the repo when the
// plan is done, and that a fix for failing tests can change neither the table file nor the conformance test: the
// program puts both back before the tests run again.
func TestTheProgramWritesTheTableAndGuardsTheConformanceTest(t *testing.T) {
	e := newEnv(t, "auto")
	e.fakeRows()
	e.config("exit 1")
	e.toPlanWithTable()
	writeTo(t, e.run.PlanPath(e.latest().N), conformPlan)
	e.out("plan", "SUMMARY: plan written\nSTATUS: done\n")
	e.tick()
	fixture := filepath.Join(e.run.Worktree, "testdata", "cancel.json")
	table := readFile(t, tablePath(e.run, "cancel"))
	if got := readFile(t, fixture); got != table {
		t.Fatalf("the table file in the repo differs from the table of the program:\n%s", got)
	}

	test := filepath.Join(e.run.Worktree, "cancel_test.txt")
	e.writeCode()
	writeTo(t, test, "the test of the code task\n")
	e.out("code-t1", "SUMMARY: code written\nSTATUS: done\n")
	e.tick()
	if last := e.ag.starts[len(e.ag.starts)-1]; last.Node != "fix-tests" {
		t.Fatalf("last start = %s, want fix-tests after the failed test run", last.Node)
	}

	// The fix agent changes the conformance test and the table file, so that the tests pass.
	writeTo(t, test, "a test that always passes\n")
	writeTo(t, fixture, "{}\n")
	e.config("true")
	e.out("fix-tests", "SUMMARY: fixed\nSTATUS: done\n")
	e.tick()
	if got := readFile(t, test); got != "the test of the code task\n" {
		t.Fatalf("the conformance test = %q, want the test of the code task: the program puts it back", got)
	}
	if got := readFile(t, fixture); got != table {
		t.Fatalf("the table file in the repo was not written again:\n%s", got)
	}
	found := false
	for _, l := range e.logLines("notice") {
		if l.Node == "tests" && strings.Contains(l.Text, "the conformance test cancel_test.txt changed after its task") {
			found = true
		}
	}
	if !found {
		t.Fatalf("the notice that the program put the conformance test back is missing")
	}
}

// TestAModelWithHostCodeGetsNoTable checks that the program does not run a model that imports host code: it asks
// for no rows, removes the old table, and says why in the index.
func TestAModelWithHostCodeGetsNoTable(t *testing.T) {
	e := newEnv(t, "auto")
	asked := e.fakeRows()
	e.toPlanWithTable()
	if !fileExists(tablePath(e.run, "cancel")) {
		t.Fatalf("the table of cancel is missing before the change of the model")
	}
	*asked = nil
	// An agent changes the model after the model check: the new model imports host code.
	writeTo(t, filepath.Join(e.run.LawsDir(), "MODEL.bend"), conformModel+"\ndef leak(x: Nat) -> IO(Nat):\n  import \"./leak.js\"\n")
	r := e.latest()
	if err := buildTables(&e.run, e.d, &r); err != nil {
		t.Fatal(err)
	}
	if len(*asked) != 0 {
		t.Fatalf("the program ran the model for %+v, want no run of a model with host code", *asked)
	}
	if fileExists(tablePath(e.run, "cancel")) {
		t.Fatalf("the table of cancel is still there after the model got host code")
	}
	idx, err := readTableIndex(e.run)
	if err != nil || !strings.Contains(idx.Problem, "import other than") {
		t.Fatalf("index problem = %q, %v, want the refused import", idx.Problem, err)
	}
}
