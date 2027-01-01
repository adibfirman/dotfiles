// Package drive moves a forge run through its steps. It is the only writer of round.json.
// The rules of SPEC.md about order, tries, the coordinator, the fix paths, and follow-ups live here.
// A tick always leaves a next action: a node to start, a node to watch, or a stop for the user.
package drive

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"forge/internal/agent"
	"forge/internal/bendx"
	"forge/internal/coord"
	"forge/internal/gitx"
	"forge/internal/hc"
	"forge/internal/judge"
	"forge/internal/rules"
	"forge/internal/store"
	"forge/internal/vault"
)

const (
	// defaultTestTimeout bounds one test run when Deps.TestTimeout is zero.
	defaultTestTimeout = 30 * time.Minute
	// idleSleep is the pause after a tick that changed nothing.
	idleSleep = 3 * time.Second
	// errorSleep is the pause after a tick that failed.
	errorSleep = 5 * time.Second
	// sameErrorLimit stops the round when one tick error comes this many times in a row.
	sameErrorLimit = 20
	// nudgeWait is how long an idle agent has to write its output after the reminder.
	nudgeWait = 2 * time.Minute
	// tailLines is how many lines of the output the coordinator reads.
	tailLines = 60
)

// Agents is the part of the agent package that the driver uses. Tests replace it with a fake.
type Agents interface {
	// Start runs one try of a node in a terminal.
	Start(sp agent.Spec) (agent.Started, error)
	// State returns the state of an agent terminal.
	State(terminal string) hc.State
	// Nudge sends the reminder to an idle agent.
	Nudge(terminal, outPath string, proof bool) error
	// Close saves the screen of a terminal and ends it.
	Close(run store.Run, round int, node string, try int, terminal string) error
	// Archive moves the output of an earlier try out of the way.
	Archive(run store.Run, round int, node string, try int) error
}

// Coordinator asks the coordinator for a decision. coord.Coordinator satisfies it.
type Coordinator interface {
	// Decide answers what to do after a failed try.
	Decide(ctx context.Context, in coord.FailureInput) coord.Decision
	// AskStop answers a stop that a result causes: retry with a hint, or stop.
	AskStop(ctx context.Context, in coord.StopInput) coord.StopDecision
	// Command answers the setup or the test command of one repo.
	Command(ctx context.Context, in coord.CommandInput) coord.CommandAnswer
}

// Deps holds everything that the driver gets from outside. Defaults builds the real values.
type Deps struct {
	// Agent starts and watches the agents.
	Agent Agents
	// Bend checks the laws and the proofs.
	Bend bendx.Checker
	// Coord decides after a failed try, answers a stop that a result causes, and names the commands of a repo.
	Coord Coordinator
	// Now returns the current time. Tests use a fake clock.
	Now func() time.Time
	// Sleep waits for the given time. Tests use a fake.
	Sleep func(time.Duration)
	// Home is the forge home folder.
	Home string
	// AgentPath is the PATH that tests and agents get.
	AgentPath string
	// PmOnPath is true when pm is on the agent PATH.
	PmOnPath bool
	// TestTimeout bounds one test run.
	TestTimeout time.Duration
	// MaxParallel bounds the parallel agent nodes (proofs, fact searches, code tasks) that run at once. Zero takes
	// the number of the loops file. Tests set it.
	MaxParallel int
	// Fetch makes the driver run git fetch when it adds a repo worktree.
	Fetch bool
	// Gh runs gh in a folder for the publish node. Nil runs the real binary.
	Gh func(dir string, args ...string) (string, error)
	// Live receives the live log of the driver: a header, then one line per event of the log file.
	// Nil prints nothing.
	Live io.Writer
	// TableRows builds the rows of the conformance tables. Nil compiles the model with Bend and runs it with node.
	TableRows func(lawsDir string, defs []bendx.TableDef) (map[string][]bendx.Row, error)
	// Vault writes the vault note of a run and lists the folders of the vault, on another hc machine. Nil turns
	// the vault off.
	Vault vault.Remote

	// checked is the round that checkVault passed last, and lessons is what it read then.
	checked int
	lessons string
	// idle holds when the current idle wait of each agent started. The key is the node try.
	// A wait starts at the reminder, or at the first idle state after the agent worked again.
	idle map[string]time.Time
	// lastLoops holds the limits of the last good read of the loops file.
	lastLoops *rules.LoopsFile
}

// TickResult says what one tick did.
type TickResult struct {
	// Changed is true when the tick changed a round, a node, or a file.
	Changed bool
	// Idle is true when nothing changed and at least one agent still works.
	Idle bool
	// Finished is true when the driver can exit: the round stopped, or no round runs and no follow-up waits.
	Finished bool
}

// liveAgents is the real Agents: the agent package, plus its archive function.
type liveAgents struct{ agent.Starter }

// Archive moves the output of an earlier try to its try name.
func (liveAgents) Archive(run store.Run, round int, node string, try int) error {
	return agent.ArchiveOutput(run, round, node, try)
}

// Defaults returns the Deps that run in production: the hc terminals, the claude coordinator, and the real clock.
// The coordinator model and effort come from the models file of the home, read when the driver starts. When that
// file cannot be read, claude picks its own model: the coordinator must still answer.
func Defaults(home string) Deps {
	starter := agent.New(hc.New(nil))
	starter.Home = home
	agentPath := rules.AgentPath(rules.LoginShellPath)
	_, profile, _ := rules.AgentFor(home, "coordinator")
	return Deps{
		Agent: liveAgents{starter},
		Bend:  bendx.Checker{NodePath: agentPath},
		Coord: coord.Coordinator{
			HC:       hc.New(nil),
			Home:     home,
			Profile:  profile,
			Model:    coordinatorChoice(home).Model,
			Effort:   coordinatorChoice(home).Effort,
			RoleFile: filepath.Join(home, "roles", "coordinator.md"),
			Path:     agentPath,
		},
		Now:         time.Now,
		Sleep:       time.Sleep,
		Home:        home,
		AgentPath:   agentPath,
		PmOnPath:    rules.OnPath("pm", agentPath),
		TestTimeout: defaultTestTimeout,
		Fetch:       true,
		Vault:       hc.NewRemote(nil),
	}
}

// coordinatorChoice reads the model and the effort of the coordinator from the models file of the home. It
// returns an empty choice when the file cannot be read.
func coordinatorChoice(home string) rules.ModelChoice {
	choice, err := rules.ModelFor(home, "coordinator")
	if err != nil {
		return rules.ModelChoice{}
	}
	return choice
}

// now returns the current time from Deps.Now, or the real clock when Now is nil.
func (d *Deps) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

// stamp returns the current time in RFC 3339, the time format of every file.
func (d *Deps) stamp() string {
	return d.now().Format(time.RFC3339)
}

// sleep waits with Deps.Sleep, or with the real clock when Sleep is nil.
func (d *Deps) sleep(t time.Duration) {
	if d.Sleep != nil {
		d.Sleep(t)
		return
	}
	time.Sleep(t)
}

// parallel returns the limit of the parallel agent nodes: Deps.MaxParallel, or the number of the loops file for zero.
func (d *Deps) parallel() int {
	if d.MaxParallel > 0 {
		return d.MaxParallel
	}
	return d.loops().Parallel
}

// loops returns the limits of the loops file of the forge home. The driver reads the file at each use, so a change
// holds for a running round. A file that cannot be read keeps the limits of the last good read, and the default
// limits before the first good read: a running round must not stop for a fault in the file.
func (d *Deps) loops() rules.LoopsFile {
	file, err := rules.ReadLoops(d.Home)
	if err != nil {
		if d.lastLoops != nil {
			return *d.lastLoops
		}
		return rules.DefaultLoops()
	}
	d.lastLoops = &file
	return file
}

// timeout returns the test limit, with the default for zero.
func (d *Deps) timeout() time.Duration {
	if d.TestTimeout > 0 {
		return d.TestTimeout
	}
	return defaultTestTimeout
}

// Tick does one round of work. It finds the round, checks the running nodes, adds the next nodes,
// starts the waiting nodes, and saves round.json when something changed.
func Tick(run store.Run, d *Deps) (TickResult, error) {
	latest, ok, err := store.LatestRound(run)
	if err != nil {
		return TickResult{}, fmt.Errorf("load the latest round: %w", err)
	}
	if !ok {
		pending, err := store.PendingFollowups(run)
		if err != nil {
			return TickResult{}, fmt.Errorf("list pending follow-ups: %w", err)
		}
		until := run.Until
		if until == "" {
			until = store.StepExecute
		}
		// A follow-up that waits before round 1 starts round 1, at explore. The request stays the context.
		if len(pending) > 0 {
			first := pending[0]
			u := first.Until
			if u == "" {
				u = until
			}
			if err := openRound(&run, d, 1, store.StepExplore, u, &first, "the run had no round, so the follow-up starts it"); err != nil {
				return TickResult{}, err
			}
			return TickResult{Changed: true}, nil
		}
		if run.Explore == "skip" && exists(run.SpecPath()) {
			if until == store.StepExplore {
				if err := openRound(&run, d, 1, store.StepExplore, until, nil, "SPEC.md was supplied directly"); err != nil {
					return TickResult{}, err
				}
				return TickResult{Changed: true}, nil
			}
			if err := openRound(&run, d, 1, store.StepProve, until, nil, "SPEC.md was supplied directly, skipping explore"); err != nil {
				return TickResult{}, err
			}
			return TickResult{Changed: true}, nil
		}
		if err := openRound(&run, d, 1, store.StepExplore, until, nil, "the request starts round 1"); err != nil {
			return TickResult{}, err
		}
		return TickResult{Changed: true}, nil
	}
	switch latest.Status {
	case store.RoundStopped:
		return stoppedTick(&run, d, &latest)
	case store.RoundDone:
		return openNextRound(&run, d, latest.N+1)
	}
	// A driver that starts while agents still work does not stop them.
	if len(runningIDs(latest)) == 0 {
		if why := checkVault(run, d, latest.N); why != "" {
			if err := stopRound(&run, d, &latest, why); err != nil {
				return TickResult{}, err
			}
			return TickResult{Changed: true, Finished: true}, nil
		}
	}
	return tickRound(&run, d, &latest)
}

// stoppedTick handles a tick when the newest round is stopped. With no pending follow-up the driver ends,
// and a resume continues the round. With a pending follow-up, the round is closed and the follow-up starts the next round at explore.
func stoppedTick(run *store.Run, d *Deps, r *store.Round) (TickResult, error) {
	pending, err := store.PendingFollowups(*run)
	if err != nil {
		return TickResult{}, fmt.Errorf("list pending follow-ups: %w", err)
	}
	if len(pending) == 0 {
		return TickResult{Finished: true}, nil
	}
	if !r.Closed {
		if err := closeRound(run, d, r); err != nil {
			return TickResult{}, err
		}
	}
	if err := openClosedFollowup(run, d, r.N+1, pending[0], *r); err != nil {
		return TickResult{}, err
	}
	return TickResult{Changed: true}, nil
}

// closeRound marks a stopped round as closed by a follow-up. It closes any terminal that a node still records,
// and adds the prefix to the stop reason. The other nodes keep their state.
func closeRound(run *store.Run, d *Deps, r *store.Round) error {
	for i := range r.Nodes {
		n := &r.Nodes[i]
		if n.Terminal == "" {
			continue
		}
		if err := d.Agent.Close(*run, r.N, n.ID, n.Tries+1, n.Terminal); err != nil {
			return fmt.Errorf("close %s when the round closes: %w", n.ID, err)
		}
		n.Terminal = ""
	}
	r.Closed = true
	if r.StopReason == "" {
		r.StopReason = "closed by a follow-up"
	} else {
		r.StopReason = "closed by a follow-up: " + r.StopReason
	}
	if err := logLine(run, d, r.N, "", "stop", fmt.Sprintf("round %d is closed: a follow-up starts round %d", r.N, r.N+1)); err != nil {
		return err
	}
	return store.SaveRound(*run, *r)
}

// openNextRound opens round n for the oldest pending follow-up. With none pending, the run is finished.
func openNextRound(run *store.Run, d *Deps, n int) (TickResult, error) {
	pending, err := store.PendingFollowups(*run)
	if err != nil {
		return TickResult{}, fmt.Errorf("list pending follow-ups: %w", err)
	}
	if len(pending) == 0 {
		return TickResult{Finished: true}, nil
	}
	if err := openFollowup(run, d, n, pending[0]); err != nil {
		return TickResult{}, err
	}
	return TickResult{Changed: true}, nil
}

// tickRound does the work of one tick on a running round.
func tickRound(run *store.Run, d *Deps, r *store.Round) (TickResult, error) {
	changed := false
	for _, id := range runningIDs(*r) {
		if r.Status != store.RoundRunning {
			break
		}
		// A node that an earlier check of this tick stopped is no longer running. Its output is not judged.
		if r.Node(id).Status != store.NodeRunning {
			continue
		}
		c, err := cutOverTimeProof(run, d, r, id)
		if err != nil {
			return TickResult{}, err
		}
		if !c {
			c, err = checkNode(run, d, r, id)
			if err != nil {
				return TickResult{}, err
			}
		}
		if c {
			changed = true
			if err := persist(run, r); err != nil {
				return TickResult{}, err
			}
		}
	}
	if r.Status == store.RoundStopped {
		return TickResult{Changed: changed, Finished: true}, nil
	}
	advanced, err := advance(run, d, r)
	if err != nil {
		return TickResult{}, err
	}
	// The wait for the approval of the laws stops the round inside advance. No node starts after that.
	if r.Status == store.RoundStopped {
		return TickResult{Changed: true, Finished: true}, nil
	}
	started, err := startWaiting(run, d, r)
	if err != nil {
		return TickResult{}, err
	}
	stepped, err := updateStep(run, d, r)
	if err != nil {
		return TickResult{}, err
	}
	changed = changed || advanced || started || stepped
	if changed {
		if err := persist(run, r); err != nil {
			return TickResult{}, err
		}
	}
	if r.Status == store.RoundStopped {
		return TickResult{Changed: changed, Finished: true}, nil
	}
	return TickResult{Changed: changed, Idle: !changed && hasRunning(*r)}, nil
}

// Loop runs ticks until the driver can exit. It holds the driver lock, reloads run.json each tick,
// sleeps when a tick changed nothing, and stops the round when one error repeats too often.
// It prints the live log header before the first tick, and the end line when it ends.
func Loop(run store.Run, d *Deps) (err error) {
	// A loops file with a fault stops the driver before the first tick, so the user sees the fault at once.
	if _, err := rules.ReadLoops(d.Home); err != nil {
		return err
	}
	unlock, err := store.Lock(run)
	if err != nil {
		return err
	}
	defer unlock()
	printHeader(run, d)
	defer func() {
		if err != nil {
			d.writeEnd("error: " + err.Error())
			return
		}
		d.writeEnd(endReason(run))
	}()
	lastErr, count := "", 0
	for {
		cur, err := store.LoadRun(run.Dir)
		if err != nil {
			return err
		}
		res, err := Tick(cur, d)
		if err != nil {
			msg := err.Error()
			if msg == lastErr {
				count++
			} else {
				lastErr, count = msg, 1
			}
			logTickError(cur, d, msg)
			if count >= sameErrorLimit {
				return Stop(cur, d, fmt.Sprintf("the same error came %d times in a row: %s", count, msg))
			}
			d.sleep(errorSleep)
			continue
		}
		lastErr, count = "", 0
		if res.Finished {
			return nil
		}
		if !res.Changed {
			d.sleep(idleSleep)
		}
	}
}

// logTickError writes a tick error to the log of the latest round. A failed log write is ignored,
// because the loop must go on.
func logTickError(run store.Run, d *Deps, msg string) {
	r, ok, err := store.LatestRound(run)
	if err != nil || !ok {
		return
	}
	_ = logLine(&run, d, r.N, "", "notice", "tick error: "+msg)
}

// Resume continues a stopped round or opens the next round of a partial done round.
// It does not start a driver.
func Resume(run store.Run) error {
	_, err := ResumeUntil(run, "")
	return err
}

// ResumeUntil continues a stopped round, or when the latest round finished early at a target step (r.Until < execute),
// opens the next round starting at the step that follows r.Until. It returns true when a new round was opened.
// It does not start a driver.
func ResumeUntil(run store.Run, until store.Step) (bool, error) {
	r, ok, err := store.LatestRound(run)
	if err != nil {
		return false, err
	}
	if !ok {
		return false, fmt.Errorf("the run has no stopped round to resume")
	}
	if r.Status == store.RoundDone {
		if r.Until == "" || r.Until == store.StepExecute {
			return false, fmt.Errorf("the run has no stopped round to resume")
		}
		nextStart, hasNext := store.NextStep(r.Until)
		if !hasNext {
			return false, fmt.Errorf("the run already finished step %s", r.Until)
		}
		target := until
		if target == "" {
			target = store.StepExecute
		}
		if store.StepRank(target) < store.StepRank(nextStart) {
			return false, fmt.Errorf("--until %s is earlier than the next step %s", target, nextStart)
		}
		switch nextStart {
		case store.StepProve:
			if !exists(run.SpecPath()) {
				return false, fmt.Errorf("cannot continue to prove: SPEC.md is missing")
			}
		case store.StepPlan:
			why, err := planStartProblem(run, nil)
			if err != nil {
				return false, err
			}
			if why != "" {
				return false, fmt.Errorf("cannot continue to plan: %s", why)
			}
		case store.StepExecute:
			if newestPlan(run, r.N) == "" {
				return false, fmt.Errorf("cannot continue to execute: no plan file exists")
			}
		}
		var d Deps
		reason := fmt.Sprintf("continuing after round %d finished at %s", r.N, r.Until)
		if err := openRound(&run, &d, r.N+1, nextStart, target, nil, reason); err != nil {
			return false, err
		}
		return true, nil
	}
	if r.Status != store.RoundStopped {
		return false, fmt.Errorf("the run has no stopped round to resume")
	}
	if r.Closed {
		return false, fmt.Errorf("a closed round cannot resume: send a follow-up")
	}
	if WaitsForAnswers(r) {
		return false, fmt.Errorf("the round waits for answers: write them to %s, then run forge answer", run.AnswersPath())
	}
	if WaitsForRisks(r) {
		return false, fmt.Errorf("the round waits for your decision on the risks of the review: read %s, then run forge resume --accept <ids> --fix <ids>", FindingsPath(run, r.N))
	}
	if until != "" {
		if store.StepRank(until) < store.StepRank(r.Step) {
			return false, fmt.Errorf("--until %s is earlier than the current step %s", until, r.Step)
		}
		r.Until = until
	}
	reason := r.StopReason
	r.Status = store.RoundRunning
	r.StopReason = ""
	stoppedNode := false
	for i := range r.Nodes {
		if r.Nodes[i].Status == store.NodeStopped {
			r.Nodes[i].Status = store.NodeWaiting
			stoppedNode = true
		}
	}
	if !stoppedNode {
		// Resume has no driver Deps. The zero Deps uses the real clock, which is what a log line needs.
		var d Deps
		if err := runAgainAfterStop(&run, &d, &r, reason); err != nil {
			return false, err
		}
	}
	if err := store.AppendLog(run, r.N, store.LogLine{Kind: "notice", Text: "the round resumes"}); err != nil {
		return false, err
	}
	return false, store.SaveRound(run, r)
}

// UserStop is the stop reason of a round that the user stopped with forge stop or forge remove.
const UserStop = "stopped by the user"

// Stop closes the terminal of every running node, and sets those nodes and the round to stopped.
// A round that is not running is left as it is.
func Stop(run store.Run, d *Deps, reason string) error {
	r, ok, err := store.LatestRound(run)
	if err != nil {
		return err
	}
	if !ok || r.Status != store.RoundRunning {
		return nil
	}
	return stopRound(&run, d, &r, reason)
}

// stopRound stops the open nodes and the round, saves round.json, and writes the report.
func stopRound(run *store.Run, d *Deps, r *store.Round, reason string) error {
	for i := range r.Nodes {
		n := &r.Nodes[i]
		if n.Status != store.NodeRunning {
			continue
		}
		if err := d.Agent.Close(*run, r.N, n.ID, n.Tries+1, n.Terminal); err != nil {
			return fmt.Errorf("close %s when the round stops: %w", n.ID, err)
		}
		n.Terminal = ""
		n.Status = store.NodeStopped
		if err := logLine(run, d, r.N, n.ID, "stop", "the round stopped"); err != nil {
			return err
		}
	}
	r.Status = store.RoundStopped
	r.StopReason = reason
	if err := logLine(run, d, r.N, "", "stop", reason); err != nil {
		return err
	}
	// A stopped round leaves no forge file in a worktree. The next agent node of the round puts the tests back.
	if err := dropConformTestsOrNote(run, d, r); err != nil {
		return err
	}
	if err := store.SaveRound(*run, *r); err != nil {
		return err
	}
	return WriteStopReport(*run, *r)
}

// failTry records a failed try of a node, then asks the coordinator what to do next.
// 4 failed tries in a row with the same error stop the round. Every other failed try ends with a decision or a stop.
func failTry(run *store.Run, d *Deps, r *store.Round, id, reason string) error {
	node := r.Node(id)
	try := node.Tries + 1
	if err := d.Agent.Close(*run, r.N, id, try, node.Terminal); err != nil {
		return fmt.Errorf("close %s after a failed try: %w", id, err)
	}
	node.Terminal = ""
	node.Tries++
	node.LastError = reason
	node.Ended = d.stamp()
	title, tries := node.Title, node.Tries
	if err := logLine(run, d, r.N, id, "failed", fmt.Sprintf("try %d: %s", try, reason)); err != nil {
		return err
	}
	if isNotice(tries) {
		if err := logLine(run, d, r.N, id, "notice", fmt.Sprintf("%s failed %d times", title, tries)); err != nil {
			return err
		}
	}
	same, err := sameErrorTries(*run, r.N, id, tries)
	if err != nil {
		return err
	}
	if same >= sameTryLimit {
		return stopRound(run, d, r, fmt.Sprintf("%s failed %d times in a row with the same error: %s", title, same, reason))
	}
	return askCoordinator(run, d, r, id)
}

// sameTryLimit is how many failed tries in a row with the same error stop the round.
const sameTryLimit = 4

// sameErrorTries returns how many failed tries of a node in a row, counted back from try, have the error of try.
func sameErrorTries(run store.Run, n int, id string, try int) (int, error) {
	errs, err := errorsByTry(run, n, id)
	if err != nil {
		return 0, err
	}
	last, ok := errs[try]
	if !ok {
		return 0, nil
	}
	count := 0
	for t := try; t >= 1; t-- {
		if e, ok := errs[t]; !ok || e != last {
			break
		}
		count++
	}
	return count, nil
}

// askCoordinator asks the coordinator after a failed try and applies its answer: retry, change, or stop.
func askCoordinator(run *store.Run, d *Deps, r *store.Round, id string) error {
	node := r.Node(id)
	taskText, err := readOptional(run.TaskPath(r.N, id, node.Tries))
	if err != nil {
		return err
	}
	outText, err := readOptional(outputOf(*run, r.N, *node))
	if err != nil {
		return err
	}
	errs, err := errorsByTry(*run, r.N, id)
	if err != nil {
		return err
	}
	in := coord.FailureInput{
		RunDir:     run.Dir,
		Node:       id,
		Kind:       string(node.Kind),
		Title:      node.Title,
		Task:       taskText,
		OutputTail: judge.Tail(outText, tailLines),
		Error:      node.LastError,
		Tries:      node.Tries,
		Earlier:    earlierCoord(node.Decisions, errs),
		SpecPath:   run.SpecPath(),
		Screen:     lastScreen(*run, r.N, id, node.Tries),
	}
	dec := d.Coord.Decide(context.Background(), in)
	node.Decisions = append(node.Decisions, store.Decision{
		At:     d.stamp(),
		Try:    node.Tries,
		Kind:   store.DecisionKind(dec.Kind),
		Reason: dec.Reason,
		Hint:   dec.Hint,
	})
	title, tries := node.Title, node.Tries
	if err := logLine(run, d, r.N, id, "decision", fmt.Sprintf("%s, try %d: %s: %s", title, tries, dec.Kind, dec.Reason)); err != nil {
		return err
	}
	switch dec.Kind {
	case "retry":
		node = r.Node(id)
		node.Hint = dec.Hint
		node.Status = store.NodeWaiting
		return nil
	case "change":
		if err := writeText(overridePath(*run, r.N, id), dec.Task); err != nil {
			return err
		}
		node = r.Node(id)
		node.Hint = ""
		node.Status = store.NodeWaiting
		return nil
	case "stop":
		return stopRound(run, d, r, title+": "+dec.Reason)
	}
	return fmt.Errorf("coordinator answered an unknown decision %q", dec.Kind)
}

// earlierCoord turns the decisions of a node into the earlier tries of a coordinator question.
func earlierCoord(decisions []store.Decision, errs map[int]string) []coord.Try {
	out := make([]coord.Try, 0, len(decisions))
	for _, d := range decisions {
		out = append(out, coord.Try{N: d.Try, Error: errs[d.Try], Hint: d.Hint, Decision: string(d.Kind)})
	}
	return out
}

// openRound starts round n at a step with target end step until. It records the base commit of every repo and the first nodes.
func openRound(run *store.Run, d *Deps, n int, start, until store.Step, f *store.Followup, reason string) error {
	if until == "" {
		until = store.StepExecute
	}
	r := store.Round{
		N:           n,
		Start:       start,
		Until:       until,
		Step:        start,
		Status:      store.RoundRunning,
		Followup:    f,
		BaseCommits: map[string]string{},
	}
	for _, repo := range run.Repos {
		head, err := gitx.Head(repo.Worktree)
		if err != nil {
			return fmt.Errorf("read the base commit of %s: %w", repo.Name, err)
		}
		r.BaseCommits[repo.Name] = head
	}
	r.Nodes = firstNodes(*run, start, exploreMode(*run, r), until, f != nil)
	if err := store.SaveRound(*run, r); err != nil {
		return err
	}
	return logLine(run, d, n, "", "round", fmt.Sprintf("round %d starts at %s: %s", n, start, reason))
}

// firstNodes returns the nodes that a round starts with.
func firstNodes(run store.Run, start store.Step, mode string, until store.Step, isFollowup bool) []store.Node {
	switch start {
	case store.StepProve:
		return []store.Node{newNode("model", store.StepProve, store.KindModel, nil)}
	case store.StepPlan:
		return []store.Node{newNode("plan", store.StepPlan, store.KindPlan, nil)}
	case store.StepExecute:
		return []store.Node{newNode("setup", store.StepExecute, store.KindSetup, nil)}
	}
	if mode == "skip" {
		if !isFollowup && exists(run.SpecPath()) && until == store.StepExplore {
			return []store.Node{newNode("report", store.StepExplore, store.KindReport, nil)}
		}
		return []store.Node{newNode("spec", store.StepExplore, store.KindSpec, nil)}
	}
	return []store.Node{newNode("questions", store.StepExplore, store.KindQuestions, nil)}
}

// openFollowup opens round n for a follow-up, after a done round. A follow-up starts at explore: the explore step
// reads the real state, and the later steps do again only what changed. A follow-up that names plan starts at plan
// when the run allows it (see followupStart). It adds the note to SPEC.md first, when the run has a spec.
func openFollowup(run *store.Run, d *Deps, n int, f store.Followup) error {
	start, reason := followupStart(*run, f, nil)
	if err := addFollowupNote(run, d, f); err != nil {
		return err
	}
	followup := f
	return openRound(run, d, n, start, f.Until, &followup, reason)
}

// openClosedFollowup opens round n for a follow-up that closed the stopped round closed. It starts at explore,
// because a stopped round can leave the spec, the laws, or the code in a half state, and explore reads the real
// state. A follow-up that names plan starts at plan when the round stopped in the execute step: then only the code
// can be in a half state, and the plan and the code nodes handle that (see followupStart).
func openClosedFollowup(run *store.Run, d *Deps, n int, f store.Followup, closed store.Round) error {
	start, reason := followupStart(*run, f, &closed)
	if err := addFollowupNote(run, d, f); err != nil {
		return err
	}
	followup := f
	return openRound(run, d, n, start, f.Until, &followup, reason)
}

// addFollowupNote adds the note of a follow-up to SPEC.md, when the run has a spec.
func addFollowupNote(run *store.Run, d *Deps, f store.Followup) error {
	if !exists(run.SpecPath()) {
		return nil
	}
	spec, err := readOptional(run.SpecPath())
	if err != nil {
		return err
	}
	date := d.now().Format("2006-01-02")
	return writeText(run.SpecPath(), judge.AddFollowupNote(spec, date, f.Text))
}

// logLine appends one line to the log of round n, then prints it to the live log. The time comes from Deps.
// The live line is printed only after the log write worked.
func logLine(run *store.Run, d *Deps, n int, node, kind, text string) error {
	now := d.now()
	if err := store.AppendLog(*run, n, store.LogLine{TS: now.Format(time.RFC3339), Node: node, Kind: kind, Text: text}); err != nil {
		return err
	}
	d.writeLive(now.Local().Format(clockFormat), node, kind, text)
	return nil
}

// persist saves round.json.
func persist(run *store.Run, r *store.Round) error {
	return store.SaveRound(*run, *r)
}

// screenLines is how many lines of the saved agent screen the coordinator and the next try get.
const screenLines = 15

// lastScreen returns the last lines of the newest saved screen of one try of a node, or "" when none was saved.
func lastScreen(run store.Run, n int, id string, try int) string {
	matches, err := filepath.Glob(filepath.Join(run.SpawnDir(n), fmt.Sprintf("%s-t%d-*.screen.txt", id, try)))
	if err != nil || len(matches) == 0 {
		return ""
	}
	sort.Strings(matches)
	text, err := readOptional(matches[len(matches)-1])
	if err != nil {
		return ""
	}
	return strings.TrimSpace(judge.Tail(text, screenLines))
}

// isNotice reports whether a count of failed tries gets a notice: 4, 8, and 12.
func isNotice(tries int) bool {
	return tries == 4 || tries == 8 || tries == 12
}

// runningIDs returns the ids of the running nodes, in node order.
func runningIDs(r store.Round) []string {
	var ids []string
	for _, n := range r.Nodes {
		if n.Status == store.NodeRunning {
			ids = append(ids, n.ID)
		}
	}
	return ids
}

// hasRunning reports whether any node runs.
func hasRunning(r store.Round) bool {
	return len(runningIDs(r)) > 0
}

// overridePath returns the file that replaces the task text of a node after a change decision.
func overridePath(run store.Run, n int, id string) string {
	return filepath.Join(run.RoundDir(n), "tasks", id+"-override.md")
}
