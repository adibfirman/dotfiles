package drive

import (
	"encoding/json"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"forge/internal/store"
	"forge/internal/tasks"
)

// conformRepairID is the id of the fix node that repairs the code of a conformance test.
const conformRepairID = "fix-conformance"

// conformWrong starts a "Cannot fix:" line of the fix node for failing tests that names a conformance test whose
// own code is wrong. roles/code.md defines the line: the prefix, the path of the test file, and the cause.
const conformWrong = "Cannot fix: the conformance test is wrong:"

// isTestsLoopFix reports whether a fix node belongs to the loop of the tests and the checks: the fix for failing tests,
// the fix for failing checks, and the repair of a conformance test. The review loop record does not cover these nodes.
func isTestsLoopFix(id string) bool {
	return id == "fix-tests" || id == "fix-checks" || id == conformRepairID
}

// wrongConformTests reads the "Cannot fix:" lines of a fix for failing tests as repairs of conformance tests. It
// returns one repair for each line. The bool is false when a line is another kind of line, or names a file that is
// no conformance file of a failing repo: then the round needs the user, as before.
func wrongConformTests(run store.Run, n int, lines []string) ([]tasks.ConformRepair, bool, error) {
	tests, err := conformTests(run, n)
	if err != nil {
		return nil, false, err
	}
	failing, err := failingRepos(run, n)
	if err != nil {
		return nil, false, err
	}
	var out []tasks.ConformRepair
	for _, line := range lines {
		rest, ok := strings.CutPrefix(line, conformWrong)
		if !ok {
			return nil, false, nil
		}
		// The line is trimmed, so a line with a file and no cause has no ": " and is refused here.
		file, cause, ok := strings.Cut(strings.TrimSpace(rest), ": ")
		if !ok {
			return nil, false, nil
		}
		file = path.Clean(strings.Trim(strings.TrimSpace(file), "`"))
		found := false
		for _, cl := range tests {
			// An agent can name the file from the root of its disk or of the workspace, so the end of the path counts.
			test := path.Clean(cl.Test)
			if (file == test || strings.HasSuffix(file, "/"+test)) && slices.Contains(failing, cl.Repo) {
				out = append(out, tasks.ConformRepair{Repo: cl.Repo, Test: test, Cause: strings.TrimSpace(cause)})
				found = true
			}
		}
		if !found {
			return nil, false, nil
		}
	}
	return out, len(out) > 0, nil
}

// repairConformTests handles the output of the fix node for failing tests. When each "Cannot fix:" line names a
// wrong conformance test of a failing repo, and the round has a repair left, it puts the fix-conformance node in
// the queue, makes the tests wait for it, and returns true. In every other case it returns false, and the caller
// stops the round for the decisions of the user, as before.
func repairConformTests(run *store.Run, d *Deps, r *store.Round, text string) (bool, error) {
	lines := cannotFixLines(text)
	if len(lines) == 0 {
		return false, nil
	}
	wrong, ok, err := wrongConformTests(*run, r.N, lines)
	if err != nil || !ok {
		return false, err
	}
	limit := d.loops().Conformance.Repairs
	if node := r.Node(conformRepairID); node != nil && node.Repairs >= limit {
		return false, logLine(run, d, r.N, "fix-tests", "notice", fmt.Sprintf("the round repaired a conformance test %d times, which is the limit conformance.repairs: the user decides now", node.Repairs))
	}
	// The fix for failing tests may not change a conformance test. A change that it made is put back now, so the
	// repair starts from the copy of the program, and no such change gets into the copy that is kept after the repair.
	if err := putConformTests(run, d, r, true); err != nil {
		return false, err
	}
	// No agent works in the repos now: the tests failed, and the fix for failing tests is done. So this is the state
	// that the repair must leave as it is.
	repoPrint, err := roundFingerprint(*run)
	if err != nil {
		return false, err
	}
	if err := addFix(run, d, r, conformRepairID, "tests", ""); err != nil {
		return false, err
	}
	if err := recordConformRepairs(*run, r.N, wrong); err != nil {
		return false, err
	}
	node := r.Node(conformRepairID)
	node.Repairs++
	node.RepoPrint = repoPrint
	if t := r.Node("tests"); t != nil {
		addDep(t, conformRepairID)
		t.Status = store.NodeWaiting
	}
	return true, nil
}

// checkConformRepair is the check of a done fix-conformance node. The node may change only conformance files, which
// git ignores. So the fingerprint of the repo files must be the one from the time the program asked for the repair.
func checkConformRepair(run store.Run, node store.Node) (string, error) {
	if node.RepoPrint == "" {
		return "", nil
	}
	now, err := roundFingerprint(run)
	if err != nil {
		return "", err
	}
	if now != node.RepoPrint {
		return "the repair changed a file of the repo. A repair of a conformance test changes only files with forgeconf in the name. Undo each change of a file of the repo, and repair only the conformance test", nil
	}
	return "", nil
}

// conformRepairs returns the repairs that the fix-conformance node must do: the lines of the newest output of the
// fix node for failing tests.
func conformRepairs(run store.Run, n int) ([]tasks.ConformRepair, error) {
	text, err := readOptional(run.OutPath(n, "fix-tests"))
	if err != nil {
		return nil, err
	}
	repairs, _, err := wrongConformTests(run, n, cannotFixLines(text))
	return repairs, err
}

// conformRepairsPath returns the file of round n that lists each repair of a conformance test that the program
// asked for, in the order of the asks. The report reads it.
func conformRepairsPath(run store.Run, n int) string {
	return filepath.Join(run.RoundDir(n), "conform-repairs.json")
}

// recordConformRepairs adds the repairs of one ask to the list of round n.
func recordConformRepairs(run store.Run, n int, repairs []tasks.ConformRepair) error {
	all, err := readConformRepairs(run, n)
	if err != nil {
		return err
	}
	return writeJSON(conformRepairsPath(run, n), append(all, repairs...))
}

// readConformRepairs reads the list of the repairs of round n. A round with no repair has no file and an empty list.
func readConformRepairs(run store.Run, n int) ([]tasks.ConformRepair, error) {
	text, err := readOptional(conformRepairsPath(run, n))
	if err != nil || strings.TrimSpace(text) == "" {
		return nil, err
	}
	var out []tasks.ConformRepair
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		return nil, fmt.Errorf("read conform-repairs.json of round %d: %w", n, err)
	}
	return out, nil
}

// conformRepairLines returns the lines of the report for the conformance tests whose code the round repaired: one
// line for each ask, with the repo, the test file, and the cause that the fix node for failing tests gave, then one
// line with what the repair node says it changed. A person reads them to see that a test of the program changed
// after its task. A list that cannot be read gives no line: the report is always written.
func conformRepairLines(run store.Run, r store.Round) []string {
	repairs, err := readConformRepairs(run, r.N)
	if err != nil || len(repairs) == 0 {
		return nil
	}
	var out []string
	for _, c := range repairs {
		out = append(out, fmt.Sprintf("%s, %s: %s", c.Repo, c.Test, c.Cause))
	}
	if node := r.Node(conformRepairID); node != nil && node.Summary != "" {
		out = append(out, "The repair node says: "+node.Summary)
	}
	return append(out, "A repair changes only the code of the test. The rows come from the model, and the review read each conformance test in full.")
}
