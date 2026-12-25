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

// TestClaudeArgsOrder checks the flags and the task position for an MCP role, a role with no MCP,
// and a bare role that starts in safe mode.
func TestClaudeArgsOrder(t *testing.T) {
	tests := []struct {
		name string
		role string
		// modelRole is the row of the models file, when the node does not take the row of its role.
		modelRole  string
		wantStrict bool
		wantSafe   bool
		wantModel  string
		// wantEffort is the --effort value, or "" when the models file gives the role no effort: then no flag.
		wantEffort string
	}{
		{name: "MCP role loads the MCP servers", role: "code", wantStrict: false, wantSafe: false, wantModel: "sonnet"},
		{name: "role with no MCP runs strict", role: "review", wantStrict: true, wantSafe: false, wantModel: "sonnet"},
		{name: "laws starts in safe mode", role: "laws", wantStrict: true, wantSafe: true, wantModel: "opus", wantEffort: "high"},
		{name: "proof starts in safe mode", role: "proof", wantStrict: true, wantSafe: true, wantModel: "sonnet", wantEffort: "low"},
		{name: "commit starts in safe mode", role: "commit", wantStrict: true, wantSafe: true, wantModel: "sonnet"},
		{name: "a model role gives the model and the effort, and the role gives the rest", role: "code", modelRole: "laws", wantStrict: false, wantSafe: false, wantModel: "opus", wantEffort: "high"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			writeTest(t, filepath.Join(f.home, "roles", tt.role+".md"), "ROLE\n")
			spec := f.spec(tt.role)
			spec.ModelRole = tt.modelRole
			if _, err := f.starter.Start(spec); err != nil {
				t.Fatalf("Start: %v", err)
			}
			if f.client.runs[0].Detached {
				t.Fatal("Detached = true, want false")
			}
			argv := f.client.runs[0].Argv
			if argv[0] != "claude" {
				t.Fatalf("argv[0] = %q, want claude", argv[0])
			}
			first := "--setting-sources"
			if tt.wantSafe {
				first = "--safe-mode"
			}
			if got := slices.Contains(argv, "--safe-mode"); got != tt.wantSafe {
				t.Fatalf("--safe-mode present = %v, want %v", got, tt.wantSafe)
			}
			if got := slices.Contains(argv, "--setting-sources"); got == tt.wantSafe {
				t.Fatalf("--setting-sources present = %v, want %v", got, !tt.wantSafe)
			}
			order := []string{first, "--mcp-config", "--disallowedTools", "--add-dir", "--permission-mode", "--settings", "--append-system-prompt-file", "--model"}
			if got := slices.Contains(argv, "--strict-mcp-config"); got != tt.wantStrict {
				t.Fatalf("--strict-mcp-config present = %v, want %v", got, tt.wantStrict)
			}
			if tt.wantStrict {
				order = slices.Insert(order, 2, "--strict-mcp-config")
			}
			last := -1
			for _, flag := range order {
				idx := slices.Index(argv, flag)
				if idx <= last {
					t.Fatalf("flag %s at %d, want after %d in argv %v", flag, idx, last, argv)
				}
				last = idx
			}
			if got := argv[slices.Index(argv, "--model")+1]; got != tt.wantModel {
				t.Fatalf("model = %q, want %q", got, tt.wantModel)
			}
			at := slices.Index(argv, "--effort")
			switch {
			case tt.wantEffort == "" && at >= 0:
				t.Fatalf("argv has --effort %s, and the models file gives the role %s no effort", argv[at+1], tt.role)
			case tt.wantEffort != "" && (at < 0 || argv[at+1] != tt.wantEffort):
				t.Fatalf("argv = %v, want --effort %s", argv, tt.wantEffort)
			}
			if got := argv[len(argv)-1]; !strings.HasPrefix(got, "Do the thing carefully") {
				t.Fatalf("last argv item = %q, want the task", got)
			}
		})
	}
}

// TestSettingsFile checks the env keys, the floor rule and its rtk forms, and the AskUserQuestion deny.
func TestSettingsFile(t *testing.T) {
	f := newFixture(t)
	if _, err := f.starter.Start(f.spec("code")); err != nil {
		t.Fatalf("Start: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(f.run.SpawnDir(1), "n1-t1-settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var got settingsFile
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("settings is not JSON: %v", err)
	}
	if got.Env["FORGE_RUN"] != f.run.Dir {
		t.Errorf("FORGE_RUN = %q, want %q", got.Env["FORGE_RUN"], f.run.Dir)
	}
	if got.Env["FORGE_NODE"] != "n1-t1" {
		t.Errorf("FORGE_NODE = %q, want n1-t1", got.Env["FORGE_NODE"])
	}
	if got.Env["PATH"] == "" {
		t.Error("PATH is empty")
	}
	for _, rule := range []string{"Bash(rm -rf:*)", "Bash(rtk rm -rf:*)", "Bash(rtk proxy rm -rf:*)", "AskUserQuestion"} {
		if !slices.Contains(got.Permissions.Deny, rule) {
			t.Errorf("deny list has no %q", rule)
		}
	}
	if !got.EnableAllProjectMcpServers {
		t.Error("enableAllProjectMcpServers = false for an MCP role, want true")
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

// TestTaskText checks that the task ends with the output path line and is saved at the task path.
func TestTaskText(t *testing.T) {
	f := newFixture(t)
	if _, err := f.starter.Start(f.spec("code")); err != nil {
		t.Fatalf("Start: %v", err)
	}
	argv := f.client.runs[0].Argv
	task := argv[len(argv)-1]
	wantEnd := "Write your full output to " + f.run.OutPath(1, "n1") + "."
	if !strings.HasSuffix(task, wantEnd) {
		t.Errorf("task does not end with %q: %q", wantEnd, task)
	}
	saved, err := os.ReadFile(f.run.TaskPath(1, "n1", 1))
	if err != nil {
		t.Fatal(err)
	}
	if string(saved) != task {
		t.Errorf("saved task differs from the task argument")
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

// TestAcceptTrust checks each start dialog: the key sent, whether the folder is trusted, and whether the agent is stuck.
func TestAcceptTrust(t *testing.T) {
	allowed := t.TempDir()
	other := t.TempDir()
	ready := "❯ \n"
	tests := []struct {
		name        string
		screens     []string
		wantKeys    []string
		wantTrusted bool
		wantStuck   bool
	}{
		{
			name:        "trust folder gets down enter",
			screens:     []string{"Yes, I trust this folder\n", ready},
			wantKeys:    []string{"Keys t down enter"},
			wantTrusted: true,
		},
		{
			name:     "added folder that is allowed gets down enter",
			screens:  []string{"Adding a new directory:\n" + allowed + "\n", ready},
			wantKeys: []string{"Keys t down enter"},
		},
		{
			name:      "added folder that is not allowed is stuck with no key",
			screens:   []string{"Adding a new directory:\n" + other + "\n"},
			wantStuck: true,
		},
		{
			name:     "CLAUDE.md import gets the safe enter",
			screens:  []string{"Allow external CLAUDE.md file imports\n", ready},
			wantKeys: []string{"Keys t enter"},
		},
		{
			name:    "ready screen ends the wait with no key",
			screens: []string{ready},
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
			got := f.starter.acceptTrust("t", []string{allowed})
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

// TestFirstMessageFallback checks that the task is sent once when it did not arrive, and not when it is on screen.
func TestFirstMessageFallback(t *testing.T) {
	tests := []struct {
		name     string
		onScreen bool
		wantSend int
	}{
		{name: "task not on screen gets one send", onScreen: false, wantSend: 1},
		{name: "task on screen gets no send", onScreen: true, wantSend: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			name := hc.TerminalName("r1", 1, "n1", 1)
			screen := "no task here"
			if tt.onScreen {
				// The check compares the first 40 characters of the full task text, footer included.
				screen = "forge: " + taskText(f.spec("code"))
			}
			f.fake.RunAnswer = map[string]any{"first_message": map[string]any{"sent": false}}
			f.fake.Screens[name] = []string{"❯ \n", screen}
			if _, err := f.starter.Start(f.spec("code")); err != nil {
				t.Fatalf("Start: %v", err)
			}
			sends := 0
			for _, c := range f.fake.Calls {
				if strings.HasPrefix(c, "Send ") {
					sends++
				}
			}
			if sends != tt.wantSend {
				t.Errorf("sends = %d, want %d", sends, tt.wantSend)
			}
		})
	}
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

// TestSourceDirsInAddDir checks that an explore agent gets an existing read folder of SOURCES.md in --add-dir, and a code agent does not.
func TestSourceDirsInAddDir(t *testing.T) {
	plans := t.TempDir()
	missing := filepath.Join(plans, "missing")
	sources := "## explore\n- read: " + plans + "\n- read: " + missing + "\n"

	explore := newFixture(t)
	writeTest(t, filepath.Join(explore.home, "roles", "explore.md"), "EXPLORE\n")
	writeTest(t, filepath.Join(explore.home, "SOURCES.md"), sources)
	if _, err := explore.starter.Start(explore.spec("explore")); err != nil {
		t.Fatalf("Start explore: %v", err)
	}
	argv := explore.client.runs[0].Argv
	if !slices.Contains(argv, plans) {
		t.Errorf("explore argv lacks --add-dir folder %q: %v", plans, argv)
	}
	if slices.Contains(argv, missing) {
		t.Errorf("explore argv has missing folder %q: %v", missing, argv)
	}

	code := newFixture(t)
	writeTest(t, filepath.Join(code.home, "SOURCES.md"), sources)
	if _, err := code.starter.Start(code.spec("code")); err != nil {
		t.Fatalf("Start code: %v", err)
	}
	if slices.Contains(code.client.runs[0].Argv, plans) {
		t.Errorf("code argv has folder %q, want none", plans)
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
	f.fake.Screens[name] = []string{"Adding a new directory:\n" + t.TempDir() + "\n"}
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
		f.fake.RunAnswer = map[string]any{"first_message": map[string]any{"sent": true}}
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
	t.Run("first message send fails", func(t *testing.T) {
		f := newFixture(t)
		f.fake.Infos[name] = hc.Info{State: "live"}
		f.fake.RunAnswer = map[string]any{"first_message": map[string]any{"sent": false}}
		f.fake.Screens[name] = []string{"❯ \n", "no task here"}
		f.fake.Errs["Send"] = errors.New("boom")
		_, err := f.starter.Start(f.spec("code"))
		if err == nil || !strings.Contains(err.Error(), "boom") {
			t.Fatalf("Start error = %v, want the send error", err)
		}
		if !slices.Contains(f.fake.Calls, "Kill "+name) {
			t.Error("terminal was not closed after the first message send failed")
		}
	})
}
