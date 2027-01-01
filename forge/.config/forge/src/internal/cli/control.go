package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"forge/internal/bendx"
	"forge/internal/coord"
	"forge/internal/drive"
	"forge/internal/gitx"
	"forge/internal/hc"
	"forge/internal/judge"
	"forge/internal/rules"
	"forge/internal/store"
	"forge/internal/vault"
	"forge/internal/view"
)

// followupStarts are the start steps that --start accepts.
var followupStarts = []string{"explore", "plan"}

// askLogLines is how many log lines the coordinator reads for `forge ask`.
const askLogLines = 80

// cmdFollowup saves a follow-up in a run and starts its driver. An old run gets a new run instead.
func cmdFollowup(e Env, args []string, out io.Writer) error {
	f, err := parseArgs(args, []string{"source", "start", "explore", "until", "ref", "target"}, nil)
	if err != nil {
		return err
	}
	if len(f.all("source")) > 0 {
		return refusef("--source is gone: a follow-up starts at explore, or at plan with --start plan")
	}
	if len(f.pos) < 2 {
		return usagef(`forge followup needs a run and a text: forge followup <run> "<text>"`)
	}
	text := strings.TrimSpace(strings.Join(f.pos[1:], " "))
	if text == "" {
		return refusef("the follow-up text is empty")
	}
	// A follow-up starts at explore. --start plan is for a follow-up that changes only the plan: the driver starts
	// its round at plan when the spec and the laws of the run are whole, and at explore in every other case.
	start := firstOf(f.get("start"), "explore")
	if !contains(followupStarts, start) {
		return refusef("--start must be explore or plan, not %q", start)
	}
	explore := f.get("explore")
	if explore != "" && explore != "me" && explore != "skip" {
		return refusef("--explore must be me or skip, not %q", explore)
	}
	until, err := pickUntil(f.get("until"), "")
	if err != nil {
		return err
	}
	run, old, err := e.findRun(f.pos[0])
	if err != nil {
		return err
	}
	// The references are fetched first. A source that fails is stored as a note and the follow-up still goes.
	refList := f.all("ref")
	if old {
		return e.followupOld(run.Dir, text, start, explore, until, refList, f.all("target"), out)
	}
	// The targets are checked before a reference is fetched, so a refused follow-up leaves nothing in the run.
	targets, err := followupTargets(run, f.all("target"))
	if err != nil {
		return err
	}
	text, err = e.addRefsTo(run.Dir, text, refList)
	if err != nil {
		return err
	}
	return e.addFollowup(run, text, start, explore, until, targets, out)
}

// followupTargets checks the --target values of a follow-up and returns them, each one time. A target is a repo
// entry of the run, or in a workspace run a repo folder that the run does not have yet. A run that has two entries
// of one repo needs at least one target: the entries are two branches of the same code, for example the branch of
// the run and the branch of an added pull request, so the user says which one the follow-up changes, and the
// program holds the plan to that. Any other run needs none: each repo has one branch, so there is no choice.
func followupTargets(run store.Run, given []string) ([]string, error) {
	var folders []string
	if run.Mode == "workspace" {
		folders = gitx.WorkspaceRepos(run.Main)
	}
	var targets []string
	for _, t := range given {
		t = strings.TrimSpace(t)
		if contains(targets, t) {
			continue
		}
		if !slices.ContainsFunc(run.Repos, func(rp store.Repo) bool { return rp.Name == t }) && !contains(folders, t) {
			return nil, refusef("the target %q is not a repo of the run.\n%s", t, repoList(run))
		}
		targets = append(targets, t)
	}
	if folder, n := repoWithMostEntries(run); len(targets) == 0 && n > 1 {
		return nil, refusef("the run has %d entries of the repo %s, each on its own branch: name each repo entry that the follow-up changes with --target <repo>, one flag for each.\n%s", n, folder, repoList(run))
	}
	return targets, nil
}

// repoWithMostEntries returns the folder of the repo that has the most entries in the run, and how many. The first
// such repo wins. Two entries of one repo have the same main checkout.
func repoWithMostEntries(run store.Run) (string, int) {
	count := map[string]int{}
	folder, most := "", 0
	for _, rp := range run.Repos {
		key := filepath.Clean(rp.Path)
		count[key]++
		if count[key] > most {
			folder, most = rp.Folder(), count[key]
		}
	}
	return folder, most
}

// repoList lists the repo entries of a run, one per line, each with its branch and its pull request.
func repoList(run store.Run) string {
	var b strings.Builder
	b.WriteString("The repos of the run:")
	for _, rp := range run.Repos {
		fmt.Fprintf(&b, "\n  %s (%s)", rp.Name, branchNote(rp))
	}
	return b.String()
}

// addFollowup saves a follow-up in a new-format run and starts the driver of that run.
func (e Env) addFollowup(run store.Run, text, start, explore string, until store.Step, targets []string, out io.Writer) error {
	saved, err := store.AppendFollowup(run, store.Followup{Text: text, Start: start, Explore: explore, Until: until, Targets: targets})
	if err != nil {
		return err
	}
	// The newest round is read before the driver starts, because the driver may close it.
	latest, ok, err := store.LatestRound(run)
	if err != nil {
		return err
	}
	started, err := e.startDriver(run)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "follow-up %d saved\n", saved.ID)
	if ok && latest.Status == store.RoundStopped {
		fmt.Fprintf(out, "round %d is stopped: this follow-up closes it and starts round %d at explore\n", latest.N, latest.N+1)
	}
	writeDriverLine(out, started)
	return nil
}

// followupOld makes a new run from an old run folder, with the follow-up as its request.
// When a new-format run with the same id exists, the follow-up goes to that run instead.
func (e Env) followupOld(oldDir, text, start, explore string, until store.Step, refList, targets []string, out io.Writer) error {
	old, err := readOldRun(oldDir)
	if err != nil {
		return err
	}
	if old.Main == "" {
		return refusef("the old run %s has no main folder", oldDir)
	}
	if old.Branch != "" && !validRef(old.Branch) {
		return refusef("branch %q of the old run is not a valid git branch name", old.Branch)
	}
	title := strings.Join(firstWords(text, 8), " ")
	id := store.RunID(old.Branch, title)
	dir := filepath.Join(store.RunsDir(old.Main), id)
	if exists(dir) {
		existing, err := store.LoadRun(dir)
		if err != nil {
			return refusef("the run folder %s exists but is not a forge run: %v", dir, err)
		}
		targets, err := followupTargets(existing, targets)
		if err != nil {
			return err
		}
		text, err := e.addRefsTo(existing.Dir, text, refList)
		if err != nil {
			return err
		}
		return e.addFollowup(existing, text, start, explore, until, targets, out)
	}
	// The follow-up of an old run is the request of a new run. A request has no targets: the first round of a run
	// can change each of its repos.
	if len(targets) > 0 {
		return refusef("--target is for a follow-up of a run of the new format. This follow-up starts a new run from the old run, and its first round has no targets")
	}
	mode := old.Mode
	if mode == "" {
		mode = "repo"
	}
	runExplore := "auto"
	if explore == "me" || explore == "skip" {
		runExplore = explore
	}
	run := store.Run{
		ID: id, Title: title, Branch: old.Branch, Main: old.Main, Mode: mode,
		Worktree: old.Worktree, Repos: oldRepos(old), Explore: runExplore, Until: until,
		Space: firstOf(old.Space, e.currentSpace()), From: oldDir,
	}
	if mode == "workspace" {
		run.Worktree = old.Main
	}
	files := map[string][]byte{}
	if spec := view.OldSpecPath(oldDir); spec != "" {
		data, err := os.ReadFile(spec)
		if err != nil {
			return fmt.Errorf("read the old spec: %w", err)
		}
		files["old-SPEC.md"] = data
	}
	st, err := e.stageRefs(old.Main, id, []refReq{{refs: refList, cwd: e.Cwd}})
	if err != nil {
		return err
	}
	defer os.RemoveAll(st.dir)
	made, started, err := e.launch(run, text, files, false, st, true, nil, rules.RunOverrides{})
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "new run %s made from the old run\n", made.ID)
	writeDriverLine(out, started)
	fmt.Fprintln(out, made.Dir)
	return nil
}

// firstWords returns up to n words of text.
func firstWords(text string, n int) []string {
	words := strings.Fields(text)
	if len(words) > n {
		words = words[:n]
	}
	return words
}

// contains reports whether list has value.
func contains(list []string, value string) bool {
	for _, v := range list {
		if v == value {
			return true
		}
	}
	return false
}

// cmdAsk answers a question from the status and the log of a run.
func cmdAsk(e Env, args []string, out io.Writer) error {
	f, err := parseArgs(args, []string{"run"}, nil)
	if err != nil {
		return err
	}
	question := strings.TrimSpace(strings.Join(f.pos, " "))
	if question == "" {
		return usagef(`forge ask needs a question: forge ask [--run <dir>] "<question>"`)
	}
	run, old, err := e.findRun(f.get("run"))
	if err != nil {
		return err
	}
	statusJSON, tail, err := askContext(run, old)
	if err != nil {
		return err
	}
	asker := e.Coord
	if asker == nil {
		asker = newCoordinator(e.Home)
	}
	answer, err := asker.Ask(context.Background(), coord.AskInput{
		RunDir: run.Dir, Question: question, StatusJSON: statusJSON, LogTail: tail,
	})
	if err != nil {
		return fmt.Errorf("ask the coordinator: %w", err)
	}
	fmt.Fprintln(out, answer)
	return nil
}

// askContext returns the status JSON and the last log lines of the newest round of a run.
func askContext(run store.Run, old bool) (string, string, error) {
	st, err := statusOf(run, old, 0)
	if err != nil {
		return "", "", err
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return "", "", fmt.Errorf("encode status: %w", err)
	}
	if old {
		return string(data), "", nil
	}
	return string(data), logTail(run, st.Round), nil
}

// logTail returns the last askLogLines lines of the log of round n, one line each.
func logTail(run store.Run, n int) string {
	if n == 0 {
		return ""
	}
	lines, err := store.ReadLog(run, n)
	if err != nil {
		return ""
	}
	if len(lines) > askLogLines {
		lines = lines[len(lines)-askLogLines:]
	}
	var b strings.Builder
	for _, l := range lines {
		fmt.Fprintf(&b, "%s %s %s %s\n", l.TS, l.Kind, l.Node, l.Text)
	}
	return b.String()
}

// newCoordinator returns the claude coordinator. Its model and its effort come from the models file of the home.
// When that file cannot be read, claude picks its own model.
func newCoordinator(home string) coord.Coordinator {
	choice, _ := rules.ModelFor(home, "coordinator")
	_, profile, _ := rules.AgentFor(home, "coordinator")
	return coord.Coordinator{
		HC:       hc.New(nil),
		Home:     home,
		Profile:  profile,
		Model:    choice.Model,
		Effort:   choice.Effort,
		RoleFile: filepath.Join(home, "roles", "coordinator.md"),
		Path:     rules.AgentPath(rules.LoginShellPath),
	}
}

// cmdStop stops the driver and the open nodes of a run. The state stays.
func cmdStop(e Env, args []string, out io.Writer) error {
	f, err := parseArgs(args, []string{"run"}, nil)
	if err != nil {
		return err
	}
	run, old, err := e.findRun(f.get("run"))
	if err != nil {
		return err
	}
	if old {
		return refusef("an old run has no driver to stop")
	}
	if err := e.stopRun(run, out); err != nil {
		return err
	}
	fmt.Fprintln(out, "run stopped")
	return nil
}

// cmdResume continues a stopped round, or opens the next round of a partial done round, and starts its driver.
func cmdResume(e Env, args []string, out io.Writer) error {
	f, err := parseArgs(args, []string{"run", "note", "raise", "until", "accept", "fix"}, nil)
	if err != nil {
		return err
	}
	run, old, err := e.findRun(f.get("run"))
	if err != nil {
		return err
	}
	if old {
		return refusef("an old run cannot continue. Use forge followup to make a new run from it")
	}
	note := strings.TrimSpace(f.get("note"))
	if len(f.all("note")) > 0 && note == "" {
		return refusef("the note is empty")
	}
	var until store.Step
	if u := f.get("until"); u != "" {
		until, err = pickUntil(u, "")
		if err != nil {
			return err
		}
	}
	if note != "" && until != "" {
		return refusef("--note cannot be combined with --until")
	}
	raise, err := idList(f, "raise", "facts, for example --raise F3,F5")
	if err != nil {
		return err
	}
	accept, err := idList(f, "accept", "risks of the review, for example --accept N1,N2")
	if err != nil {
		return err
	}
	fix, err := idList(f, "fix", "risks of the review, for example --fix N1,N2")
	if err != nil {
		return err
	}
	if len(raise) > 0 && until != "" {
		return refusef("--raise cannot be combined with --until")
	}
	if len(accept)+len(fix) > 0 && (len(raise) > 0 || until != "") {
		return refusef("--accept and --fix cannot be combined with --raise or --until")
	}
	continued := false
	switch {
	case len(accept)+len(fix) > 0:
		err = drive.DecideRisks(run, accept, fix, note)
	case len(raise) > 0:
		err = drive.RaiseFacts(run, raise, note)
	case note != "":
		err = drive.ResumeWithNote(run, note)
	default:
		continued, err = drive.ResumeUntil(run, until)
	}
	if err != nil {
		return err
	}
	started, err := e.startDriver(run)
	if err != nil {
		return err
	}
	if continued {
		fmt.Fprintln(out, "round continued")
	} else {
		fmt.Fprintln(out, "round resumed")
	}
	writeDriverLine(out, started)
	return nil
}

// idList returns the ids of a flag that takes a list, such as --raise F3,F5. A flag with no id is refused.
func idList(f flagSet, name, want string) ([]string, error) {
	var ids []string
	for _, id := range strings.Split(strings.Join(f.all(name), ","), ",") {
		if id = strings.TrimSpace(id); id != "" {
			ids = append(ids, id)
		}
	}
	if len(f.all(name)) > 0 && len(ids) == 0 {
		return nil, refusef("--%s needs the ids of %s", name, want)
	}
	return ids, nil
}

// cmdApprove records that the user approved the laws of a round that waits for the approval, and starts the driver
// again. Only the user runs it: an agent gets a refusal.
func cmdApprove(e Env, args []string, out io.Writer) error {
	f, err := parseArgs(args, []string{"run"}, nil)
	if err != nil {
		return err
	}
	run, old, err := e.findRun(f.get("run"))
	if err != nil {
		return err
	}
	if old {
		return refusef("an old run has no laws to approve")
	}
	n, err := drive.Approve(run)
	if err != nil {
		return refusef("%v", err)
	}
	started, err := e.startDriver(run)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "%d laws approved, and the round continues\n", n)
	writeDriverLine(out, started)
	return nil
}

// cmdAnswer continues a round that waits for the answers of the user to the choice questions of mode me, and
// starts the driver again. Only the user runs it: an agent gets a refusal.
func cmdAnswer(e Env, args []string, out io.Writer) error {
	f, err := parseArgs(args, []string{"run"}, nil)
	if err != nil {
		return err
	}
	run, old, err := e.findRun(f.get("run"))
	if err != nil {
		return err
	}
	if old {
		return refusef("an old run has no questions to answer")
	}
	if err := drive.Answer(run); err != nil {
		return refusef("%v", err)
	}
	started, err := e.startDriver(run)
	if err != nil {
		return err
	}
	fmt.Fprintln(out, "the answers are in, and the round continues")
	writeDriverLine(out, started)
	return nil
}

// cmdDrive runs the driver loop of a run. forge starts it in its own terminal.
func cmdDrive(e Env, args []string, out io.Writer) error {
	f, err := parseArgs(args, []string{"run"}, nil)
	if err != nil {
		return err
	}
	if f.get("run") == "" {
		return usagef("forge drive needs --run <dir>")
	}
	run, old, err := e.findRun(f.get("run"))
	if err != nil {
		return err
	}
	if old {
		return refusef("an old run has no driver")
	}
	deps := e.deps()
	deps.Live = out
	err = drive.Loop(run, &deps)
	// Another driver works on this run, and that one tells the chat and the grid when it ends.
	if errors.Is(err, store.ErrDriverRunning) {
		return err
	}
	e.tellChat(run, err, out)
	e.tellGrid(run, err, out)
	return err
}

// chatBusyWait is how long sendWhenIdle waits for a chat that works before it sends its message anyway.
const chatBusyWait = 2 * time.Minute

// chatBusyPoll is the time between two looks at a chat that works.
const chatBusyPoll = 5 * time.Second

// waitMessage returns the chat message for a round that waits for the user, or "" when the round does not wait
// for one of the known reasons.
func waitMessage(run store.Run, r store.Round) string {
	switch {
	case drive.WaitsForAnswers(r):
		return "The explore step of this run has choice questions for me. Read " + run.AsksPath() + " and show me the facts and each question with its options and the recommendation. Then ask me for my answers."
	case drive.WaitsForApproval(r):
		return "The laws of this run wait for my approval. Read " + drive.ProposalPath(run) + " and show each new or changed law as its title, state (with class and rules), and a 1-2 sentence user story from its intent and reason — do not paste Bend code unless I ask. Summarize any model-changed or already-approved laws concisely. Show the results of the random tests, each law that is false for an input with its use case, and each weak test. Then ask me: approve, or what must change."
	case drive.WaitsForProofCases(r):
		return "The proofs of this run found a problem with a law. Read " + drive.CasesPath(run) + " and show me each case with its use case. Then ask me for my choice for each case."
	case drive.WaitsForDecisions(r):
		return "A fix of this run found findings that only I can decide. Read " + drive.DecisionsPath(run, r.N) + " and show me each finding with its cause. Then ask me for my decision on each one."
	case drive.WaitsForRisks(r):
		return "The review of this run found risks that I did not accept yet. Read " + drive.FindingsPath(run, r.N) + " and show me each risk with its id, its place, and its steps in plain words, and say what you would do. Then ask me for each one: accept, or fix."
	case drive.WaitsForPublish(r):
		return "Forge could not push a branch or open its pull request. Read " + strings.Join(drive.PublishErrorPaths(run, r), " and ") + " and show me the command, the error, and the likely cause. Then propose a fix and ask me before you apply it."
	}
	return ""
}

// chatNews returns the message for the chat after the driver of a run ended, or "" when there is nothing to tell: the
// round is done, or the user stopped it. A round that waits for the user has its own message. Any other stop, and a
// driver that failed, gives the reason and the place to look for the cause.
func chatNews(run store.Run, driveErr error) string {
	const ask = "Tell me the cause in plain words, and what you would do next. Then ask me before you do it."
	if driveErr != nil {
		return fmt.Sprintf("The driver of this run ended with an error: %s . Look for the cause in %s . %s", oneLine(driveErr.Error(), newsLimit), run.Dir, ask)
	}
	r, ok, err := store.LatestRound(run)
	if err != nil || !ok || r.Status != store.RoundStopped || r.Closed || r.StopReason == drive.UserStop {
		return ""
	}
	if message := waitMessage(run, r); message != "" {
		return message
	}
	return fmt.Sprintf("Round %d of this run stopped at %s: %s . Read %s and the last lines of %s . %s",
		r.N, r.Step, oneLine(r.StopReason, newsLimit), run.ReportPath(r.N), run.LogPath(r.N), ask)
}

// tellChat gives the chat of the run one message when the driver of the run ended and the user is needed. A live chat
// gets the message when it does not work, or after chatBusyWait. With no live chat, a new chat starts in the background
// with the message as its first prompt.
func (e Env) tellChat(run store.Run, driveErr error, out io.Writer) {
	message := chatNews(run, driveErr)
	if message == "" {
		return
	}
	chat, err := readChatFile(run.Dir)
	if err != nil {
		fmt.Fprintf(out, "could not tell the chat about this run: %v\n", err)
		return
	}
	if chat.Terminal == "" || !hc.IsLive(e.Hc, chat.Terminal) {
		if _, err := e.startChat(run, run.Dir, run.Worktree, chat, e.startParamsFor(run.Dir, chat), message, true); err != nil {
			fmt.Fprintf(out, "could not start the chat to tell it about this run: %v\n", err)
		}
		return
	}
	if err := e.sendWhenIdle(chat.Terminal, message); err != nil {
		fmt.Fprintf(out, "could not tell the chat about this run: %v\n", err)
	}
}

// sendWhenIdle sends a message to an agent terminal when its agent does not work, or after chatBusyWait.
func (e Env) sendWhenIdle(terminal, message string) error {
	for waited := time.Duration(0); waited < chatBusyWait && hc.AgentState(e.Hc, terminal, nil) == hc.Working; waited += chatBusyPoll {
		time.Sleep(chatBusyPoll)
	}
	return e.Hc.Send(terminal, message)
}

// cmdBend checks a proof folder, or with --laws the LAWS.bend of a folder.
func cmdBend(e Env, args []string, out io.Writer) error {
	f, err := parseArgs(args, nil, []string{"laws"})
	if err != nil {
		return err
	}
	if len(f.pos) != 1 {
		return usagef("forge bend needs one folder: forge bend <dir> | forge bend --laws <dir>")
	}
	dir := e.absPath(f.pos[0])
	var c bendx.Checker
	if f.flag("laws") {
		ok, tail := c.LawsAccepted(dir)
		writeTail(out, tail)
		if !ok {
			fmt.Fprintln(out, "rejected")
			return exitError{code: exitRefused}
		}
		fmt.Fprintln(out, "accepted")
		return nil
	}
	verdict, tail, err := c.Verdict(dir)
	if err != nil {
		return fmt.Errorf("bend: %w", err)
	}
	writeTail(out, tail)
	fmt.Fprintf(out, "verdict: %s\n", verdict)
	if verdict == "ERROR" {
		return exitError{code: exitRefused}
	}
	return nil
}

// writeTail prints the tail of a Bend output, with a final newline when it has text.
func writeTail(out io.Writer, tail string) {
	if tail == "" {
		return
	}
	fmt.Fprintln(out, strings.TrimRight(tail, "\n"))
}

// cmdPBT judges the random test (PBT) of one law folder, as the driver does: it runs pbt.mjs on MODEL.bend, and then on
// broken copies of it.
func cmdPBT(e Env, args []string, out io.Writer) error {
	f, err := parseArgs(args, nil, nil)
	if err != nil {
		return err
	}
	if len(f.pos) != 1 {
		return usagef("forge pbt needs one law folder: forge pbt <law-dir>")
	}
	dir := filepath.Clean(e.absPath(f.pos[0]))
	note, err := os.ReadFile(filepath.Join(dir, "NOTE.md"))
	if err != nil {
		return refusef("pbt: read the note of the law: %v", err)
	}
	parsed, _ := judge.ParseLawNote(string(note))
	if len(parsed.Defs) == 0 {
		return refusef("pbt: %s has no Defs line", filepath.Join(dir, "NOTE.md"))
	}
	limits, err := rules.ReadLoops(e.Home)
	if err != nil {
		return refusef("pbt: %v", err)
	}
	c := bendx.Checker{NodePath: rules.AgentPath(e.loginPath), PBTRuns: limits.PBT.Runs, PBTMinHits: limits.PBT.MinHits}
	v, err := c.JudgePBT(filepath.Dir(dir), filepath.Base(dir), parsed.Defs)
	if err != nil {
		return refusef("pbt: %v", err)
	}
	writePBTVerdict(out, v)
	return nil
}

// writePBTVerdict prints the verdict of a `forge pbt` run, one value on each line.
func writePBTVerdict(out io.Writer, v bendx.PBTVerdict) {
	fmt.Fprintf(out, "verdict: %s\nruns: %d\nhits: %d\n", v.Result, v.Runs, v.Hits)
	if v.Result == bendx.PBTCounterexample {
		fmt.Fprintf(out, "seed: %d\npath: %s\n", v.Seed, v.Path)
	}
	for _, line := range []struct{ name, text string }{{"counterexample", v.Counterexample}, {"fails on", v.Caught}, {"reason", v.Reason}} {
		if line.text != "" {
			fmt.Fprintf(out, "%s: %s\n", line.name, line.text)
		}
	}
}

// cmdDoctor checks that the tools that agents need are on the agent PATH. It also shows whether the decision vault
// answers.
func cmdDoctor(e Env, args []string, out io.Writer) error {
	f, err := parseArgs(args, nil, nil)
	if err != nil {
		return err
	}
	if len(f.pos) > 0 {
		return usagef("forge doctor takes no arguments")
	}
	pathEnv := rules.AgentPath(e.loginPath)
	type tool struct {
		name, bin string
		required  bool
	}
	tools := []tool{
		{"hc", e.overrideOr("FORGE_HC", "hc"), true},
	}
	cmds, err := rules.ActiveCommands(e.Home)
	if err != nil {
		cmds = []string{"claude"}
	}
	for _, cmd := range cmds {
		tools = append(tools, tool{cmd, cmd, true})
	}
	tools = append(tools,
		tool{"git", "git", true},
		tool{"bend", e.overrideOr("FORGE_BEND", "bend"), false},
	)
	var missing []string
	for _, t := range tools {
		if p, ok := findBin(t.bin, pathEnv); ok {
			fmt.Fprintf(out, "%-7s found    %s\n", t.name, p)
			continue
		}
		if p, ok := installerBin(t.name); ok {
			fmt.Fprintf(out, "%-7s found    %s\n", t.name, p)
			continue
		}
		fmt.Fprintf(out, "%-7s missing\n", t.name)
		if t.required {
			missing = append(missing, t.name)
		}
	}
	if root, ver, err := bendx.FindFastCheck(pathEnv); err == nil {
		fmt.Fprintf(out, "fast-check found %s (v%s)\n", filepath.Join(root, "fast-check"), ver)
	} else {
		fmt.Fprintf(out, "fast-check missing (%v)\n", err)
	}
	// The decision vault is optional: a vault that does not answer is shown, and it is not a missing tool.
	if _, on, err := vault.Folders(e.Home, e.vaultRemote()); err != nil {
		fmt.Fprintf(out, "%-7s fault    %v\n", "vault", err)
	} else if !on {
		fmt.Fprintf(out, "%-7s off      no %s in the forge home\n", "vault", vault.FileName)
	} else {
		fmt.Fprintf(out, "%-7s found    %s\n", "vault", vaultSetting(e.Home))
		// The backup of the vault is the push of its repo. It is asked only when the vault answers.
		if n, _, err := vault.Unpushed(e.Home, e.vaultRemote()); err != nil {
			fmt.Fprintf(out, "%-7s fault    %v\n", "backup", err)
		} else if n > 0 {
			fmt.Fprintf(out, "%-7s behind   commits not pushed: %d\n", "backup", n)
		} else {
			fmt.Fprintf(out, "%-7s found    commits not pushed: 0\n", "backup")
		}
	}
	if len(missing) > 0 {
		return exitError{code: exitRefused, msg: "missing: " + strings.Join(missing, ", ")}
	}
	return nil
}

// overrideOr returns the value of an environment variable, or def when it is not set.
func (e Env) overrideOr(name, def string) string {
	if v := e.env(name); v != "" {
		return v
	}
	return def
}

// findBin returns the path of a program. A name with a slash is checked as it is.
// Otherwise the PATH is searched. It returns false when no executable file is found.
func findBin(name, pathEnv string) (string, bool) {
	if strings.Contains(name, "/") {
		return name, isExecutable(name)
	}
	for _, dir := range strings.Split(pathEnv, ":") {
		if dir == "" {
			continue
		}
		p := filepath.Join(dir, name)
		if isExecutable(p) {
			return p, true
		}
	}
	return "", false
}

// installerBin returns the place where the Bend installer puts bend, when that place has it.
// It is checked after the PATH, the same order that the bendx package uses.
func installerBin(name string) (string, bool) {
	if name != "bend" {
		return "", false
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", false
	}
	p := filepath.Join(home, ".bend", "bin", "bend")
	return p, isExecutable(p)
}

// isExecutable reports whether path is a regular file with an execute bit.
func isExecutable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0
}

// cmdBuild refuses here: the launcher builds the program.
func cmdBuild(_ Env, _ []string, out io.Writer) error {
	fmt.Fprintln(out, "run the launcher: ~/.local/bin/forge build")
	return exitError{code: exitUsage}
}

// cmdHelp prints the command list.
func cmdHelp(_ Env, _ []string, out io.Writer) error {
	fmt.Fprint(out, usage)
	return nil
}
