package agent

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"forge/internal/hc"
	"forge/internal/rules"
	"forge/internal/store"
)

// fakeClock is a clock that moves only when something sleeps.
type fakeClock struct {
	now time.Time
}

// Now returns the fake time.
func (c *fakeClock) Now() time.Time { return c.now }

// Sleep moves the fake time forward.
func (c *fakeClock) Sleep(d time.Duration) { c.now = c.now.Add(d) }

// recordingClient keeps the RunOptions of each Run call, because hc.Fake does not record argv.
type recordingClient struct {
	*hc.Fake
	runs []hc.RunOptions
}

// Run records the options and then answers like hc.Fake.
func (c *recordingClient) Run(opts hc.RunOptions) (string, map[string]any, error) {
	c.runs = append(c.runs, opts)
	return c.Fake.Run(opts)
}

// writeTest writes a file for a test and fails the test on error.
func writeTest(t *testing.T, path, text string) {
	t.Helper()
	if err := writeFile(path, []byte(text)); err != nil {
		t.Fatal(err)
	}
}

// newHome returns a forge home with the role texts, models, deny floor, and SOURCES file.
func newHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	writeTest(t, filepath.Join(home, "roles", "_common.md"), "COMMON\n")
	writeTest(t, filepath.Join(home, "roles", "code.md"), "CODE\n")
	writeTest(t, filepath.Join(home, "roles", "_bare.md"), "BARE\n")
	writeTest(t, filepath.Join(home, "roles", "laws.md"), "LAWS\n")
	writeTest(t, filepath.Join(home, "models.json"), `{"default":{"model":"sonnet"},"roles":{"laws":{"model":"opus","effort":"high"},"proof":{"effort":"low"}}}`)
	writeTest(t, filepath.Join(home, "deny-floor.json"), `{"permissions":{"deny":["Bash(rm -rf:*)"]}}`)
	writeTest(t, filepath.Join(home, "SOURCES.md"), "# SOURCES\n")
	return home
}

// fixture bundles the fake client, the fake clock, and the starter of one test.
type fixture struct {
	run     store.Run
	cwd     string
	home    string
	fake    *hc.Fake
	client  *recordingClient
	clock   *fakeClock
	starter Starter
}

// newFixture builds a test setup where the terminal of node n1, try 1, shows a ready screen.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	fake := &hc.Fake{
		Screens: map[string][]string{},
		Infos:   map[string]hc.Info{},
		Errs:    map[string]error{},
	}
	client := &recordingClient{Fake: fake}
	clock := &fakeClock{now: time.Unix(1_700_000_000, 0)}
	run := store.Run{ID: "r1", Main: t.TempDir(), Worktree: t.TempDir(), Dir: t.TempDir()}
	home := newHome(t)
	f := &fixture{
		run:    run,
		cwd:    t.TempDir(),
		home:   home,
		fake:   fake,
		client: client,
		clock:  clock,
		starter: Starter{
			HC:          client,
			Home:        home,
			Sleep:       clock.Sleep,
			Now:         clock.Now,
			LoginPath:   func() []string { return nil },
			MCPRegistry: filepath.Join(home, "mcp-servers.json"),
			TrustWait:   10 * time.Second,
		},
	}
	fake.Screens[hc.TerminalName("r1", 1, "n1", 1)] = []string{"❯ \n"}
	return f
}

// spec returns the spec of node n1, try 1, for the given role.
func (f *fixture) spec(role string) Spec {
	return Spec{Run: f.run, Round: 1, Node: "n1", Try: 1, Role: role, Cwd: f.cwd, Task: "Do the thing carefully for the test run"}
}

// keysCalls returns the Keys calls that the fake recorded, in order.
func keysCalls(calls []string) []string {
	var out []string
	for _, c := range calls {
		if strings.HasPrefix(c, "Keys ") {
			out = append(out, c)
		}
	}
	return out
}

// sendCalls returns the Send calls that the fake recorded, in order.
func sendCalls(calls []string) []string {
	var out []string
	for _, c := range calls {
		if strings.HasPrefix(c, "Send ") {
			out = append(out, c)
		}
	}
	return out
}

// TestStartArgvAndAgentProfiles checks the agnostic env wrapper and profile args for claude and agy from agents.json.
func TestStartArgvAndAgentProfiles(t *testing.T) {
	agentsJSON := `{
  "agents": {
    "claude": {
      "command": "claude",
      "args": ["--setting-sources", "user", "--permission-mode", "bypassPermissions"],
      "modelFlag": "--model",
      "effortFlag": "--effort"
    },
    "agy": {
      "command": "agy",
      "args": ["--dangerously-skip-permissions"],
      "modelFlag": "--model",
      "effortFlag": "--effort"
    }
  },
  "default": "claude",
  "roles": {
    "laws": "agy",
    "review": "agy"
  }
}`
	tests := []struct {
		name      string
		role      string
		modelRole string
		wantAgent string
		wantCmd   string
		wantArgs  []string
	}{
		{
			name:      "claude default profile",
			role:      "code",
			wantAgent: "claude",
			wantCmd:   "claude",
			wantArgs:  []string{"--setting-sources", "user", "--permission-mode", "bypassPermissions", "--model", "sonnet"},
		},
		{
			name:      "agy profile without effort",
			role:      "review",
			wantAgent: "agy",
			wantCmd:   "agy",
			wantArgs:  []string{"--dangerously-skip-permissions", "--model", "sonnet"},
		},
		{
			name:      "agy profile with effort",
			role:      "laws",
			wantAgent: "agy",
			wantCmd:   "agy",
			wantArgs:  []string{"--dangerously-skip-permissions", "--model", "opus", "--effort", "high"},
		},
		{
			name:      "modelRole selects both agent profile and model/effort",
			role:      "code",
			modelRole: "laws",
			wantAgent: "agy",
			wantCmd:   "agy",
			wantArgs:  []string{"--dangerously-skip-permissions", "--model", "opus", "--effort", "high"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			writeTest(t, filepath.Join(f.home, rules.AgentsFileName), agentsJSON)
			writeTest(t, filepath.Join(f.home, "roles", tt.role+".md"), "ROLE\n")
			sp := f.spec(tt.role)
			sp.ModelRole = tt.modelRole

			started, err := f.starter.Start(sp)
			if err != nil {
				t.Fatalf("Start: %v", err)
			}
			if f.client.runs[0].Detached {
				t.Fatal("Detached = true, want false")
			}
			argv := f.client.runs[0].Argv
			wantPrefix := []string{
				"env",
				"FORGE_RUN=" + f.run.Dir,
				"FORGE_NODE=n1-t1",
				"PATH=" + rules.AgentPath(f.starter.LoginPath),
				tt.wantCmd,
			}
			wantArgv := append(wantPrefix, tt.wantArgs...)
			if !slices.Equal(argv, wantArgv) {
				t.Fatalf("argv = %v, want %v", argv, wantArgv)
			}
			for _, forbidden := range []string{"--disallowedTools", "--settings", "--mcp-config", "--append-system-prompt-file", "--safe-mode"} {
				if slices.Contains(argv, forbidden) {
					t.Errorf("argv unexpectedly contains Claude-specific flag %q: %v", forbidden, argv)
				}
			}
			if tt.wantAgent == "agy" && slices.Contains(argv, "--setting-sources") {
				t.Errorf("agy argv unexpectedly contains --setting-sources: %v", argv)
			}

			recData, err := os.ReadFile(filepath.Join(f.run.SpawnDir(1), "n1-t1.json"))
			if err != nil {
				t.Fatal(err)
			}
			var rec record
			if err := json.Unmarshal(recData, &rec); err != nil {
				t.Fatalf("spawn record is not JSON: %v", err)
			}
			if rec.Agent != tt.wantAgent {
				t.Errorf("record.Agent = %q, want %q", rec.Agent, tt.wantAgent)
			}
			if rec.Terminal != started.Terminal {
				t.Errorf("record.Terminal = %q, want %q", rec.Terminal, started.Terminal)
			}
		})
	}
}

// TestBriefFileAndSend checks that Start writes <node>-t<try>-brief.md with role prompt,
// Forge Rules (deny rules + extra dirs), and task + output path, keeps TaskPath, and sends Read <briefPath>.
func TestBriefFileAndSend(t *testing.T) {
	f := newFixture(t)
	extra := t.TempDir()
	sp := f.spec("code")
	sp.ExtraDirs = []string{extra}

	if _, err := f.starter.Start(sp); err != nil {
		t.Fatalf("Start: %v", err)
	}

	briefPath := filepath.Join(f.run.SpawnDir(1), "n1-t1-brief.md")
	data, err := os.ReadFile(briefPath)
	if err != nil {
		t.Fatalf("read brief file: %v", err)
	}
	brief := string(data)

	for _, want := range []string{
		"COMMON\n\n---\n\nCODE",
		"## Forge Rules",
		"- Bash(rm -rf:*)",
		"- Bash(rtk rm -rf:*)",
		"- Bash(rtk proxy rm -rf:*)",
		"- AskUserQuestion",
		"- " + f.run.Dir,
		"- " + f.run.RoundDir(1),
		"- " + extra,
		"Do the thing carefully for the test run",
		"forge: run r1, round 1, node n1, try 1.",
		"Write your full output to " + f.run.OutPath(1, "n1") + ".",
	} {
		if !strings.Contains(brief, want) {
			t.Errorf("brief missing %q\n--- brief ---\n%s", want, brief)
		}
	}

	savedTask, err := os.ReadFile(f.run.TaskPath(1, "n1", 1))
	if err != nil {
		t.Fatalf("read task file: %v", err)
	}
	if string(savedTask) != taskText(sp) {
		t.Errorf("saved task = %q, want %q", string(savedTask), taskText(sp))
	}

	name := hc.TerminalName("r1", 1, "n1", 1)
	wantSend := "Send " + name + " Read " + briefPath + " and follow it."
	sends := sendCalls(f.fake.Calls)
	if !slices.Equal(sends, []string{wantSend}) {
		t.Errorf("sends = %v, want [%q]", sends, wantSend)
	}
}

// TestPromptText checks the order of the prompt parts, the separator, and the error for a missing role file.
func TestPromptText(t *testing.T) {
	f := newFixture(t)
	got, err := f.starter.promptText("code")
	if err != nil {
		t.Fatalf("promptText: %v", err)
	}
	if want := "COMMON\n\n---\n\nCODE\n"; got != want {
		t.Errorf("prompt = %q, want %q", got, want)
	}
	if _, err := f.starter.promptText("nope"); err == nil {
		t.Error("a missing role file gave no error")
	}
}

// TestPromptTextBareRole checks that a bare role gets roles/_bare.md between the common and the role text,
// and that a bare role with no _bare.md is an error.
func TestPromptTextBareRole(t *testing.T) {
	f := newFixture(t)
	got, err := f.starter.promptText("laws")
	if err != nil {
		t.Fatalf("promptText: %v", err)
	}
	if want := "COMMON\n\n---\n\nBARE\n\n---\n\nLAWS\n"; got != want {
		t.Errorf("prompt = %q, want %q", got, want)
	}
	if err := os.Remove(filepath.Join(f.home, "roles", "_bare.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := f.starter.promptText("laws"); err == nil {
		t.Error("a bare role with no _bare.md gave no error")
	}
}

// TestTaskNamesReferencesIndex checks that the task names refs/INDEX.md only when the run has references.
func TestTaskNamesReferencesIndex(t *testing.T) {
	f := newFixture(t)
	if strings.Contains(taskText(f.spec("code")), "References for this run") {
		t.Fatal("task names references before any exist")
	}
	dir := filepath.Join(f.run.Dir, "refs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	index := filepath.Join(dir, "INDEX.md")
	if err := os.WriteFile(index, []byte("# References\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	want := "References for this run: " + index + " (read it first; open only the references you need).\nWrite your full output to "
	if task := taskText(f.spec("code")); !strings.Contains(task, want) {
		t.Errorf("task lacks the references line before the output line:\n%s", task)
	}
}

// TestWaitReadyAndAcceptTrust checks generic trust dialogs, ready screen prompts, and hc.Get status readiness.
func TestWaitReadyAndAcceptTrust(t *testing.T) {
	ready := "❯ \n"
	tests := []struct {
		name        string
		screens     []string
		info        hc.Info
		wantKeys    []string
		wantTrusted bool
		wantStuck   bool
	}{
		{
			name:        "do you trust the files in this folder gets enter",
			screens:     []string{"Do you trust the files in this folder?\n", ready},
			wantKeys:    []string{"Keys t enter"},
			wantTrusted: true,
		},
		{
			name:        "yes i trust this folder gets down enter",
			screens:     []string{"No, exit\nYes, I trust this folder\n", ready},
			wantKeys:    []string{"Keys t down enter"},
			wantTrusted: true,
		},
		{
			name:        "yes i trust this folder before no exit gets enter",
			screens:     []string{"Yes, I trust this folder\nNo, exit\n", ready},
			wantKeys:    []string{"Keys t enter"},
			wantTrusted: true,
		},
		{
			name:        "trust this directory gets enter",
			screens:     []string{"Trust this directory?\n", "> \n"},
			wantKeys:    []string{"Keys t enter"},
			wantTrusted: true,
		},
		{
			name:        "is this a project you created or one you trust gets enter",
			screens:     []string{"Is this a project you created or one you trust?\n", ready},
			wantKeys:    []string{"Keys t enter"},
			wantTrusted: true,
		},
		{
			name:     "yes i accept gets down enter",
			screens:  []string{"Yes, I accept\n", ready},
			wantKeys: []string{"Keys t down enter"},
		},
		{
			name:     "adding a new directory gets down enter",
			screens:  []string{"Adding a new directory:\n/tmp/dir\n", ready},
			wantKeys: []string{"Keys t down enter"},
		},
		{
			name:     "CLAUDE.md import gets enter",
			screens:  []string{"Allow external CLAUDE.md file imports\n", ready},
			wantKeys: []string{"Keys t enter"},
		},
		{
			name:    "angle bracket prompt ends the wait with no key",
			screens: []string{"> \n"},
		},
		{
			name:    "esc to interrupt ends the wait with no key",
			screens: []string{"Working (esc to interrupt)\n"},
		},
		{
			name:    "record symbol ends the wait with no key",
			screens: []string{"⏺ Ready\n"},
		},
		{
			name:    "hc get status idle ends the wait with no key",
			screens: []string{"Starting...\n"},
			info:    hc.Info{State: "live", Status: "idle"},
		},
		{
			name:    "hc get status done ends the wait with no key",
			screens: []string{"Starting...\n"},
			info:    hc.Info{State: "live", Status: "done"},
		},
		{
			name:      "dialog that never goes away is stuck after the wait",
			screens:   []string{"No, exit\n"},
			wantStuck: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			f.fake.Screens["t"] = tt.screens
			f.fake.Infos["t"] = tt.info
			got := f.starter.waitReadyAndAcceptTrust("t")
			if got.trusted != tt.wantTrusted || got.stuck != tt.wantStuck {
				t.Fatalf("trusted=%v stuck=%v, want trusted=%v stuck=%v", got.trusted, got.stuck, tt.wantTrusted, tt.wantStuck)
			}
			keys := keysCalls(f.fake.Calls)
			if !slices.Equal(keys, tt.wantKeys) {
				t.Errorf("keys = %v, want %v", keys, tt.wantKeys)
			}
		})
	}
}

// TestAcceptTrustAllowedDirs checks that AcceptTrust still honors the allowed folder list for Adding a new directory.
func TestAcceptTrustAllowedDirs(t *testing.T) {
	allowed := t.TempDir()
	other := t.TempDir()

	f1 := newFixture(t)
	f1.fake.Screens["t"] = []string{"Adding a new directory:\n" + allowed + "\n", "Yes, I trust this folder\n", "Yes, I trust this folder\n", "❯ \n"}
	if !f1.starter.AcceptTrust("t", []string{allowed}) {
		t.Fatal("AcceptTrust = false for allowed dir + trust folder, want true")
	}

	f2 := newFixture(t)
	f2.fake.Screens["t"] = []string{"Adding a new directory:\n" + other + "\n"}
	if f2.starter.AcceptTrust("t", []string{allowed}) {
		t.Fatal("AcceptTrust = true for disallowed dir, want false")
	}
	if len(keysCalls(f2.fake.Calls)) != 0 {
		t.Errorf("disallowed dir got keys %v, want none", keysCalls(f2.fake.Calls))
	}

	f3 := newFixture(t)
	f3.fake.Screens["t"] = []string{"Adding a new directory: " + allowed + "\n"}
	res := waitTrustReady(f3.client, "t", []string{allowed}, f3.starter.TrustWait, f3.clock.Sleep, f3.clock.Now)
	if !res.stuck || res.trusted {
		t.Fatalf("wrapped Adding a new directory: stuck=%v trusted=%v, want stuck=true trusted=false", res.stuck, res.trusted)
	}
	if len(keysCalls(f3.fake.Calls)) != 0 {
		t.Errorf("wrapped Adding a new directory got keys %v, want none", keysCalls(f3.fake.Calls))
	}
}

// TestWaitAndSend checks that WaitAndSend accepts trust then sends the prompt, and skips sending when stuck.
func TestWaitAndSend(t *testing.T) {
	t.Run("accepts trust and sends prompt", func(t *testing.T) {
		f := newFixture(t)
		f.fake.Screens["t"] = []string{"Do you trust the files in this folder?\n", "> \n"}
		trusted, stuck, _, err := WaitAndSend(f.client, "t", "Read /tmp/brief.md and follow it.", f.starter.TrustWait, f.clock.Sleep, f.clock.Now)
		if err != nil {
			t.Fatalf("WaitAndSend: %v", err)
		}
		if !trusted || stuck {
			t.Fatalf("trusted=%v stuck=%v, want true/false", trusted, stuck)
		}
		if got := sendCalls(f.fake.Calls); !slices.Equal(got, []string{"Send t Read /tmp/brief.md and follow it."}) {
			t.Errorf("sends = %v", got)
		}
	})
	t.Run("stuck dialog does not send prompt", func(t *testing.T) {
		f := newFixture(t)
		f.fake.Screens["t"] = []string{"Yes, I accept\n"}
		_, stuck, _, err := WaitAndSend(f.client, "t", "Read /tmp/brief.md and follow it.", f.starter.TrustWait, f.clock.Sleep, f.clock.Now)
		if err != nil {
			t.Fatalf("WaitAndSend: %v", err)
		}
		if !stuck {
			t.Fatal("stuck = false, want true")
		}
		if got := sendCalls(f.fake.Calls); len(got) != 0 {
			t.Errorf("stuck dialog sent prompt: %v", got)
		}
	})
}

// TestCloseSavesAndKills checks that a live terminal is saved and killed, and that a gone one is not touched.
func TestCloseSavesAndKills(t *testing.T) {
	t.Run("live terminal is saved then killed", func(t *testing.T) {
		f := newFixture(t)
		f.fake.Infos["t1"] = hc.Info{State: "live"}
		f.fake.Screens["t1"] = []string{"screen text"}
		if err := f.starter.Close(f.run, 1, "n1", 1, "t1"); err != nil {
			t.Fatalf("Close: %v", err)
		}
		if !slices.Contains(f.fake.Calls, "Kill t1") {
			t.Error("live terminal was not killed")
		}
		files, _ := filepath.Glob(filepath.Join(f.run.SpawnDir(1), "n1-t1-*.screen.txt"))
		if len(files) != 1 {
			t.Fatalf("screen files = %v, want one", files)
		}
		text, _ := os.ReadFile(files[0])
		if string(text) != "screen text\n" {
			t.Errorf("saved screen = %q", text)
		}
	})
	t.Run("gone terminal is not an error and is not touched", func(t *testing.T) {
		f := newFixture(t)
		if err := f.starter.Close(f.run, 1, "n1", 1, "t1"); err != nil {
			t.Fatalf("Close: %v", err)
		}
		for _, c := range f.fake.Calls {
			if strings.HasPrefix(c, "Kill ") || strings.HasPrefix(c, "Read ") {
				t.Errorf("gone terminal got call %q", c)
			}
		}
	})
}

// TestArchiveOutput checks that the output file moves to its try name, and that a missing file is not an error.
func TestArchiveOutput(t *testing.T) {
	run := store.Run{Dir: t.TempDir()}
	writeTest(t, run.OutPath(1, "n1"), "output")
	if err := ArchiveOutput(run, 1, "n1", 2); err != nil {
		t.Fatalf("ArchiveOutput: %v", err)
	}
	if _, err := os.Stat(run.OutPath(1, "n1")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("output file still there: %v", err)
	}
	if _, err := os.Stat(run.OutTryPath(1, "n1", 2)); err != nil {
		t.Errorf("archived file missing: %v", err)
	}
	if err := ArchiveOutput(run, 1, "n1", 3); err != nil {
		t.Errorf("missing output gave error: %v", err)
	}
}

// TestNudgeTexts checks the reminder text of a normal node and of a proof node.
func TestNudgeTexts(t *testing.T) {
	tests := []struct {
		name  string
		proof bool
		want  string
	}{
		{
			name: "normal node",
			want: "Send t forge: your output file out/n1.md is missing or has no STATUS: line. Write it now, with your result, a SUMMARY: line, and STATUS: done or STATUS: failed: <reason> as the last line.",
		},
		{
			name:  "proof node",
			proof: true,
			want:  "Send t forge: your result file out/n1.md is missing or has no VERDICT: line. Write it now, with VERDICT:, MUTATION:, the sections, a SUMMARY: line, and STATUS: done as the last line.",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			if err := f.starter.Nudge("t", "out/n1.md", tt.proof); err != nil {
				t.Fatalf("Nudge: %v", err)
			}
			if got := f.fake.Calls[len(f.fake.Calls)-1]; got != tt.want {
				t.Errorf("nudge = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestSourceDirsInBrief checks that an explore agent gets an existing read folder of SOURCES.md in its brief file,
// and a code agent does not.
func TestSourceDirsInBrief(t *testing.T) {
	plans := t.TempDir()
	missing := filepath.Join(plans, "missing")
	sources := "## explore\n- read: " + plans + "\n- read: " + missing + "\n"

	explore := newFixture(t)
	writeTest(t, filepath.Join(explore.home, "roles", "explore.md"), "EXPLORE\n")
	writeTest(t, filepath.Join(explore.home, "SOURCES.md"), sources)
	if _, err := explore.starter.Start(explore.spec("explore")); err != nil {
		t.Fatalf("Start explore: %v", err)
	}
	exploreBrief, err := os.ReadFile(filepath.Join(explore.run.SpawnDir(1), "n1-t1-brief.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(exploreBrief), plans) {
		t.Errorf("explore brief lacks source dir %q:\n%s", plans, exploreBrief)
	}
	if strings.Contains(string(exploreBrief), missing) {
		t.Errorf("explore brief has missing dir %q:\n%s", missing, exploreBrief)
	}
	if slices.Contains(explore.client.runs[0].Argv, plans) {
		t.Errorf("explore argv unexpectedly contains %q: %v", plans, explore.client.runs[0].Argv)
	}

	code := newFixture(t)
	writeTest(t, filepath.Join(code.home, "SOURCES.md"), sources)
	if _, err := code.starter.Start(code.spec("code")); err != nil {
		t.Fatalf("Start code: %v", err)
	}
	codeBrief, err := os.ReadFile(filepath.Join(code.run.SpawnDir(1), "n1-t1-brief.md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(codeBrief), plans) {
		t.Errorf("code brief has folder %q, want none", plans)
	}
}

// TestStartRunFails checks that a failed hc run gives the spawn error and starts no dialog answer.
func TestStartRunFails(t *testing.T) {
	f := newFixture(t)
	f.fake.Errs["Run"] = errors.New("boom")
	_, err := f.starter.Start(f.spec("code"))
	if err == nil || !strings.Contains(err.Error(), "spawn: hc run failed") {
		t.Fatalf("Start error = %v, want spawn: hc run failed", err)
	}
}

// TestStuckDialogClosesTerminal checks that a stuck dialog returns the spawn error and closes a live terminal.
func TestStuckDialogClosesTerminal(t *testing.T) {
	f := newFixture(t)
	name := hc.TerminalName("r1", 1, "n1", 1)
	f.fake.Infos[name] = hc.Info{State: "live"}
	f.fake.Screens[name] = []string{"Do you trust the files in this folder?\n"}
	_, err := f.starter.Start(f.spec("code"))
	if err == nil || !strings.Contains(err.Error(), "spawn: dialog not answered") {
		t.Fatalf("Start error = %v, want spawn: dialog not answered", err)
	}
	if !slices.Contains(f.fake.Calls, "Kill "+name) {
		t.Error("stuck terminal was not closed")
	}
}

// TestStartClosesTerminalWhenLaterStepFails checks that a step after a successful hc run closes the terminal
// before the error is returned, so no agent runs with no record.
func TestStartClosesTerminalWhenLaterStepFails(t *testing.T) {
	name := hc.TerminalName("r1", 1, "n1", 1)
	t.Run("record write fails", func(t *testing.T) {
		f := newFixture(t)
		f.fake.Infos[name] = hc.Info{State: "live"}
		// A folder at the record path makes the record write fail.
		if err := os.MkdirAll(filepath.Join(f.run.SpawnDir(1), "n1-t1.json"), 0o755); err != nil {
			t.Fatal(err)
		}
		_, err := f.starter.Start(f.spec("code"))
		if err == nil {
			t.Fatal("Start returned no error, want the record write error")
		}
		if !slices.Contains(f.fake.Calls, "Kill "+name) {
			t.Error("terminal was not closed after the record write failed")
		}
	})
	t.Run("brief send fails", func(t *testing.T) {
		f := newFixture(t)
		f.fake.Infos[name] = hc.Info{State: "live"}
		f.fake.Errs["Send"] = errors.New("boom")
		_, err := f.starter.Start(f.spec("code"))
		if err == nil || !strings.Contains(err.Error(), "boom") {
			t.Fatalf("Start error = %v, want the send error", err)
		}
		if !slices.Contains(f.fake.Calls, "Kill "+name) {
			t.Error("terminal was not closed after the brief send failed")
		}
	})
}
