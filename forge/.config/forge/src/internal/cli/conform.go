package cli

import (
	"fmt"
	"io"
	"os"
	"strings"

	"forge/internal/drive"
	"forge/internal/judge"
)

// conformTailLines is how many lines of a failed test output forge conform prints.
const conformTailLines = 60

// cmdConform runs the conformance tests of a run outside a round, for example after a rebase or a change of code
// by hand. It prints the result of each repo. It ends with a refusal when a repo fails or cannot run, so the exit
// code is 1 then. Only the user runs it: an agent gets a refusal.
func cmdConform(e Env, args []string, out io.Writer) error {
	f, err := parseArgs(args, []string{"run"}, nil)
	if err != nil {
		return err
	}
	run, old, err := e.findRun(f.get("run"))
	if err != nil {
		return err
	}
	if old {
		return refusef("an old run has no conformance test")
	}
	deps := e.deps()
	results, err := drive.Conform(run, &deps)
	if err != nil {
		return refusef("%v", err)
	}
	if len(results) == 0 {
		fmt.Fprintln(out, "the run has no conformance test")
		return nil
	}
	notPassed := 0
	for _, res := range results {
		switch {
		case !res.Ran:
			notPassed++
			fmt.Fprintf(out, "%s: not run: %s\n", res.Repo, res.Reason)
		case res.OK:
			fmt.Fprintf(out, "%s: passed: %d conformance test files, command: %s\n", res.Repo, len(res.Tests), res.Command)
		default:
			notPassed++
			fmt.Fprintf(out, "%s: failed: %d conformance test files, command: %s\n", res.Repo, len(res.Tests), res.Command)
			fmt.Fprintf(out, "full output: %s\n", res.Output)
			if text, err := os.ReadFile(res.Output); err == nil {
				fmt.Fprintln(out, strings.TrimRight(judge.Tail(string(text), conformTailLines), "\n"))
			}
		}
	}
	if notPassed > 0 {
		return refusef("%d of %d repos did not pass the conformance tests", notPassed, len(results))
	}
	return nil
}
