// Package coord asks the coordinator, an agent terminal run through hc, for a decision.
// It covers a failed node, a stop that a result causes, and a status question.
package coord

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"forge/internal/hc"
	"forge/internal/rules"
)

// Exec runs an agent command with args and stdin, in cwd, and returns its stdout.
type Exec func(ctx context.Context, cwd string, stdin string, args ...string) (stdout string, err error)

// defaultTimeout bounds one coordinator call when Coordinator.Timeout is zero.
const defaultTimeout = 5 * time.Minute

// defaultTrustWait bounds how long start trust dialogs may take before sending the brief.
const defaultTrustWait = 20 * time.Second

// trustStepWait bounds how long the screen may stay unchanged after answering a dialog.
const trustStepWait = 3 * time.Second

// trustPoll is the pause between two screen reads while waiting for the agent prompt.
const trustPoll = 500 * time.Millisecond

// changePoll is the pause between two screen reads while waiting for a dialog to clear.
const changePoll = 200 * time.Millisecond

// defaultPoll is the pause between two checks for the coordinator output file.
const defaultPoll = 500 * time.Millisecond

// repeatLimit is how many times in a row the same error must come before the
// prompt asks for a change of approach.
const repeatLimit = 3

// repeatNote is added to the failure prompt when the same error came repeatLimit times in a row.
const repeatNote = "The same error came 3 times in a row. Answer change, or give a hint that names a different approach."

// Coordinator asks the coordinator model. Path is the PATH of the coordinator call.
type Coordinator struct {
	Exec    Exec
	HC      hc.Client
	Profile rules.AgentProfile
	Model   string
	// Effort is the effort level of the models file. Empty sends no effort flag.
	Effort    string
	Home      string
	RoleFile  string
	Path      string
	Timeout   time.Duration
	Sleep     func(time.Duration)
	Now       func() time.Time
	TrustWait time.Duration
}

// Decision is the coordinator's answer for a failed node.
type Decision struct {
	Kind     string // retry, change, or stop
	Reason   string
	Hint     string
	Task     string
	Fallback bool
	Raw      string
}

// Try is one earlier failed try of a node.
type Try struct {
	N        int
	Error    string
	Hint     string
	Decision string
}

// FailureInput is what the coordinator needs to decide on a failed node.
type FailureInput struct {
	RunDir     string
	Node       string
	Kind       string
	Title      string
	Task       string
	OutputTail string
	Error      string
	Tries      int
	Earlier    []Try
	SpecPath   string
	// Screen is the last lines of the agent terminal of the failed try, when the program saved it.
	Screen string
}

// AskInput is a status question for the coordinator.
type AskInput struct {
	RunDir     string
	Question   string
	StatusJSON string
	LogTail    string
}

// StopInput is what the coordinator needs to answer a stop that a result causes.
type StopInput struct {
	RunDir     string
	Node       string
	Title      string
	About      string   // what the program is about to do, for example "stop the round, because: <reason>"
	Failure    bool     // true for failing tests or failing checks that the fix node did not repair
	OutputTail string   // the tail of the output of the node
	Earlier    []string // the earlier coordinator answers for this cause, each as "retry: <hint>" or "stop: <reason>"
	SpecPath   string
}

// StopDecision is the coordinator's answer to a stop that a result causes.
// Kind is retry or stop. A change answer comes back as retry, with its task text as the hint.
type StopDecision struct {
	Kind     string
	Reason   string
	Hint     string
	Fallback bool
	Raw      string
}

// Decide asks the coordinator what to do with a failed node. An answer that
// cannot be used becomes a retry with the error as the hint.
func (c Coordinator) Decide(ctx context.Context, in FailureInput) Decision {
	out, err := c.call(ctx, in.RunDir, in.RunDir, failurePrompt(in, repeatedError(in)))
	if err != nil {
		return fallback(out, in.Error, "coordinator call failed: "+err.Error())
	}
	return parseDecision(out, in.Error)
}

// Ask sends a status question to the coordinator and returns the answer as written.
func (c Coordinator) Ask(ctx context.Context, in AskInput) (string, error) {
	out, err := c.call(ctx, in.RunDir, in.RunDir, askPrompt(in))
	if err != nil {
		return "", fmt.Errorf("ask coordinator: %w", err)
	}
	return out, nil
}

// AskStop asks the coordinator about a stop that the program wants to make because of a result.
// Its answer is retry with a hint, or stop with a reason. An answer that cannot be used, an error,
// or a timeout is a stop with Fallback set, so the caller keeps its own reason.
func (c Coordinator) AskStop(ctx context.Context, in StopInput) StopDecision {
	out, err := c.call(ctx, in.RunDir, in.RunDir, stopPrompt(in))
	if err != nil {
		return stopFallback(out, "coordinator call failed: "+err.Error())
	}
	return parseStopDecision(out)
}

// resolved resolves the effective coordinator profile, model, and effort for runDir,
// layering per-run overrides over the global config when Home is set.
func (c Coordinator) resolved(runDir string) (rules.AgentProfile, string, string) {
	profile, model, effort := c.Profile, c.Model, c.Effort
	if c.Home != "" {
		if _, p, err := rules.ResolveAgent(c.Home, runDir, "coordinator"); err == nil && p.Command != "" {
			profile = p
		}
		if choice, err := rules.ResolveModel(c.Home, runDir, "coordinator"); err == nil {
			model, effort = choice.Model, choice.Effort
		}
	}
	return profile, model, effort
}

// call runs one coordinator call and returns its answer. When Exec is set, it runs Exec;
// otherwise it runs the configured agent profile through hc.
func (c Coordinator) call(ctx context.Context, runDir, cwd, prompt string) (string, error) {
	fullPrompt, err := buildPrompt(c.RoleFile, prompt)
	if err != nil {
		return "", err
	}
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	profile, model, effort := c.resolved(runDir)
	if c.Exec != nil {
		return c.Exec(cctx, cwd, fullPrompt, profile.CoordArgsFor(model, effort)...)
	}
	rc := c
	rc.Profile, rc.Model, rc.Effort = profile, model, effort
	return rc.callHC(cctx, cwd, fullPrompt)
}

// buildPrompt prepends the role file text to prompt when roleFile is set.
func buildPrompt(roleFile, prompt string) (string, error) {
	if roleFile == "" {
		return prompt, nil
	}
	role, err := os.ReadFile(roleFile)
	if err != nil {
		return "", fmt.Errorf("read role file: %w", err)
	}
	roleText := strings.TrimSpace(string(role))
	if roleText == "" {
		return prompt, nil
	}
	return roleText + "\n\n---\n\n" + prompt, nil
}

// coordArgv builds the argv for hc.Run: env PATH=<path> (when path is non-empty),
// the profile command, and its coordinator arguments.
func coordArgv(path string, profile rules.AgentProfile, model, effort string) []string {
	coordArgs := profile.CoordArgsFor(model, effort)
	argv := make([]string, 0, len(coordArgs)+3)
	if path != "" {
		argv = append(argv, "env", "PATH="+path)
	}
	argv = append(argv, profile.Command)
	argv = append(argv, coordArgs...)
	return argv
}

// callHC runs one coordinator call in an hc terminal using a brief file and an output file.
func (c Coordinator) callHC(ctx context.Context, cwd, fullPrompt string) (string, error) {
	hcClient := c.HC
	if hcClient == nil {
		hcClient = hc.New(nil)
	}
	profile := c.Profile
	if profile.Command == "" {
		profile = rules.DefaultAgents().Agents[rules.DefaultAgentName]
	}
	dir, err := os.MkdirTemp("", "forge-coord-*")
	if err != nil {
		return "", fmt.Errorf("create coordinator temp folder: %w", err)
	}
	defer os.RemoveAll(dir)

	briefPath := filepath.Join(dir, "brief.md")
	outPath := filepath.Join(dir, "out.md")
	brief := fmt.Sprintf("%s\n\n---\nException to the read-only rule: write your complete answer directly to %s (do not edit any repository file or run any shell command).\n",
		fullPrompt, outPath)
	if err := os.WriteFile(briefPath, []byte(brief), 0o644); err != nil {
		return "", fmt.Errorf("write coordinator brief: %w", err)
	}

	terminal, _, err := hcClient.Run(hc.RunOptions{
		Name:  hc.TerminalName("coord", 0, filepath.Base(dir), 1),
		Cwd:   cwd,
		Label: "coord",
		Argv:  coordArgv(c.Path, profile, c.Model, c.Effort),
	})
	if err != nil {
		return "", fmt.Errorf("launch coordinator terminal: %w", err)
	}
	defer func() { _ = hcClient.Kill(terminal) }()

	sleep := c.Sleep
	if sleep == nil {
		sleep = time.Sleep
	}
	now := c.Now
	if now == nil {
		now = time.Now
	}
	trustWait := c.TrustWait
	if trustWait <= 0 {
		trustWait = defaultTrustWait
	}
	if acceptTrust(ctx, hcClient, terminal, trustWait, now, sleep) {
		return "", fmt.Errorf("coordinator start dialog not answered")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}

	if err := hcClient.Send(terminal, "Read "+briefPath+" and follow it."); err != nil {
		return "", fmt.Errorf("send coordinator brief: %w", err)
	}

	for {
		if data, err := os.ReadFile(outPath); err == nil {
			return string(data), nil
		} else if !errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("read coordinator output: %w", err)
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if !hc.IsLive(hcClient, terminal) {
			if data, err := os.ReadFile(outPath); err == nil {
				return string(data), nil
			} else if !errors.Is(err, fs.ErrNotExist) {
				return "", fmt.Errorf("read coordinator output: %w", err)
			}
			return "", fmt.Errorf("coordinator terminal %s exited without writing output", terminal)
		}
		sleep(defaultPoll)
	}
}

var (
	readyRe  = regexp.MustCompile(`(?m)^\s*(?:❯|>)\s*$`)
	dialogRe = regexp.MustCompile(`(?i)no, exit|yes, add it|do you trust the files in this folder|yes, i trust|trust this directory|is this a project you created or one you trust|yes, i accept|yes, proceed|allow external claude\.md|\(y/n\)|\[y/n\]`)
)

// acceptTrust answers generic start trust dialogs on terminal until the agent prompt appears,
// the context expires, or trustWait runs out. It reports whether a start dialog remained stuck.
func acceptTrust(ctx context.Context, client hc.Client, terminal string, trustWait time.Duration, now func() time.Time, sleep func(time.Duration)) bool {
	until := now().Add(trustWait)
	screen := ""
	answer := func(before string, keys ...string) {
		_ = client.Keys(terminal, keys...)
		waitChange(ctx, client, terminal, before, now, sleep)
	}
	for now().Before(until) {
		if ctx.Err() != nil {
			return false
		}
		screen = readScreen(client, terminal)
		low := strings.ToLower(screen)
		if strings.Contains(low, "yes, i trust") {
			answer(screen, trustKeys(screen)...)
			continue
		}
		if strings.Contains(screen, "Yes, I accept") {
			answer(screen, "down", "enter")
			continue
		}
		if strings.Contains(screen, "Yes, proceed") {
			if strings.Contains(screen, "No, exit") {
				answer(screen, "down", "enter")
			} else {
				answer(screen, "enter")
			}
			continue
		}
		if strings.Contains(screen, "Allow external CLAUDE.md file imports") {
			answer(screen, "enter")
			continue
		}
		if strings.Contains(low, "do you trust the files in this folder") ||
			strings.Contains(low, "trust this directory") ||
			strings.Contains(low, "is this a project you created or one you trust") {
			answer(screen, "enter")
			continue
		}
		if strings.Contains(low, "trust") && (strings.Contains(low, "(y/n)") || strings.Contains(low, "[y/n]")) {
			answer(screen, "y", "enter")
			continue
		}
		if readyRe.MatchString(screen) || strings.Contains(screen, "esc to interrupt") || strings.Contains(screen, "⏺") {
			return false
		}
		if info, err := client.Get(terminal); err == nil && (info.ExitCode != nil || (info.State != "" && info.State != "live") || (info.State == "live" && (info.Status == "idle" || info.Status == "done"))) {
			return false
		}
		sleep(trustPoll)
	}
	return dialogRe.MatchString(screen)
}

// trustKeys returns the keys to accept a workspace trust dialog. It sends down+enter only when "no, exit"
// appears before "yes, i trust"; otherwise "yes, i trust" is already selected and enter accepts it.
func trustKeys(screen string) []string {
	low := strings.ToLower(screen)
	noIdx := strings.Index(low, "no, exit")
	yesIdx := strings.Index(low, "yes, i trust")
	if noIdx >= 0 && yesIdx > noIdx {
		return []string{"down", "enter"}
	}
	return []string{"enter"}
}

// waitChange waits up to trustStepWait for the screen to differ from before.
func waitChange(ctx context.Context, client hc.Client, terminal, before string, now func() time.Time, sleep func(time.Duration)) {
	until := now().Add(trustStepWait)
	for now().Before(until) {
		if ctx.Err() != nil || readScreen(client, terminal) != before {
			return
		}
		sleep(changePoll)
	}
}

// readScreen returns the whole screen of terminal, or "" on error.
func readScreen(client hc.Client, terminal string) string {
	screen, err := client.Read(terminal, 0)
	if err != nil {
		return ""
	}
	return screen
}

// repeatedError reports whether the current error came repeatLimit times in a row,
// counting the current try.
func repeatedError(in FailureInput) bool {
	cur := strings.TrimSpace(in.Error)
	n := 1
	for i := len(in.Earlier) - 1; i >= 0 && strings.TrimSpace(in.Earlier[i].Error) == cur; i-- {
		n++
	}
	return n >= repeatLimit
}

// fallback is the decision used when the coordinator answer cannot be used.
func fallback(raw, errText, cause string) Decision {
	return Decision{
		Kind:     "retry",
		Reason:   cause,
		Hint:     fmt.Sprintf("The last try failed with: %s. Read the error, find the cause, and fix it before you write the output.", errText),
		Fallback: true,
		Raw:      raw,
	}
}

// answerLabels are the labels that start a line of a coordinator answer.
var answerLabels = []string{"DECISION", "REASON", "HINT", "TASK-BEGIN", "TASK-END"}

// answer holds the text under each label of a coordinator answer.
type answer struct {
	seen  map[string]bool
	lines map[string][]string
}

// readAnswer splits raw into sections. A section runs from its label to the next
// label, so a multi-line hint keeps its later lines. A repeated label is skipped
// with its text, so the first answer wins.
func readAnswer(raw string) answer {
	a := answer{seen: map[string]bool{}, lines: map[string][]string{}}
	current := ""
	for _, line := range strings.Split(raw, "\n") {
		if key, value, ok := labelOf(line); ok {
			current = ""
			if a.seen[key] {
				continue
			}
			a.seen[key] = true
			current = key
			if value != "" {
				a.lines[key] = append(a.lines[key], value)
			}
			continue
		}
		if current != "" {
			a.lines[current] = append(a.lines[current], line)
		}
	}
	return a
}

// text returns the trimmed text under a label.
func (a answer) text(key string) string {
	return strings.TrimSpace(strings.Join(a.lines[key], "\n"))
}

// labelOf reads a label from a line. It skips a list mark and bold marks, and it
// ignores case. It returns the label and the text after the colon.
func labelOf(line string) (key, value string, ok bool) {
	s := stripListMark(strings.TrimSpace(line))
	s = strings.TrimSpace(strings.ReplaceAll(s, "**", ""))
	upper := strings.ToUpper(s)
	for _, k := range answerLabels {
		if upper == k {
			return k, "", true
		}
		if strings.HasPrefix(upper, k+":") {
			return k, strings.TrimSpace(s[len(k)+1:]), true
		}
	}
	return "", "", false
}

// stripListMark removes a bullet or a number and its dot or bracket from the start of s.
func stripListMark(s string) string {
	for _, p := range []string{"- ", "* ", "+ "} {
		if strings.HasPrefix(s, p) {
			return strings.TrimSpace(s[len(p):])
		}
	}
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i > 0 && i+1 < len(s) && (s[i] == '.' || s[i] == ')') && s[i+1] == ' ' {
		return strings.TrimSpace(s[i+2:])
	}
	return s
}

// firstLine returns the first non-empty line of s, trimmed.
func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(line)
}

// firstWord returns the first word of the first line, in lower case, without
// trailing punctuation.
func firstWord(s string) string {
	fields := strings.Fields(firstLine(s))
	if len(fields) == 0 {
		return ""
	}
	return strings.ToLower(strings.Trim(fields[0], ".,;:"))
}

// parseDecision turns a coordinator answer into a Decision. Any answer that cannot
// be used becomes a fallback retry.
func parseDecision(raw, errText string) Decision {
	a := readAnswer(raw)
	if !a.seen["DECISION"] {
		return fallback(raw, errText, "no DECISION line")
	}
	reason := firstLine(a.text("REASON"))
	switch kind := firstWord(a.text("DECISION")); kind {
	case "retry":
		hint := a.text("HINT")
		if hint == "" {
			return fallback(raw, errText, "retry with no HINT line")
		}
		return Decision{Kind: kind, Reason: reason, Hint: hint, Raw: raw}
	case "change":
		task := a.text("TASK-BEGIN")
		if task == "" {
			return fallback(raw, errText, "change with no task")
		}
		return Decision{Kind: kind, Reason: reason, Task: task, Raw: raw}
	case "stop":
		return Decision{Kind: kind, Reason: reason, Raw: raw}
	default:
		return fallback(raw, errText, "unknown DECISION value: "+kind)
	}
}

// failurePrompt builds the prompt for a failed node. repeated adds the note about
// the same error coming again and again.
func failurePrompt(in FailureInput, repeated bool) string {
	var b strings.Builder
	b.WriteString("You decide what happens to a failed node of a forge run. You read and decide. You never edit a file, never run a command, and never ask a person.\n\n")
	fmt.Fprintf(&b, "Read the spec first: %s\n\n", in.SpecPath)
	fmt.Fprintf(&b, "Node: %s (kind %s)\nTitle: %s\nTries so far: %d\n\n", in.Node, in.Kind, in.Title, in.Tries)
	fmt.Fprintf(&b, "Task of the node:\n%s\n\n", in.Task)
	fmt.Fprintf(&b, "Error of the last try:\n%s\n\n", in.Error)
	fmt.Fprintf(&b, "Tail of the output:\n%s\n\n", in.OutputTail)
	if in.Screen != "" {
		fmt.Fprintf(&b, "Last lines of the agent screen:\n%s\n\n", in.Screen)
	}
	b.WriteString("Earlier tries:\n")
	if len(in.Earlier) == 0 {
		b.WriteString("none\n")
	}
	for _, t := range in.Earlier {
		fmt.Fprintf(&b, "- try %d: error: %s; hint: %s; decision: %s\n", t.N, t.Error, t.Hint, t.Decision)
	}
	b.WriteString("\n")
	if repeated {
		b.WriteString(repeatNote + "\n\n")
	}
	b.WriteString(failureFormat)
	return b.String()
}

// failureFormat is the rule set and the answer format for a failed node.
const failureFormat = `Rules:
- retry: the cause is clear from the output, and the agent can fix it. Give a hint that names the cause and one concrete next action. Never repeat an earlier hint.
- change: the task text is wrong, unclear, or asks for something that cannot be done. The new task text must stay inside the spec.
- stop: the work needs the user, or it lies outside the spec.

Answer in exactly this format:
DECISION: retry | change | stop
REASON: <one sentence>
HINT: <text>                      (retry only)
TASK-BEGIN                        (change only)
<new task text>
TASK-END                          (change only)
`

// stopFallback is the stop used when the coordinator answer about a result cannot be used.
func stopFallback(raw, cause string) StopDecision {
	return StopDecision{Kind: "stop", Reason: cause, Fallback: true, Raw: raw}
}

// parseStopDecision turns a coordinator answer about a result into a StopDecision. A change answer
// becomes a retry with its task text as the hint. Any answer that cannot be used is a fallback stop.
func parseStopDecision(raw string) StopDecision {
	a := readAnswer(raw)
	if !a.seen["DECISION"] {
		return stopFallback(raw, "no DECISION line")
	}
	reason := firstLine(a.text("REASON"))
	switch kind := firstWord(a.text("DECISION")); kind {
	case "retry":
		hint := a.text("HINT")
		if hint == "" {
			return stopFallback(raw, "retry with no HINT line")
		}
		return StopDecision{Kind: "retry", Reason: reason, Hint: hint, Raw: raw}
	case "change":
		task := a.text("TASK-BEGIN")
		if task == "" {
			return stopFallback(raw, "change with no task")
		}
		return StopDecision{Kind: "retry", Reason: reason, Hint: task, Raw: raw}
	case "stop":
		return StopDecision{Kind: "stop", Reason: reason, Raw: raw}
	default:
		return stopFallback(raw, "unknown DECISION value: "+kind)
	}
}

// stopPrompt builds the prompt for a stop that a result causes.
func stopPrompt(in StopInput) string {
	var b strings.Builder
	b.WriteString("You decide whether a forge run goes on after a result that would stop the round. You read and decide. You never edit a file, never run a command, and never ask a person.\n\n")
	fmt.Fprintf(&b, "Read the spec first: %s\n\n", in.SpecPath)
	fmt.Fprintf(&b, "Node: %s\nTitle: %s\n\n", in.Node, in.Title)
	fmt.Fprintf(&b, "What the program is about to do:\n%s\n\n", in.About)
	fmt.Fprintf(&b, "Tail of the output of the node:\n%s\n\n", in.OutputTail)
	b.WriteString("Earlier answers for this cause:\n")
	if len(in.Earlier) == 0 {
		b.WriteString("none\n")
	}
	for _, e := range in.Earlier {
		fmt.Fprintf(&b, "- %s\n", e)
	}
	b.WriteString("\n")
	if in.Failure {
		b.WriteString(failureRules)
	} else {
		b.WriteString(resultRules)
	}
	b.WriteString(stopFormat)
	return b.String()
}

// resultRules tell the coordinator how to answer a stop that a result causes.
const resultRules = `Rules:
- retry: the output of the node shows that the result comes from something outside this round, or from a misreading. For example, a review that reports a change of a commit that is not part of the round. Give a hint that says exactly what to ignore or what to check, in one or more lines.
- stop: the result is a real conflict that needs the user.
`

// failureRules tell the coordinator how to answer failing tests, lint, or type checks that the fix node did not repair.
const failureRules = `The fix node worked on this failure, and it is still there. Your answer decides whether the fix node tries once more.
Rules:
- retry: the output shows a cause that a change of the code or of a test can repair, and you can name another way than the fixes before. Give a hint that names the cause, the file, and that other way. The hint goes to the fix node. Then the tests, the lint, and the type check run again.
- stop: the cause is outside the code, for example a missing package, a service, an access, or a wrong command. Or the repair needs a change of the spec, or a decision of the user. Say in the reason what the user must do.
Never tell the fix node to skip a test, to turn a check off, or to add an ignore comment.
`

// stopFormat is the answer format for a stop that a result causes.
const stopFormat = `Never answer retry with the same hint as an earlier answer.

Answer in exactly this format:
DECISION: retry | stop
REASON: <one sentence>
HINT: <text>                      (retry only)
`

// askPrompt builds the prompt for a status question.
func askPrompt(in AskInput) string {
	var b strings.Builder
	b.WriteString("You answer a question about a forge run. You read and answer only. You never edit a file, never run a command, and never ask a person.\n\n")
	fmt.Fprintf(&b, "Run folder: %s\n\nStatus (JSON):\n%s\n\nLog tail:\n%s\n\n", in.RunDir, in.StatusJSON, in.LogTail)
	fmt.Fprintf(&b, "Question: %s\n\nAnswer in plain English, in a few short sentences.\n", in.Question)
	return b.String()
}

// CommandInput is what the coordinator needs to choose the setup or the test command of one repo.
type CommandInput struct {
	// RunDir is the run folder used to resolve per-run overrides (never the target worktree).
	RunDir string
	// Kind is "setup", "test", "lint", or "typecheck".
	Kind string
	// Repo is the name of the repo.
	Repo string
	// Worktree is the folder of the repo. The coordinator works there and reads the repo files.
	Worktree string
	// PlanPath is the plan of the round.
	PlanPath string
	// Hint is the test line of the plan, when the plan has one.
	Hint string
	// Changed lists the changed files of the repo, for a test or a check command.
	Changed []string
	// Refused is the reason the program refused the last answer. It is empty on the first ask.
	Refused string
	// Last is the last answer, when it was refused.
	Last string
}

// CommandAnswer is the coordinator's command for one repo. An empty Command means none.
type CommandAnswer struct {
	Command  string
	Reason   string
	Fallback bool
	Raw      string
}

// Command asks the coordinator for the setup or the test command of one repo. The call works in the worktree.
// An answer that cannot be used, an error, or a timeout gives Fallback with no command.
func (c Coordinator) Command(ctx context.Context, in CommandInput) CommandAnswer {
	out, err := c.call(ctx, in.RunDir, in.Worktree, commandPrompt(in))
	if err != nil {
		return CommandAnswer{Reason: "coordinator call failed: " + err.Error(), Fallback: true, Raw: out}
	}
	return parseCommandAnswer(out)
}

// parseCommandAnswer reads the COMMAND and REASON lines. A code fence around the command is skipped.
// A command that starts with the word none, in any case, gives an empty command.
func parseCommandAnswer(raw string) CommandAnswer {
	text, seen := commandSection(raw)
	if !seen {
		return CommandAnswer{Reason: "no COMMAND line", Fallback: true, Raw: raw}
	}
	command := commandLine(text)
	reason := firstLine(readAnswer(raw).text("REASON"))
	if noneAnswer(command) {
		return CommandAnswer{Reason: reason, Raw: raw}
	}
	return CommandAnswer{Command: command, Reason: reason, Raw: raw}
}

// commandSection returns the text of the COMMAND label: the rest of its line and the lines below it, up to the
// next REASON line. It returns false when no line starts with COMMAND. The text keeps its own marks, such as
// the ** of a glob. Only the command answer has this label, so other answers keep their "Command:" lines.
func commandSection(raw string) (string, bool) {
	var lines []string
	in, seen := false, false
	for _, line := range strings.Split(raw, "\n") {
		key, value, ok := commandLabel(line)
		switch {
		case ok && key == "COMMAND" && !seen:
			in, seen = true, true
			if value != "" {
				lines = append(lines, value)
			}
		case ok && key == "REASON":
			in = false
		case in:
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n"), seen
}

// commandLabel reads a COMMAND or REASON label at the start of a line. It skips a list mark and the bold marks
// around the label, and it ignores case. The value after the colon keeps its marks.
func commandLabel(line string) (key, value string, ok bool) {
	s := strings.TrimPrefix(stripListMark(strings.TrimSpace(line)), "**")
	for _, k := range []string{"COMMAND", "REASON"} {
		if len(s) <= len(k) || !strings.EqualFold(s[:len(k)], k) {
			continue
		}
		rest := strings.TrimPrefix(s[len(k):], "**")
		if !strings.HasPrefix(rest, ":") {
			continue
		}
		return k, strings.TrimSpace(strings.TrimPrefix(rest[1:], "**")), true
	}
	return "", "", false
}

// commandLine returns the first line of text that is not empty and not a code fence, with backticks trimmed.
func commandLine(text string) string {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "```") {
			// A fence with the command inside it on one line, such as ```pnpm install```, keeps the command.
			// An opening or closing fence line, such as ```sh, is skipped.
			if inner := strings.TrimSpace(strings.Trim(line, "`")); len(line) > 6 && strings.HasSuffix(line, "```") && inner != "" {
				return inner
			}
			continue
		}
		return strings.TrimSpace(strings.Trim(line, "`"))
	}
	return ""
}

// noneAnswer reports whether a command line means none: an empty line, or the word none first, in any case,
// with or without punctuation or a note after it.
func noneAnswer(command string) bool {
	words := strings.Fields(strings.ToLower(command))
	return len(words) == 0 || strings.Trim(words[0], ".,;:()") == "none"
}

// commandPrompt builds the prompt for the setup or the test command of one repo.
func commandPrompt(in CommandInput) string {
	var b strings.Builder
	b.WriteString("You choose one shell command for a repo of a forge run. You read and answer only. You never edit a file, never run a command, and never ask a person.\n\n")
	fmt.Fprintf(&b, "Repo: %s\nRepo folder (your working folder): %s\nPlan of the round: %s\n\n", in.Repo, in.Worktree, in.PlanPath)
	switch in.Kind {
	case "setup":
		b.WriteString(setupRules)
	case "lint":
		b.WriteString("Task: choose the lint command.")
		b.WriteString(checkRules)
	case "typecheck":
		b.WriteString("Task: choose the type check command. A compiler that only checks the code counts, for example tsc --noEmit, go vet ./..., cargo check, or mypy.")
		b.WriteString(checkRules)
	default:
		b.WriteString(testRules)
		b.WriteString("Changed files:\n")
		if len(in.Changed) == 0 {
			b.WriteString("none\n")
		}
		for _, f := range in.Changed {
			fmt.Fprintf(&b, "- %s\n", f)
		}
		b.WriteString("\n")
		if in.Hint != "" {
			fmt.Fprintf(&b, "The plan names this test line. Use it when it keeps the rules, else fix it:\n%s\n\n", in.Hint)
		}
	}
	if in.Refused != "" {
		fmt.Fprintf(&b, "The program refused your last answer.\nLast answer: %s\nReason: %s\nGive a command that keeps the rules.\n\n", in.Last, in.Refused)
	}
	b.WriteString(commandFormat)
	return b.String()
}

// setupRules tell the coordinator how to choose the setup command.
const setupRules = `Task: choose the setup command. Setup gets a new git worktree ready, so the code agents and the tests can run. It runs once, before any code changes.
- Install the packages with the lock file as it is, for example pnpm install --frozen-lockfile, npm ci, yarn install --immutable, bun install --frozen-lockfile, or cargo fetch --locked.
- Make the code that git ignores and the build needs, for example a protobuf or sqlc step, when the scripts, the Makefile, the README, or CLAUDE.md of the repo name one.
- Answer none when the repo needs nothing, for example a Go repo with no generated code. Go fetches its modules on its own.
- The setup must not change any file that git tracks.
- Read the repo files to choose: the lock files, package.json, the Makefile, go.mod, the README, CLAUDE.md, and the CI files.

`

// checkRules tell the coordinator how to choose a lint or a type check command.
const checkRules = ` It runs on the whole repo, one time before the code changes and one time after it. Only the errors that are new count.
- Use the command that the CI of the repo uses, else the script of the repo. Read package.json, the Makefile, the CI files, the README, and CLAUDE.md.
- Give only this one check. Leave out the tests, the build, and the other checks: each of them has its own command.
- The command must not change a file. Leave out every option that fixes or writes, such as --fix or --write. When the script of the repo has such an option, call its tool with no such option.
- Use a program that is on the PATH, or a tool that the repo has installed, run through its package manager, for example npx --no-install eslint . or uv run ruff check. Never a tool that a run would download.
- Answer none when the repo has no such check.

`

// testRules tell the coordinator how to choose the test command.
const testRules = `Task: choose the test command. It runs only the files in the list, with the test tool that the CI of the repo uses.
- Use the test tool of the repo: its test script or the test step of its CI.
- The list holds the test files that the round wrote or changed, its conformance tests, and its changed .go files. Run only these.
  - A tool that takes test files: give it the test files of the list, for example vitest run --passWithNoTests <test files>, jest <test files>, or uv run pytest <test files>.
  - Never a tool that finds more tests from a source file, such as vitest related or jest --findRelatedTests.
  - Go: name only the packages of the .go files of the list, for example go test ./packages/ga4/.
- Leave out a changed file that is deleted. Put a path with a space or a bracket in single quotes.
- Name only packages that build in a new worktree after the setup.
- Use a program that is on the PATH, or a tool that the repo has installed, run through its package manager, for example uv run pytest or npx --no-install vitest. Never a tool that a run would download.
- Answer none when the repo has no tests.

`

// commandFormat is the command rule set and the answer format.
const commandFormat = `Command rules:
- One line. Join steps with && only.
- No ;, no single & or |, no backtick, no > or <, no $(, and no line break.
- The first word of each step is not forge, hc, herdr, git, gh, curl, wget, sudo, rm, or env.
- No step leaves the repo folder.

Answer in exactly this format:
COMMAND: <the command, or none>
REASON: <one sentence>
`
