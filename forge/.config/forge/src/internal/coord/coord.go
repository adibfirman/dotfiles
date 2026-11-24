// Package coord asks the coordinator, a headless claude call, for a decision.
// It covers a failed node, a follow-up, and a status question.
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
	Exec     Exec
	Model    string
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
}

// FollowupInput is what the coordinator needs to pick the start step of a follow-up.
type FollowupInput struct {
	RunDir         string
	Text           string
	Source         string
	SpecPath       string
	LastReportPath string
	LastPlanPath   string
}

// StartPick is the step that a follow-up starts from.
type StartPick struct {
	Step     string
	Reason   string
	Fallback bool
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

// Start asks the coordinator which step a follow-up starts from.
func (c Coordinator) Start(ctx context.Context, in FollowupInput) StartPick {
	out, err := c.call(ctx, in.RunDir, startPrompt(in))
	if err != nil {
		return startFallback("coordinator call failed: " + err.Error())
	}
	return parseStart(out)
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

// args builds the claude flags. The coordinator reads only, and loads no MCP server.
func (c Coordinator) args() ([]string, error) {
	args := []string{
		"-p",
		"--setting-sources", "user",
		"--output-format", "text",
		"--allowedTools", "Read", "Grep", "Glob",
		"--disallowedTools",
	}
	args = append(args, disallowed...)
	args = append(args, "--strict-mcp-config", "--mcp-config", emptyMCP)
	if c.Model != "" {
		args = append(args, "--model", c.Model)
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

// startFallback is the start step used when the coordinator answer cannot be used.
func startFallback(cause string) StartPick {
	return StartPick{Step: "explore", Reason: cause, Fallback: true}
}

// answerLabels are the labels that start a line of a coordinator answer.
var answerLabels = []string{"DECISION", "REASON", "HINT", "START", "TASK-BEGIN", "TASK-END"}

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

// parseStart turns a coordinator answer into a StartPick. Any answer that cannot
// be read gives explore with Fallback set.
func parseStart(raw string) StartPick {
	a := readAnswer(raw)
	if !a.seen["START"] {
		return startFallback("no START line")
	}
	step := firstWord(a.text("START"))
	switch step {
	case "explore", "prove", "plan", "execute":
		return StartPick{Step: step, Reason: firstLine(a.text("REASON"))}
	}
	return startFallback("unknown START value: " + step)
}

// orNone returns s, or "none" when s is empty.
func orNone(s string) string {
	if s == "" {
		return "none"
	}
	return s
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

// startPrompt builds the prompt for a follow-up.
func startPrompt(in FollowupInput) string {
	var b strings.Builder
	b.WriteString("You pick the step that a follow-up starts from in a forge run. You read and decide. You never edit a file, never run a command, and never ask a person.\n\n")
	fmt.Fprintf(&b, "Read these files by absolute path:\n- spec: %s\n- last report: %s\n- last plan: %s\n\n", in.SpecPath, orNone(in.LastReportPath), orNone(in.LastPlanPath))
	fmt.Fprintf(&b, "Follow-up (source: %s):\n%s\n\n", in.Source, in.Text)
	b.WriteString(startFormat)
	return b.String()
}

// startFormat is the rule set and the answer format for a follow-up.
const startFormat = `Pick one step:
- explore: new facts or new scope.
- prove: a rule changes.
- plan: the plan was wrong.
- execute: a code fault only.
When you are not sure, name the earlier step.

Answer in exactly this format:
START: explore | prove | plan | execute
REASON: <one sentence>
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
