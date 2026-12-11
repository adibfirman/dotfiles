// Package coord asks the coordinator, a headless claude call, for a decision.
// It covers a failed node, a stop that a result causes, and a status question.
package coord

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Exec runs the claude binary with args and stdin, in cwd, and returns its stdout.
type Exec func(ctx context.Context, cwd string, stdin string, args ...string) (stdout string, err error)

// defaultTimeout bounds one coordinator call when Coordinator.Timeout is zero.
const defaultTimeout = 5 * time.Minute

// repeatLimit is how many times in a row the same error must come before the
// prompt asks for a change of approach.
const repeatLimit = 3

// repeatNote is added to the failure prompt when the same error came repeatLimit times in a row.
const repeatNote = "The same error came 3 times in a row. Answer change, or give a hint that names a different approach."

// emptyMCP is an MCP config with no servers, so the coordinator loads none.
const emptyMCP = `{"mcpServers":{}}`

// disallowed lists the tools the coordinator must never use.
var disallowed = []string{"Edit", "Write", "Bash", "Agent", "Task", "AskUserQuestion", "NotebookEdit"}

// Coordinator asks the coordinator model. Path is the PATH of the claude call
// and applies to the real Exec only.
type Coordinator struct {
	Exec  Exec
	Model string
	// Effort is the effort level of the models file. Empty sends no --effort.
	Effort   string
	RoleFile string
	Path     string
	Timeout  time.Duration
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
	out, err := c.call(ctx, in.RunDir, failurePrompt(in, repeatedError(in)))
	if err != nil {
		return fallback(out, in.Error, "coordinator call failed: "+err.Error())
	}
	return parseDecision(out, in.Error)
}

// Ask sends a status question to the coordinator and returns the answer as written.
func (c Coordinator) Ask(ctx context.Context, in AskInput) (string, error) {
	out, err := c.call(ctx, in.RunDir, askPrompt(in))
	if err != nil {
		return "", fmt.Errorf("ask coordinator: %w", err)
	}
	return out, nil
}

// AskStop asks the coordinator about a stop that the program wants to make because of a result.
// Its answer is retry with a hint, or stop with a reason. An answer that cannot be used, an error,
// or a timeout is a stop with Fallback set, so the caller keeps its own reason.
func (c Coordinator) AskStop(ctx context.Context, in StopInput) StopDecision {
	out, err := c.call(ctx, in.RunDir, stopPrompt(in))
	if err != nil {
		return stopFallback(out, "coordinator call failed: "+err.Error())
	}
	return parseStopDecision(out)
}

// call runs one coordinator call and returns its stdout. The stdout comes back
// even when the call fails, so the caller can keep it.
func (c Coordinator) call(ctx context.Context, cwd, prompt string) (string, error) {
	args, err := c.args()
	if err != nil {
		return "", err
	}
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	run := c.Exec
	if run == nil {
		run = claudeExec(c.Path)
	}
	return run(cctx, cwd, prompt, args...)
}

// args builds the claude flags. The coordinator reads only, loads no MCP server, and starts in safe mode.
func (c Coordinator) args() ([]string, error) {
	args := []string{
		"-p",
		"--safe-mode",
		"--output-format", "text",
		"--allowedTools", "Read", "Grep", "Glob",
		"--disallowedTools",
	}
	args = append(args, disallowed...)
	args = append(args, "--strict-mcp-config", "--mcp-config", emptyMCP)
	if c.Model != "" {
		args = append(args, "--model", c.Model)
	}
	if c.Effort != "" {
		args = append(args, "--effort", c.Effort)
	}
	if c.RoleFile != "" {
		role, err := os.ReadFile(c.RoleFile)
		if err != nil {
			return nil, fmt.Errorf("read role file: %w", err)
		}
		args = append(args, "--append-system-prompt", string(role))
	}
	return args, nil
}

// claudeExec returns the real Exec. It runs $FORGE_CLAUDE, or claude, with the
// prompt on stdin and PATH set to path when path is not empty.
func claudeExec(path string) Exec {
	return func(ctx context.Context, cwd, stdin string, args ...string) (string, error) {
		bin := os.Getenv("FORGE_CLAUDE")
		if bin == "" {
			bin = "claude"
		}
		cmd := exec.CommandContext(ctx, bin, args...)
		cmd.Dir = cwd
		cmd.Stdin = strings.NewReader(stdin)
		cmd.Env = envWithPath(os.Environ(), path)
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			return stdout.String(), fmt.Errorf("run %s: %w: %s", bin, err, strings.TrimSpace(stderr.String()))
		}
		return stdout.String(), nil
	}
}

// envWithPath returns env with PATH replaced by path. An empty path keeps env as it is.
func envWithPath(env []string, path string) []string {
	if path == "" {
		return env
	}
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		if !strings.HasPrefix(kv, "PATH=") {
			out = append(out, kv)
		}
	}
	return append(out, "PATH="+path)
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
	b.WriteString(stopFormat)
	return b.String()
}

// stopFormat is the rule set and the answer format for a stop that a result causes.
const stopFormat = `Rules:
- retry: the output of the node shows that the result comes from something outside this round, or from a misreading. For example, a review that reports a change of a commit that is not part of the round. Give a hint that says exactly what to ignore or what to check, in one or more lines.
- stop: the result is a real conflict that needs the user.
Never answer retry with the same hint as an earlier answer.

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
	// Kind is "setup", "test", or "check".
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
	out, err := c.call(ctx, in.Worktree, commandPrompt(in))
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
	if in.Kind == "setup" {
		b.WriteString(setupRules)
	} else {
		if in.Kind == "check" {
			b.WriteString(checkRules)
		} else {
			b.WriteString(testRules)
		}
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

// testRules tell the coordinator how to choose the test command.
const testRules = `Task: choose the test command. It runs only the tests of the changed files, with the test tool that the CI of the repo uses.
- Use the test tool of the repo: its test script or the test step of its CI.
- Run only the tests of the changed files. Never run the tests of the whole repo when the tool can run fewer.
  - A tool that finds the tests of a file: give it the changed files, for example jest --findRelatedTests <changed files> --passWithNoTests, or vitest related --run <changed files>.
  - A tool that tests by package: name only the packages of the changed files, for example go test ./packages/ga4/...
  - Any other tool: name the test files that cover the changed files, not their folders.
- Leave out a changed file that is deleted. Put a path with a space or a bracket in single quotes.
- Name only packages that build in a new worktree after the setup.
- Use a program that is on the PATH, or a tool that the repo has installed, run through its package manager, for example uv run pytest or npx --no-install vitest. Never a tool that a run would download.
- Answer none when the repo has no tests.

`

// checkRules tell the coordinator how to choose the check command: the lint and the type check of the changed files.
const checkRules = `Task: choose the check command. It runs the lint and the type check of the changed files, with the tools that the repo runs before a commit.
- Use the commands of the pre-commit hook of the repo first: lint-staged in package.json, .husky/pre-commit, .pre-commit-config.yaml, or a lint target of the Makefile. Else use the lint and the type check steps of its CI.
- Copy the flags that the hook gives each tool. Never add a flag that the hook does not give, such as --max-warnings 0: the check must not fail on what the hook lets through.
- Check only the changed files. Never check the whole repo when the tool can check fewer.
  - A tool that takes files: give it the changed files of its kind, for example eslint <changed .ts and .tsx files>, tsc-files --noEmit <changed .ts and .tsx files>, or ruff check <changed .py files>.
  - A tool that checks by package: name only the packages of the changed files, for example go vet ./service/billing/. Never go build: it writes a binary into the repo.
  - A type check that runs only on the whole project, such as mypy with a packages setting: run it the way the repo does.
- When a package manifest or a lock file changed, add the lock check of the repo, for example uv lock --check or go mod tidy -diff.
- Never add a step that writes files, such as eslint --fix or prettier --write, and never build the whole app, such as next build.
- Use a program that is on the PATH, or a tool that the repo has installed, run through its package manager, for example uv run mypy or npx --no-install eslint. Never a tool that a run would download.
- Leave out a changed file that is deleted. Put a path with a space or a bracket in single quotes.
- Answer none when the repo has no lint and no type check.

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
