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

	"forge/internal/hc"
	"forge/internal/rules"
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

type fakeClock struct {
	now time.Time
}

func (c *fakeClock) Now() time.Time        { return c.now }
func (c *fakeClock) Sleep(d time.Duration) { c.now = c.now.Add(d) }

type recordingHC struct {
	*hc.Fake
	runs      []hc.RunOptions
	sends     []string
	screens   []string
	liveAfter bool
	briefPath string
	outPath   string
	briefText string
	writeOut  string
}

func (r *recordingHC) Run(opts hc.RunOptions) (string, map[string]any, error) {
	r.runs = append(r.runs, opts)
	if r.Fake.Infos == nil {
		r.Fake.Infos = map[string]hc.Info{}
	}
	if _, ok := r.Fake.Infos[opts.Name]; !ok {
		r.Fake.Infos[opts.Name] = hc.Info{State: "live"}
	}
	if r.Fake.Screens == nil {
		r.Fake.Screens = map[string][]string{}
	}
	if len(r.screens) > 0 {
		r.Fake.Screens[opts.Name] = slices.Clone(r.screens)
	} else if _, ok := r.Fake.Screens[opts.Name]; !ok {
		r.Fake.Screens[opts.Name] = []string{"❯ \n"}
	}
	return r.Fake.Run(opts)
}

func (r *recordingHC) Send(terminal, text string) error {
	r.sends = append(r.sends, text)
	if bp, ok := strings.CutPrefix(text, "Read "); ok {
		if bp, ok := strings.CutSuffix(bp, " and follow it."); ok {
			r.briefPath = bp
			r.outPath = filepath.Join(filepath.Dir(bp), "out.md")
			if data, err := os.ReadFile(bp); err == nil {
				r.briefText = string(data)
			}
			if r.writeOut != "" {
				tmp := r.outPath + ".tmp"
				if err := os.WriteFile(tmp, []byte(r.writeOut), 0o644); err != nil {
					return err
				}
				if err := os.Rename(tmp, r.outPath); err != nil {
					return err
				}
			}
		}
	}
	if !r.liveAfter {
		// Leave live unless caller configured exit.
	}
	return r.Fake.Send(terminal, text)
}

func TestDecideCallArgs(t *testing.T) {
	role := filepath.Join(t.TempDir(), "coordinator.md")
	roleText := "FORGE MODE: on\nRole text for the coordinator."
	if err := os.WriteFile(role, []byte(roleText), 0o644); err != nil {
		t.Fatal(err)
	}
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

	t.Run("default profile fallback via hc", func(t *testing.T) {
		clock := &fakeClock{now: time.Unix(1_700_000_000, 0)}
		fake := &hc.Fake{}
		client := &recordingHC{
			Fake:     fake,
			writeOut: "DECISION: stop\nREASON: test",
		}
		c := Coordinator{
			HC:        client,
			Model:     "sonnet-test",
			Effort:    "low",
			RoleFile:  role,
			Path:      "/custom/bin",
			Sleep:     clock.Sleep,
			Now:       clock.Now,
			TrustWait: 5 * time.Second,
		}
		d := c.Decide(context.Background(), in)
		if d.Kind != "stop" || d.Reason != "test" || d.Fallback {
			t.Fatalf("Decide() = %+v, want stop/test without fallback", d)
		}
		if len(client.runs) != 1 {
			t.Fatalf("Run count = %d, want 1", len(client.runs))
		}
		opts := client.runs[0]
		if opts.Cwd != "/run" {
			t.Errorf("Cwd = %q, want /run", opts.Cwd)
		}
		if opts.Label != "coord" {
			t.Errorf("Label = %q, want coord", opts.Label)
		}
		if !strings.HasPrefix(opts.Name, "f-coord-0-") {
			t.Errorf("Name = %q, want prefix f-coord-0-", opts.Name)
		}
		wantArgv := []string{
			"env", "PATH=/custom/bin",
			"claude", "--setting-sources", "user", "--permission-mode", "bypassPermissions",
			"--model", "sonnet-test", "--effort", "low",
		}
		if !slices.Equal(opts.Argv, wantArgv) {
			t.Errorf("Argv = %q, want %q", opts.Argv, wantArgv)
		}
		if len(client.sends) != 1 || client.sends[0] != "Read "+client.briefPath+" and follow it." {
			t.Errorf("Send calls = %q, want Read <briefPath> and follow it.", client.sends)
		}
		wantOutInstr := "Exception to the read-only rule: write your complete answer directly to " + client.outPath + " (do not edit any repository file or run any shell command)."
		for _, want := range []string{roleText, "Write the parser", "tests failed: boom", "Earlier hint text.", "Do T1.", wantOutInstr} {
			if !strings.Contains(client.briefText, want) {
				t.Errorf("brief.md lacks %q", want)
			}
		}
		if !slices.Contains(fake.Calls, "Kill "+opts.Name) {
			t.Errorf("Calls = %q, missing Kill %s", fake.Calls, opts.Name)
		}
	})

	t.Run("CoordArgs override vs fallback to Args", func(t *testing.T) {
		override := []string{"--safe-coord", "--read-only"}
		emptyOverride := []string{}
		cases := []struct {
			name     string
			path     string
			profile  rules.AgentProfile
			model    string
			effort   string
			wantArgv []string
		}{
			{
				name: "falls back to Args when CoordArgs is nil",
				path: "/custom/bin",
				profile: rules.AgentProfile{
					Command:    "agy",
					Args:       []string{"--dangerously-skip-permissions"},
					ModelFlag:  "--model",
					EffortFlag: "--effort",
				},
				model:    "m1",
				effort:   "high",
				wantArgv: []string{"env", "PATH=/custom/bin", "agy", "--dangerously-skip-permissions", "--model", "m1", "--effort", "high"},
			},
			{
				name: "uses CoordArgs when set",
				path: "/custom/bin",
				profile: rules.AgentProfile{
					Command:    "agy",
					Args:       []string{"--dangerously-skip-permissions"},
					CoordArgs:  &override,
					ModelFlag:  "--model",
					EffortFlag: "--effort",
				},
				model:    "m1",
				effort:   "high",
				wantArgv: []string{"env", "PATH=/custom/bin", "agy", "--safe-coord", "--read-only", "--model", "m1", "--effort", "high"},
			},
			{
				name: "empty CoordArgs overrides Args and empty Path omits env",
				path: "",
				profile: rules.AgentProfile{
					Command:   "custom-cli",
					Args:      []string{"--full-auto"},
					CoordArgs: &emptyOverride,
				},
				wantArgv: []string{"custom-cli"},
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				clock := &fakeClock{now: time.Unix(1_700_000_000, 0)}
				fake := &hc.Fake{}
				client := &recordingHC{
					Fake:     fake,
					writeOut: "DECISION: stop\nREASON: ok",
				}
				c := Coordinator{
					HC:        client,
					Profile:   tc.profile,
					Model:     tc.model,
					Effort:    tc.effort,
					Path:      tc.path,
					Sleep:     clock.Sleep,
					Now:       clock.Now,
					TrustWait: 5 * time.Second,
				}
				d := c.Decide(context.Background(), FailureInput{RunDir: "/run", Error: "err"})
				if d.Kind != "stop" || d.Fallback {
					t.Fatalf("Decide() = %+v, want stop without fallback", d)
				}
				if got := client.runs[0].Argv; !slices.Equal(got, tc.wantArgv) {
					t.Errorf("Argv = %q, want %q", got, tc.wantArgv)
				}
				if !slices.Contains(fake.Calls, "Kill "+client.runs[0].Name) {
					t.Errorf("missing Kill call in %q", fake.Calls)
				}
			})
		}
	})

	t.Run("answers trust prompt before sending brief", func(t *testing.T) {
		clock := &fakeClock{now: time.Unix(1_700_000_000, 0)}
		fake := &hc.Fake{}
		client := &recordingHC{
			Fake:     fake,
			screens:  []string{"Do you trust the files in this folder?\n ❯ No, exit\n   Yes, I trust this folder\n", "❯ \n"},
			writeOut: "DECISION: stop\nREASON: trusted",
		}
		c := Coordinator{
			HC:        client,
			Sleep:     clock.Sleep,
			Now:       clock.Now,
			TrustWait: 5 * time.Second,
		}
		d := c.Decide(context.Background(), in)
		if d.Kind != "stop" || d.Reason != "trusted" {
			t.Fatalf("Decide() = %+v, want stop/trusted", d)
		}
		term := client.runs[0].Name
		wantKeys := "Keys " + term + " down enter"
		if !slices.Contains(fake.Calls, wantKeys) {
			t.Errorf("Calls = %q, missing %q", fake.Calls, wantKeys)
		}
	})

	t.Run("answers trust prompt with enter when yes precedes no", func(t *testing.T) {
		clock := &fakeClock{now: time.Unix(1_700_000_000, 0)}
		fake := &hc.Fake{}
		client := &recordingHC{
			Fake:     fake,
			screens:  []string{"Yes, I trust this folder\nNo, exit\n", "❯ \n"},
			writeOut: "DECISION: stop\nREASON: trusted",
		}
		c := Coordinator{
			HC:        client,
			Sleep:     clock.Sleep,
			Now:       clock.Now,
			TrustWait: 5 * time.Second,
		}
		d := c.Decide(context.Background(), in)
		if d.Kind != "stop" || d.Reason != "trusted" {
			t.Fatalf("Decide() = %+v, want stop/trusted", d)
		}
		term := client.runs[0].Name
		wantKeys := "Keys " + term + " enter"
		if !slices.Contains(fake.Calls, wantKeys) {
			t.Errorf("Calls = %q, missing %q", fake.Calls, wantKeys)
		}
		badKeys := "Keys " + term + " down enter"
		if slices.Contains(fake.Calls, badKeys) {
			t.Errorf("Calls = %q, unexpected %q", fake.Calls, badKeys)
		}
	})

	t.Run("stuck dialog returns error without sending brief", func(t *testing.T) {
		clock := &fakeClock{now: time.Unix(1_700_000_000, 0)}
		fake := &hc.Fake{}
		client := &recordingHC{
			Fake:     fake,
			screens:  []string{"Do you trust the files in this folder?\n"},
			writeOut: "DECISION: stop\nREASON: should not run",
		}
		c := Coordinator{
			HC:        client,
			Sleep:     clock.Sleep,
			Now:       clock.Now,
			TrustWait: 5 * time.Second,
		}
		_, err := c.callHC(context.Background(), "/run", "prompt")
		if err == nil || !strings.Contains(err.Error(), "coordinator start dialog not answered") {
			t.Fatalf("callHC() err = %v, want coordinator start dialog not answered", err)
		}
		if len(client.sends) != 0 {
			t.Errorf("stuck dialog sent brief: %v", client.sends)
		}
		if !slices.Contains(fake.Calls, "Kill "+client.runs[0].Name) {
			t.Errorf("Calls = %q, missing Kill", fake.Calls)
		}
	})

	t.Run("angle bracket prompt is recognized as ready", func(t *testing.T) {
		clock := &fakeClock{now: time.Unix(1_700_000_000, 0)}
		fake := &hc.Fake{}
		client := &recordingHC{
			Fake:     fake,
			screens:  []string{"Trust this directory?\n", "> \n"},
			writeOut: "DECISION: stop\nREASON: ready",
		}
		c := Coordinator{
			HC:        client,
			Sleep:     clock.Sleep,
			Now:       clock.Now,
			TrustWait: 5 * time.Second,
		}
		d := c.Decide(context.Background(), in)
		if d.Kind != "stop" || d.Reason != "ready" || d.Fallback {
			t.Fatalf("Decide() = %+v, want stop/ready without fallback", d)
		}
		term := client.runs[0].Name
		if wantKeys := "Keys " + term + " enter"; !slices.Contains(fake.Calls, wantKeys) {
			t.Errorf("Calls = %q, missing %q", fake.Calls, wantKeys)
		}
		if len(client.sends) != 1 {
			t.Errorf("Send count = %d, want 1", len(client.sends))
		}
	})

	t.Run("terminal exit without output falls back", func(t *testing.T) {
		clock := &fakeClock{now: time.Unix(1_700_000_000, 0)}
		fake := &hc.Fake{}
		client := &recordingHC{
			Fake: fake,
		}
		// Override Infos so IsLive returns false once polling starts.
		c := Coordinator{
			HC: &exitAfterSendHC{recordingHC: client},
			Sleep: func(d time.Duration) {
				clock.Sleep(d)
			},
			Now:       clock.Now,
			TrustWait: time.Second,
		}
		d := c.Decide(context.Background(), in)
		if !d.Fallback || d.Kind != "retry" {
			t.Fatalf("Decide() = %+v, want fallback retry", d)
		}
		if !slices.Contains(fake.Calls, "Kill "+client.runs[0].Name) {
			t.Errorf("Calls = %q, missing Kill", fake.Calls)
		}
	})

	t.Run("Exec path prepends role file and passes CoordArgsFor", func(t *testing.T) {
		f := &fakeExec{out: "DECISION: stop\nREASON: test"}
		coordArgs := []string{"--coord-only"}
		c := Coordinator{
			Exec:     f.run,
			Model:    "sonnet-test",
			Effort:   "low",
			RoleFile: role,
			Profile: rules.AgentProfile{
				Command:    "claude",
				Args:       []string{"--ignored"},
				CoordArgs:  &coordArgs,
				ModelFlag:  "--model",
				EffortFlag: "--effort",
			},
		}
		d := c.Decide(context.Background(), in)
		if d.Kind != "stop" || d.Reason != "test" {
			t.Fatalf("Decide() = %+v, want stop/test", d)
		}
		wantArgs := []string{"--coord-only", "--model", "sonnet-test", "--effort", "low"}
		if !slices.Equal(f.args, wantArgs) {
			t.Errorf("args = %q, want %q", f.args, wantArgs)
		}
		if f.cwd != "/run" {
			t.Errorf("cwd = %q, want /run", f.cwd)
		}
		for _, want := range []string{roleText, "Write the parser", "tests failed: boom", "Earlier hint text.", "Do T1."} {
			if !strings.Contains(f.stdin, want) {
				t.Errorf("prompt on stdin lacks %q", want)
			}
		}
	})
}

type exitAfterSendHC struct {
	*recordingHC
}

func (e *exitAfterSendHC) Send(terminal, text string) error {
	err := e.recordingHC.Send(terminal, text)
	code := 1
	e.Fake.Infos[terminal] = hc.Info{State: "exited", ExitCode: &code}
	return err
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

// TestCommandPromptTestRunsOnlyListedFiles checks that the test prompt asks for the listed test files only.
func TestCommandPromptTestRunsOnlyListedFiles(t *testing.T) {
	p := commandPrompt(CommandInput{Kind: "test", Repo: "app", Worktree: "/ws/app", Changed: []string{"src/a.test.ts"}})
	for _, want := range []string{"Task: choose the test command.", "Never a tool that finds more tests from a source file", "- src/a.test.ts"} {
		if !strings.Contains(p, want) {
			t.Errorf("test prompt has no %q", want)
		}
	}
	if strings.Contains(p, "vitest related --run <changed") {
		t.Error("test prompt gives a vitest related example")
	}
}

// TestStopPromptOfAFailure checks that a failure that stays after the fixes gets its own rules: the rules for a review
// result would send the hint to the wrong node.
func TestStopPromptOfAFailure(t *testing.T) {
	in := StopInput{Node: "checks", About: "stop the round, because: the checks of app still fail after 2 fixes"}
	const failure, result = "whether the fix node tries once more", "a review that reports a change of a commit"
	if p := stopPrompt(in); strings.Contains(p, failure) || !strings.Contains(p, result) {
		t.Errorf("the prompt of a result has the wrong rules:\n%s", p)
	}
	in.Failure = true
	p := stopPrompt(in)
	if !strings.Contains(p, failure) || strings.Contains(p, result) {
		t.Errorf("the prompt of a failure has the wrong rules:\n%s", p)
	}
	if !strings.Contains(p, "DECISION: ") {
		t.Errorf("the prompt has no answer format:\n%s", p)
	}
}

// TestCommandPromptOfTheChecks checks that the lint and the type check each get their own question, and that neither
// gets the rules for a test command, which ask for the changed files only.
func TestCommandPromptOfTheChecks(t *testing.T) {
	for kind, task := range map[string]string{"lint": "choose the lint command", "typecheck": "choose the type check command"} {
		p := commandPrompt(CommandInput{Kind: kind, Repo: "app", Worktree: "/ws/app"})
		for _, want := range []string{task, "It runs on the whole repo", "The command must not change a file", "COMMAND: <the command, or none>"} {
			if !strings.Contains(p, want) {
				t.Errorf("%s prompt has no %q:\n%s", kind, want, p)
			}
		}
		if strings.Contains(p, "choose the test command") || strings.Contains(p, "choose the setup command") {
			t.Errorf("%s prompt has the rules of another command:\n%s", kind, p)
		}
	}
}
