package coord

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeExec records the call and returns a canned answer.
type fakeExec struct {
	out   string
	err   error
	wait  bool
	cwd   string
	stdin string
	args  []string
}

func (f *fakeExec) run(ctx context.Context, cwd, stdin string, args ...string) (string, error) {
	f.cwd, f.stdin, f.args = cwd, stdin, args
	if f.wait {
		<-ctx.Done()
		return "", ctx.Err()
	}
	return f.out, f.err
}

// valuesAfter returns the words after flag, up to the next flag.
func valuesAfter(args []string, flag string) []string {
	i := slices.Index(args, flag)
	if i < 0 {
		return nil
	}
	var vals []string
	for _, a := range args[i+1:] {
		if strings.HasPrefix(a, "--") {
			break
		}
		vals = append(vals, a)
	}
	return vals
}

func TestDecideCallArgs(t *testing.T) {
	role := filepath.Join(t.TempDir(), "coordinator.md")
	roleText := "FORGE MODE: on\nRole text for the coordinator."
	if err := os.WriteFile(role, []byte(roleText), 0o644); err != nil {
		t.Fatal(err)
	}
	f := &fakeExec{out: "DECISION: stop\nREASON: test"}
	c := Coordinator{Exec: f.run, Model: "sonnet-test", Effort: "low", RoleFile: role}
	in := FailureInput{
		RunDir:  "/run",
		Node:    "code-t1",
		Kind:    "code",
		Title:   "Write the parser",
		Task:    "Do T1.",
		Error:   "tests failed: boom",
		Tries:   2,
		Earlier: []Try{{N: 1, Error: "old error", Hint: "Earlier hint text.", Decision: "retry"}},
	}
	c.Decide(context.Background(), in)

	if !slices.Contains(f.args, "-p") {
		t.Errorf("args %q: missing -p", f.args)
	}
	if got := valuesAfter(f.args, "--model"); !slices.Equal(got, []string{"sonnet-test"}) {
		t.Errorf("--model values = %q, want [sonnet-test]", got)
	}
	if got := valuesAfter(f.args, "--effort"); !slices.Equal(got, []string{"low"}) {
		t.Errorf("--effort values = %q, want [low]", got)
	}
	if got := valuesAfter(f.args, "--append-system-prompt"); !slices.Equal(got, []string{roleText}) {
		t.Errorf("--append-system-prompt values = %q, want the role file text", got)
	}
	if got := valuesAfter(f.args, "--disallowedTools"); !slices.Equal(got, disallowed) {
		t.Errorf("--disallowedTools values = %q, want %q", got, disallowed)
	}
	if got := valuesAfter(f.args, "--allowedTools"); !slices.Equal(got, []string{"Read", "Grep", "Glob"}) {
		t.Errorf("--allowedTools values = %q, want Read Grep Glob", got)
	}
	if !slices.Contains(f.args, "--safe-mode") {
		t.Errorf("args %q: missing --safe-mode", f.args)
	}
	if slices.Contains(f.args, "--setting-sources") {
		t.Errorf("args %q: has --setting-sources, want none in safe mode", f.args)
	}
	if !slices.Contains(f.args, "--strict-mcp-config") {
		t.Errorf("args %q: missing --strict-mcp-config", f.args)
	}
	if f.cwd != "/run" {
		t.Errorf("cwd = %q, want /run", f.cwd)
	}
	for _, want := range []string{"Write the parser", "tests failed: boom", "Earlier hint text.", "Do T1."} {
		if !strings.Contains(f.stdin, want) {
			t.Errorf("prompt on stdin lacks %q", want)
		}
	}
}

func TestDecideReadsAnswer(t *testing.T) {
	in := FailureInput{Node: "code-t1", Title: "Write the parser", Error: "npm test failed", Tries: 1}
	const fallbackHint = "The last try failed with: npm test failed. Read the error, find the cause, and fix it before you write the output."
	tests := []struct {
		name     string
		out      string
		err      error
		wait     bool
		kind     string
		hint     string
		task     string
		fallback bool
	}{
		{
			name: "retry with a multi-line hint",
			out:  "DECISION: retry\nREASON: the path is wrong\nHINT: Check the path.\nRun the test first.\nThen fix the code.\n",
			kind: "retry",
			hint: "Check the path.\nRun the test first.\nThen fix the code.",
		},
		{
			name: "change with a task block",
			out:  "DECISION: change\nREASON: the task asks for a missing file\nTASK-BEGIN\nDo step A.\nDo step B.\nTASK-END\n",
			kind: "change",
			task: "Do step A.\nDo step B.",
		},
		{
			name: "stop",
			out:  "DECISION: stop\nREASON: needs access to the repo",
			kind: "stop",
		},
		{
			name: "bold label and capital value",
			out:  "**DECISION:** Retry\n**HINT:** Fix the import.",
			kind: "retry",
			hint: "Fix the import.",
		},
		{
			name:     "no decision line falls back",
			out:      "I think you should retry.",
			kind:     "retry",
			hint:     fallbackHint,
			fallback: true,
		},
		{
			name:     "change with no task falls back",
			out:      "DECISION: change\nREASON: x\nTASK-BEGIN\nTASK-END",
			kind:     "retry",
			hint:     fallbackHint,
			fallback: true,
		},
		{
			name:     "retry with no hint falls back",
			out:      "DECISION: retry\nREASON: x",
			kind:     "retry",
			hint:     fallbackHint,
			fallback: true,
		},
		{
			name:     "exec error falls back",
			err:      errors.New("claude exited 1"),
			kind:     "retry",
			hint:     fallbackHint,
			fallback: true,
		},
		{
			name:     "timeout falls back",
			wait:     true,
			kind:     "retry",
			hint:     fallbackHint,
			fallback: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeExec{out: tt.out, err: tt.err, wait: tt.wait}
			c := Coordinator{Exec: f.run, Timeout: 20 * time.Millisecond}
			d := c.Decide(context.Background(), in)
			if d.Kind != tt.kind || d.Hint != tt.hint || d.Task != tt.task || d.Fallback != tt.fallback {
				t.Errorf("Decide() kind=%q hint=%q task=%q fallback=%v; want kind=%q hint=%q task=%q fallback=%v",
					d.Kind, d.Hint, d.Task, d.Fallback, tt.kind, tt.hint, tt.task, tt.fallback)
			}
		})
	}
}

func TestDecidePromptAddsRepeatNote(t *testing.T) {
	tests := []struct {
		name    string
		earlier []string
		current string
		want    bool
	}{
		{name: "two earlier same errors make three in a row", earlier: []string{"boom", "boom"}, current: "boom", want: true},
		{name: "one earlier same error is not enough", earlier: []string{"boom"}, current: "boom", want: false},
		{name: "spaces do not make a different error", earlier: []string{"boom", " boom\n"}, current: "boom", want: true},
		{name: "a different error breaks the run", earlier: []string{"other", "boom"}, current: "boom", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var earlier []Try
			for i, e := range tt.earlier {
				earlier = append(earlier, Try{N: i + 1, Error: e, Hint: "h", Decision: "retry"})
			}
			f := &fakeExec{out: "DECISION: stop\nREASON: x"}
			c := Coordinator{Exec: f.run, Timeout: time.Second}
			c.Decide(context.Background(), FailureInput{Error: tt.current, Earlier: earlier})
			if got := strings.Contains(f.stdin, repeatNote); got != tt.want {
				t.Errorf("repeat note in prompt = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestAskReturnsAnswer(t *testing.T) {
	f := &fakeExec{out: "The run waits for the laws node."}
	c := Coordinator{Exec: f.run, Timeout: time.Second}
	got, err := c.Ask(context.Background(), AskInput{RunDir: "/run", Question: "What is it doing?", StatusJSON: "{}", LogTail: "line"})
	if err != nil {
		t.Fatalf("Ask() error: %v", err)
	}
	if got != f.out {
		t.Errorf("Ask() = %q, want %q", got, f.out)
	}
	if !strings.Contains(f.stdin, "What is it doing?") {
		t.Errorf("prompt on stdin lacks the question")
	}

	bad := &fakeExec{err: errors.New("boom")}
	if _, err := (Coordinator{Exec: bad.run, Timeout: time.Second}).Ask(context.Background(), AskInput{}); err == nil {
		t.Errorf("Ask() with exec error: want error, got nil")
	}
}

func TestEnvWithPath(t *testing.T) {
	got := envWithPath([]string{"HOME=/h", "PATH=/old"}, "/new")
	if !slices.Contains(got, "PATH=/new") || slices.Contains(got, "PATH=/old") {
		t.Errorf("envWithPath() = %q, want PATH=/new only", got)
	}
	if kept := envWithPath([]string{"PATH=/old"}, ""); !slices.Equal(kept, []string{"PATH=/old"}) {
		t.Errorf("envWithPath with empty path = %q, want the env unchanged", kept)
	}
}

// TestCommandAnswer checks a command answer: a command, backticks and marks, none, and a missing COMMAND line.
func TestCommandAnswer(t *testing.T) {
	tests := []struct {
		name         string
		out          string
		wantCommand  string
		wantFallback bool
	}{
		{name: "command", out: "COMMAND: go test ./packages/ga4/...\nREASON: the CI runs go test", wantCommand: "go test ./packages/ga4/..."},
		{name: "backticks", out: "- **COMMAND:** `pnpm install --frozen-lockfile`\nREASON: pnpm lock file", wantCommand: "pnpm install --frozen-lockfile"},
		{name: "none", out: "COMMAND: none\nREASON: no generated code"},
		{name: "no command line", out: "I think you should run the tests.", wantFallback: true},
		{name: "fenced command", out: "COMMAND:\n```sh\ngo test ./packages/ga4/...\n```\nREASON: the CI runs go test", wantCommand: "go test ./packages/ga4/..."},
		{name: "none with a period", out: "COMMAND: None.\nREASON: no tests"},
		{name: "none with a note", out: "COMMAND: none (no tests in this repo)\nREASON: no tests"},
		{name: "glob in the command", out: "COMMAND: pnpm exec eslint 'src/**/*.ts'\nREASON: lint", wantCommand: "pnpm exec eslint 'src/**/*.ts'"},
		{name: "one-line fence", out: "COMMAND: ```pnpm install --frozen-lockfile```\nREASON: lock file", wantCommand: "pnpm install --frozen-lockfile"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeExec{out: tt.out}
			c := Coordinator{Exec: f.run}
			got := c.Command(context.Background(), CommandInput{Kind: "setup", Repo: "app", Worktree: "/wt/app"})
			if got.Command != tt.wantCommand || got.Fallback != tt.wantFallback {
				t.Errorf("Command = %+v, want command %q and fallback %v", got, tt.wantCommand, tt.wantFallback)
			}
			if f.cwd != "/wt/app" {
				t.Errorf("cwd = %q, want the worktree /wt/app", f.cwd)
			}
		})
	}
}

// TestCommandPromptOnRetry checks that a test question lists the changed files and the plan line,
// and that a retry shows the refused answer and its reason.
func TestCommandPromptOnRetry(t *testing.T) {
	p := commandPrompt(CommandInput{
		Kind: "test", Repo: "app", Worktree: "/wt/app", Hint: "go test ./...", Changed: []string{"a/b.go"},
		Refused: `the command has "$("`, Last: "go test $(go list ./...)",
	})
	for _, want := range []string{"choose the test command", "- a/b.go", "go test ./...", `Reason: the command has "$("`, "Last answer: go test $(go list ./...)", "COMMAND: <the command, or none>"} {
		if !strings.Contains(p, want) {
			t.Errorf("prompt has no %q:\n%s", want, p)
		}
	}
}

// TestDecisionTaskKeepsACommandLine checks that a change task with a line that starts with "Command:" keeps that
// line and the lines after it. The COMMAND label belongs only to the command answer.
func TestDecisionTaskKeepsACommandLine(t *testing.T) {
	d := parseDecision("DECISION: change\nREASON: the task was unclear\nTASK-BEGIN\nEdit a.go.\nCommand: go test ./...\nThen commit.\nTASK-END\n", "err")
	if want := "Edit a.go.\nCommand: go test ./...\nThen commit."; d.Task != want {
		t.Errorf("task = %q, want %q", d.Task, want)
	}
}

// TestCommandPromptCheck checks that a check ask gets the check rules and the changed files, not the test rules.
func TestCommandPromptCheck(t *testing.T) {
	p := commandPrompt(CommandInput{Kind: "check", Repo: "app", Worktree: "/ws/app", Changed: []string{"src/a.ts", "uv.lock"}})
	for _, want := range []string{"Task: choose the check command.", "uv lock --check", "- src/a.ts", "- uv.lock", "npx --no-install eslint", "Never go build", "Copy the flags that the hook gives each tool."} {
		if !strings.Contains(p, want) {
			t.Errorf("check prompt has no %q", want)
		}
	}
	if strings.Contains(p, "eslint --max-warnings 0 <changed") {
		t.Error("check prompt gives an eslint example with --max-warnings 0")
	}
	if strings.Contains(p, "Task: choose the test command.") {
		t.Error("check prompt has the test rules")
	}
}

// TestFailurePromptScreen checks that the prompt shows the screen lines only when the program has them.
func TestFailurePromptScreen(t *testing.T) {
	in := FailureInput{Node: "plan", Error: "the agent ended its turn with no output file", Screen: "Usage limit reached · continuing automatically at 6pm"}
	if p := failurePrompt(in, false); !strings.Contains(p, "Last lines of the agent screen:\nUsage limit reached") {
		t.Errorf("prompt has no screen lines:\n%s", p)
	}
	in.Screen = ""
	if p := failurePrompt(in, false); strings.Contains(p, "Last lines of the agent screen") {
		t.Error("prompt shows a screen section with no screen")
	}
}
