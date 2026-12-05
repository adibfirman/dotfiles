package cli

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"forge/internal/drive"
	"forge/internal/gitx"
	"forge/internal/hc"
	"forge/internal/store"
)

// Reasons that a worktree stays.
const (
	keepNotMade   = "the run did not make it"
	keepOtherRun  = "another run uses it"
	keepOtherPane = "a pane that is not part of the run is open in it"
	keepDirty     = "has uncommitted changes (use --force to delete it)"
)

// wtDelete is a worktree that forge remove deletes.
type wtDelete struct {
	Path    string `json:"path"`
	Branch  string `json:"branch"`
	Changes int    `json:"changes"`
	// repo is the main checkout that owns the worktree.
	repo string
}

// wtKeep is a worktree that forge remove leaves alone.
type wtKeep struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// removePlan is what forge remove would do. `forge remove --plan` prints it as JSON.
type removePlan struct {
	ID     string     `json:"id"`
	Title  string     `json:"title"`
	Dir    string     `json:"dir"`
	Agents []string   `json:"agents"`
	Delete []wtDelete `json:"delete"`
	Keep   []wtKeep   `json:"keep"`
	Folder string     `json:"folder"`
}

// cmdRemove stops a run, deletes the worktrees that forge made for it, and deletes the run folder.
// Branches stay. It asks on a terminal, and --yes skips the question.
func cmdRemove(e Env, args []string, out io.Writer) error {
	f, err := parseArgs(args, []string{"run"}, []string{"yes", "force", "plan"})
	if err != nil {
		return err
	}
	run, old, err := e.findRun(f.get("run"))
	if err != nil {
		return err
	}
	if old {
		return refusef("an old run is read-only: delete its folder by hand")
	}
	if f.flag("plan") && f.flag("yes") {
		return usagef("--plan changes nothing, so it cannot go with --yes")
	}
	plan, err := e.buildRemovePlan(run)
	if err != nil {
		return err
	}
	if f.flag("plan") {
		return writeJSON(out, plan)
	}
	writeRemovePlan(out, plan)
	force := f.flag("force")
	if !f.flag("yes") {
		if e.IsTerminal == nil || !e.IsTerminal() {
			return refusef("forge remove needs a terminal; pass --yes to remove without a question")
		}
		fmt.Fprint(out, "Remove? [y/N] ")
		line, _ := bufio.NewReader(e.Stdin).ReadString('\n')
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "y", "yes":
			force = true
		default:
			fmt.Fprintf(out, "kept run %s\n", run.ID)
			return exitError{code: 1}
		}
	}
	if !force {
		plan = keepDirtyWorktrees(plan, out)
	}
	return e.executeRemove(run, plan, force, out)
}

// writeRemovePlan prints the plan as text.
func writeRemovePlan(out io.Writer, plan removePlan) {
	fmt.Fprintf(out, "run %s (%s)\n", plan.ID, plan.Title)
	fmt.Fprintf(out, "live agents: %d\n", len(plan.Agents))
	for _, d := range plan.Delete {
		if d.Changes == 0 {
			fmt.Fprintf(out, "delete worktree %s (no uncommitted changes)\n", d.Path)
		} else {
			fmt.Fprintf(out, "delete worktree %s (%d uncommitted changes)\n", d.Path, d.Changes)
		}
	}
	for _, k := range plan.Keep {
		fmt.Fprintf(out, "keep worktree %s: %s\n", k.Path, k.Reason)
	}
	fmt.Fprintf(out, "run folder: %s\n", plan.Folder)
}

// keepDirtyWorktrees moves each worktree with changes from Delete to Keep and prints its path.
func keepDirtyWorktrees(plan removePlan, out io.Writer) removePlan {
	kept := []wtDelete{}
	for _, d := range plan.Delete {
		if d.Changes == 0 {
			kept = append(kept, d)
			continue
		}
		plan.Keep = append(plan.Keep, wtKeep{Path: d.Path, Reason: keepDirty})
		fmt.Fprintf(out, "keep worktree %s: %s\n", d.Path, keepDirty)
	}
	plan.Delete = kept
	return plan
}

// isRunTerminal reports whether a terminal belongs to the run.
func isRunTerminal(t hc.Terminal, run store.Run) bool {
	if t.State != "" && t.State != "live" {
		return false
	}
	return strings.HasPrefix(t.Labels["forge"], run.ID+"/") || t.Labels["forge.spaces"] == run.Dir
}

// insidePath reports whether dir is path or a folder inside it.
func insidePath(dir, path string) bool {
	dir, path = filepath.Clean(dir), filepath.Clean(path)
	return dir == path || strings.HasPrefix(dir, path+string(filepath.Separator))
}

// otherRunWorktrees returns the worktree paths that the other runs of the registry record.
func otherRunWorktrees(run store.Run) (map[string]bool, error) {
	entries, err := store.Entries()
	if err != nil {
		return nil, err
	}
	used := map[string]bool{}
	for _, en := range entries {
		if en.Dir == run.Dir {
			continue
		}
		other, err := store.LoadRun(en.Dir)
		if err != nil {
			continue
		}
		if other.Worktree != "" {
			used[filepath.Clean(other.Worktree)] = true
		}
		for _, r := range other.Repos {
			if r.Worktree != "" {
				used[filepath.Clean(r.Worktree)] = true
			}
		}
	}
	return used, nil
}

// keepReason says why forge leaves the worktree of a repo entry alone, or "" when forge deletes it. used holds the
// worktrees of the other runs, and others the terminals that are not part of the run.
func keepReason(run store.Run, r store.Repo, used map[string]bool, others []hc.Terminal) string {
	wt := r.Worktree
	if wt == "" || filepath.Clean(wt) == filepath.Clean(r.Path) || filepath.Clean(wt) == filepath.Clean(run.Main) ||
		(exists(wt) && !gitx.IsLinkedWorktree(wt)) {
		return keepNotMade
	}
	// The worktree of an added pull request belongs to the run, also when it was there before `forge pr add`.
	if !r.FromPR {
		if run.Mode == "workspace" {
			if filepath.Clean(wt) != filepath.Join(run.Main, "worktrees", run.ID, r.Name) {
				return keepNotMade
			}
		} else if got, ok := gitx.WorktreeOf(r.Path, r.Branch); !ok || filepath.Clean(got) != filepath.Clean(wt) {
			return keepNotMade
		}
	}
	if used[filepath.Clean(wt)] {
		return keepOtherRun
	}
	for _, t := range others {
		if t.Cwd != "" && insidePath(t.Cwd, wt) {
			return keepOtherPane
		}
	}
	return ""
}

// buildRemovePlan decides what forge remove deletes and what it keeps. It changes nothing.
func (e Env) buildRemovePlan(run store.Run) (removePlan, error) {
	plan := removePlan{
		ID: run.ID, Title: run.Title, Dir: run.Dir, Folder: run.Dir,
		Agents: []string{}, Delete: []wtDelete{}, Keep: []wtKeep{},
	}
	terms, err := e.Hc.Terminals()
	if err != nil {
		return plan, fmt.Errorf("list terminals: %w", err)
	}
	var others []hc.Terminal
	for _, t := range terms {
		if isRunTerminal(t, run) {
			plan.Agents = append(plan.Agents, t.Address)
		} else {
			others = append(others, t)
		}
	}
	used, err := otherRunWorktrees(run)
	if err != nil {
		return plan, err
	}
	for _, r := range run.Repos {
		wt := r.Worktree
		if reason := keepReason(run, r, used, others); reason != "" {
			plan.Keep = append(plan.Keep, wtKeep{Path: wt, Reason: reason})
			continue
		}
		d := wtDelete{Path: wt, Branch: r.Branch, repo: r.Path}
		if exists(wt) {
			dirty, err := gitx.Dirty(wt)
			if err != nil {
				return plan, fmt.Errorf("check %s for changes: %w", wt, err)
			}
			d.Changes = len(dirty)
		}
		plan.Delete = append(plan.Delete, d)
	}
	return plan, nil
}

// killRunTerminals kills the live terminals of the run. It looks again once for new ones.
func (e Env) killRunTerminals(run store.Run, agents []string, out io.Writer) {
	killed := map[string]bool{}
	kill := func(addr string) {
		if killed[addr] {
			return
		}
		killed[addr] = true
		if err := e.Hc.Kill(addr); err != nil {
			fmt.Fprintf(out, "kill terminal %s failed: %v\n", addr, err)
		}
	}
	for _, a := range agents {
		kill(a)
	}
	terms, err := e.Hc.Terminals()
	if err != nil {
		fmt.Fprintf(out, "list terminals failed: %v\n", err)
		return
	}
	for _, t := range terms {
		if isRunTerminal(t, run) {
			kill(t.Address)
		}
	}
}

// executeRemove stops the run, kills its terminals, deletes the worktrees, then deletes the run folder.
// force allows deleting a worktree that had changes at the plan.
func (e Env) executeRemove(run store.Run, plan removePlan, force bool, out io.Writer) error {
	if err := e.stopRun(run, out); err != nil {
		return err
	}
	e.killRunTerminals(run, plan.Agents, out)
	// The run folder goes away, so a worktree that stays must not keep a conformance test of the run. A problem
	// here never keeps a run: a run with a broken folder must still be removable.
	if err := drive.RemoveConformTests(run); err != nil {
		fmt.Fprintf(out, "could not delete the conformance tests from the worktrees: %v\n", err)
	}
	var failed []string
	for _, d := range plan.Delete {
		if !exists(d.Path) {
			if err := gitx.PruneWorktrees(d.repo); err != nil {
				failed = append(failed, fmt.Sprintf("%s: %v", d.Path, err))
			}
			continue
		}
		if d.Changes == 0 {
			if dirty, _ := gitx.Dirty(d.Path); len(dirty) > 0 {
				fmt.Fprintf(out, "keep worktree %s: it has new changes\n", d.Path)
				continue
			}
		}
		if err := gitx.RemoveWorktree(d.repo, d.Path, force && d.Changes > 0, e.Herdr); err != nil {
			failed = append(failed, fmt.Sprintf("%s: %v", d.Path, err))
			continue
		}
		fmt.Fprintf(out, "deleted worktree %s\n", d.Path)
	}
	if len(failed) > 0 {
		return fmt.Errorf("could not delete worktree: %s", strings.Join(failed, "; "))
	}
	if run.Mode == "workspace" {
		// A folder that is not empty stays, so the error is ignored.
		_ = os.Remove(filepath.Join(run.Main, "worktrees", run.ID))
	}
	if err := store.Unregister(run.Dir); err != nil {
		return err
	}
	if err := os.RemoveAll(run.Dir); err != nil {
		return fmt.Errorf("delete the run folder: %w", err)
	}
	fmt.Fprintf(out, "removed run %s\n", run.ID)
	return nil
}
