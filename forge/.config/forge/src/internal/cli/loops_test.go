package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"forge/internal/rules"
	"forge/internal/store"
	"forge/internal/view"
)

// TestLoopsPrintsEachLimit checks forge loops: one line for each number, with the default when the forge home has
// no loops file.
func TestLoopsPrintsEachLimit(t *testing.T) {
	e, _ := testEnv(t, newRepo(t), nil)
	code, out, errOut := runCmd(e, "loops")
	want := "explore.factRounds: 2\naudit.rounds: 2\npbt.runs: 20000\npbt.minHits: 100\npbt.repairs: 2\nproof.unverifiedTries: 2\nproof.timeLimitMinutes: 8\nplan.proveReturns: 1\nconformance.repairs: 2\nfix.tries: 2\nreview.proveReturns: 1\ncoordinator.sendBacks: 2\nparallel: 4\n"
	if code != 0 || out != want {
		t.Fatalf("loops: exit %d, stderr %q, stdout:\n%s\nwant:\n%s", code, errOut, out, want)
	}
}

// TestLoopsSetWritesOneNumberOfTheLoopsFile checks forge loops set: it writes the number in the file and keeps the
// others, a bad key or a bad number changes nothing, and an agent is refused.
func TestLoopsSetWritesOneNumberOfTheLoopsFile(t *testing.T) {
	e, _ := testEnv(t, newRepo(t), nil)
	code, out, errOut := runCmd(e, "loops", "set", "proof.timeLimitMinutes", "12")
	if code != 0 || out != "proof.timeLimitMinutes: 12\n" {
		t.Fatalf("loops set: exit %d, %q, %q", code, out, errOut)
	}
	if got, err := rules.ReadLoops(e.Home); err != nil || got.Proof.TimeLimitMinutes != 12 || got.Parallel != 4 {
		t.Fatalf("the file after the set = %+v, %v, want 12 minutes and the other defaults", got, err)
	}
	before, _ := os.ReadFile(filepath.Join(e.Home, "loops.json"))
	for _, c := range []struct {
		want string
		code int
		args []string
	}{
		{`"proof.minutes" is no loop limit`, 1, []string{"proof.minutes", "3"}},
		{"parallel is 0", 1, []string{"parallel", "0"}},
		{`"many" is not a whole number`, 1, []string{"parallel", "many"}},
		{"forge loops set <key> <number>", 2, []string{"parallel"}},
	} {
		code, _, errOut := runCmd(e, append([]string{"loops", "set"}, c.args...)...)
		if code != c.code || !strings.Contains(errOut, c.want) {
			t.Fatalf("loops set %v: exit %d, stderr %q, want exit %d with %q", c.args, code, errOut, c.code, c.want)
		}
	}
	e.Getenv = func(k string) string { return map[string]string{"FORGE_NODE": "code-t1"}[k] }
	if code, _, errOut := runCmd(e, "loops", "set", "parallel", "2"); code != 1 || !strings.Contains(errOut, "this command is for the user, not for an agent") {
		t.Fatalf("loops set by an agent: exit %d, stderr %q, want a refusal", code, errOut)
	}
	if code, _, errOut := runCmd(e, "loops"); code != 0 {
		t.Fatalf("loops by an agent: exit %d, %q, want the list: it changes nothing", code, errOut)
	}
	if after, _ := os.ReadFile(filepath.Join(e.Home, "loops.json")); string(after) != string(before) {
		t.Fatalf("a refused loops set changed the file:\n%s", after)
	}
}

// TestSettingsGivesTheLoopLimitsToTheDialog checks the JSON that the dialog of herdr-app reads: each number by its
// name with the default filled in, the names in order, and the path of the loops file. A loops file with a fault
// stops the command with the fault.
func TestSettingsGivesTheLoopLimitsToTheDialog(t *testing.T) {
	e := modelsEnv(t)
	writeFile(t, filepath.Join(e.Home, "loops.json"), `{"audit":{"rounds":3}}`)
	code, out, errOut := runCmd(e, "settings", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	var v settingsView
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Fatalf("settings is not JSON: %v\n%s", err, out)
	}
	if v.Loops["audit.rounds"] != 3 || v.Loops["parallel"] != 4 || v.Loops["pbt.runs"] != 20000 || len(v.Loops) != 13 {
		t.Fatalf("loops = %v, want 3 audit rounds from the file and the default of the 10 other numbers", v.Loops)
	}
	if strings.Join(v.LoopKeys, ",") != "explore.factRounds,audit.rounds,pbt.runs,pbt.minHits,pbt.repairs,proof.unverifiedTries,proof.timeLimitMinutes,plan.proveReturns,conformance.repairs,fix.tries,review.proveReturns,coordinator.sendBacks,parallel" {
		t.Fatalf("loopKeys = %v, want the 10 names in the order of the file", v.LoopKeys)
	}
	if v.Files.Loops != filepath.Join(e.Home, "loops.json") {
		t.Fatalf("files.loops = %q, want the loops file of the forge home", v.Files.Loops)
	}
	writeFile(t, filepath.Join(e.Home, "loops.json"), `{"audit":{"rounds":0}}`)
	if code, _, errOut := runCmd(e, "settings", "--json"); code != 1 || !strings.Contains(errOut, "audit.rounds is 0") {
		t.Fatalf("settings with a bad loops file: exit %d, stderr %q", code, errOut)
	}
}

// statusLoop runs forge status --json for a run with one audit pass, and returns the audit loop of the status.
func statusLoop(t *testing.T, loopsFile string) view.LoopInfo {
	t.Helper()
	e, _ := testEnv(t, newRepo(t), nil)
	dir := startNoDrive(t, e, "# Loops run\n")
	run := loadRunFile(t, dir)
	audit := store.Node{ID: "audit", Step: store.StepProve, Kind: store.KindAudit, Status: store.NodeDone, Passes: 1}
	round := store.Round{N: 1, Start: store.StepExplore, Step: store.StepProve, Status: store.RoundRunning, Nodes: []store.Node{audit}}
	if err := store.SaveRound(run, round); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(e.Home, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.Home, "loops.json"), []byte(loopsFile), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := runCmd(e, "status", "--run", dir, "--json")
	if code != 0 {
		t.Fatalf("status: exit %d: %s", code, errOut)
	}
	var st view.Status
	if err := json.Unmarshal([]byte(out), &st); err != nil {
		t.Fatalf("status is not JSON: %v\n%s", err, out)
	}
	for _, l := range st.Loops {
		if l.Name == "audit.rounds" {
			return l
		}
	}
	t.Fatalf("the status has no audit.rounds loop: %+v", st.Loops)
	return view.LoopInfo{}
}

// TestStatusJSONHasTheLoopsWithTheirLimits checks that forge status --json has the count of a loop from the round
// and its limit from the loops file of the forge home.
func TestStatusJSONHasTheLoopsWithTheirLimits(t *testing.T) {
	if got := statusLoop(t, `{"audit":{"rounds":5}}`); got.Count != 1 || got.Limit != 5 {
		t.Fatalf("audit loop = %+v, want count 1 and limit 5", got)
	}
}

// TestStatusShowsTheDefaultLimitsWhenTheLoopsFileHasAFault checks that a loops file with a fault does not break
// forge status: the loops get the default limits.
func TestStatusShowsTheDefaultLimitsWhenTheLoopsFileHasAFault(t *testing.T) {
	if got := statusLoop(t, `{`); got.Count != 1 || got.Limit != 2 {
		t.Fatalf("audit loop = %+v, want count 1 and the default limit 2", got)
	}
}
