// forge conform: the conformance tests of a run, outside a round.

package drive

import (
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"strings"

	"forge/internal/gitx"
	"forge/internal/judge"
	"forge/internal/store"
)

// conformOutPath returns the output file of the conformance run of one repo, for forge conform.
func conformOutPath(run store.Run, repo string) string {
	return filepath.Join(run.Dir, "conform", "out", repo+".txt")
}

// ConformResult is the result of the conformance tests of one repo, for forge conform.
type ConformResult struct {
	Repo string
	// Tests lists the conformance files of the repo that the run covers: the tests, and the helpers that only
	// they use.
	Tests   []string
	Command string
	Ran     bool
	OK      bool
	// Reason says why the tests did not run.
	Reason string
	// Output is the file with the output of the test run.
	Output string
}

// Conform runs the conformance tests of a run outside a round, for example after a rebase or a change by hand.
// It builds the tables again from the model, puts the tests from the run folder into the worktrees, runs them in
// each repo, and deletes them from the worktrees again. It changes no code, no test, and no law. It holds the
// driver lock, so it is refused while a driver of the run is live.
func Conform(run store.Run, d *Deps) (results []ConformResult, err error) {
	unlock, err := store.Lock(run)
	if err != nil {
		return nil, err
	}
	defer unlock()
	r, ok, err := store.LatestRound(run)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errors.New("the run has no round, so it has no conformance test")
	}
	if r.Status == store.RoundRunning {
		return nil, errors.New("the round is running: wait for its end, or stop it with forge stop")
	}
	planText, err := readOptional(newestPlan(run, r.N))
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(planText) == "" {
		return nil, nil
	}
	// A plan with a problem gives no sure list of conformance tests. A plan from before the tests left the repos
	// is such a plan: its conformance lines have a table path. "No test" would be a wrong answer then.
	plan, problems := judge.ParsePlan(planText)
	if len(problems) > 0 {
		return nil, fmt.Errorf("the newest plan of the run has problems, so its conformance tests cannot run: %s", strings.Join(problems, "; "))
	}
	// The tests leave the worktrees again, also when a step below fails.
	defer func() {
		if dropErr := dropConformTests(&run, d, &r); dropErr != nil && err == nil {
			err = dropErr
		}
	}()
	if err := prepareConformance(&run, d, &r); err != nil {
		return nil, err
	}
	// With no table, no conformance line can be used, and the run would seem to have no test.
	idx, err := readTableIndex(run)
	if err != nil {
		return nil, err
	}
	if idx.Problem != "" {
		return nil, fmt.Errorf("the tables could not be built, so no conformance test can run: %s", idx.Problem)
	}
	tests, err := conformTests(run, r.N)
	if err != nil {
		return nil, err
	}
	for _, rp := range run.Repos {
		var named, onDisk []string
		for _, cl := range tests {
			if cl.Repo != rp.Name {
				continue
			}
			named = append(named, path.Clean(cl.Test))
			if exists(repoFile(run, cl.Repo, cl.Test)) {
				onDisk = append(onDisk, path.Clean(cl.Test))
			}
		}
		if len(named) == 0 {
			continue
		}
		res := ConformResult{Repo: rp.Name, Tests: named, Output: conformOutPath(run, rp.Name)}
		if len(onDisk) != len(named) {
			res.Reason = "the run folder has no copy of " + strings.Join(without(named, onDisk), ", ")
		} else if res.Command = gitx.ConfigTestCommand(run.Main, rp.Folder()); res.Command == "" {
			res.Command, res.Reason = testCommandFor(run, d, r.N, rp, strings.TrimSpace(plan.TestCommands[rp.Name]), onDisk)
		}
		if res.Command != "" {
			res.OK, err = gitx.RunTests(rp.Worktree, res.Command, d.AgentPath, res.Output, d.timeout(), "FORGE_RUN="+run.Dir)
			if err != nil {
				return results, err
			}
			res.Ran = true
		}
		results = append(results, res)
		if err := logLine(&run, d, r.N, "", "notice", "forge conform: "+rp.Name+": "+conformResultText(res)); err != nil {
			return results, err
		}
	}
	return results, nil
}

// conformResultText returns the result of one repo of forge conform in a few words.
func conformResultText(res ConformResult) string {
	switch {
	case !res.Ran:
		return "not run: " + res.Reason
	case res.OK:
		return "passed"
	}
	return "failed"
}

// without returns the entries of all that are not in some.
func without(all, some []string) []string {
	var out []string
	for _, a := range all {
		if !contains(some, a) {
			out = append(out, a)
		}
	}
	return out
}
