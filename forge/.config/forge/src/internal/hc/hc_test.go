package hc

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

// recorder is a Runner that records every argv and returns a fixed answer.
type recorder struct {
	args   [][]string
	code   int
	stdout string
	stderr string
}

// run is the Runner method value that the tests pass to New.
func (r *recorder) run(args ...string) (int, string, string) {
	r.args = append(r.args, args)
	return r.code, r.stdout, r.stderr
}

// TestRunArgv checks the exact hc run command line with and without Detached.
func TestRunArgv(t *testing.T) {
	tests := []struct {
		name     string
		detached bool
		want     []string
	}{
		{
			name: "attached",
			want: []string{"run", "--bg", "--json", "--name", "f-x", "--cwd", "/w", "--label", "forge=r/1/n", "claude", "--model", "opus", "task"},
		},
		{
			name:     "detached",
			detached: true,
			want:     []string{"run", "--bg", "--json", "--name", "f-x", "--cwd", "/w", "--label", "forge=r/1/n", "--no-parent", "--outlive-parent", "--no-notify", "claude", "--model", "opus", "task"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := &recorder{stdout: `{"id":"t1"}`}
			c := New(rec.run)
			_, _, err := c.Run(RunOptions{Name: "f-x", Cwd: "/w", Label: "r/1/n", Detached: tt.detached, Argv: []string{"claude", "--model", "opus", "task"}})
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if len(rec.args) != 1 || !slices.Equal(rec.args[0], tt.want) {
				t.Fatalf("argv = %q, want %q", rec.args, tt.want)
			}
		})
	}
}

// TestOtherMethodArgv checks the exact argv of Read, Keys, Send, Get, and Kill.
func TestOtherMethodArgv(t *testing.T) {
	tests := []struct {
		name string
		call func(c *CLI) error
		want []string
	}{
		{"read", func(c *CLI) error { _, err := c.Read("t1", 80); return err }, []string{"read", "--lines", "80", "t1"}},
		{"keys", func(c *CLI) error { return c.Keys("t1", "down", "enter") }, []string{"keys", "t1", "down", "enter"}},
		{"send", func(c *CLI) error { return c.Send("t1", "hello there") }, []string{"send", "t1", "hello there"}},
		{"get", func(c *CLI) error { _, err := c.Get("t1"); return err }, []string{"get", "t1", "--json"}},
		{"kill", func(c *CLI) error { return c.Kill("t1") }, []string{"kill", "t1"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := &recorder{stdout: `{"state":"live"}`}
			if err := tt.call(New(rec.run)); err != nil {
				t.Fatalf("call: %v", err)
			}
			if len(rec.args) != 1 || !slices.Equal(rec.args[0], tt.want) {
				t.Fatalf("argv = %q, want %q", rec.args, tt.want)
			}
		})
	}
}

// TestTerminals checks that labels and cwd come back and that a non-live terminal gets no hc get call.
func TestTerminals(t *testing.T) {
	var calls [][]string
	run := func(args ...string) (int, string, string) {
		calls = append(calls, args)
		switch strings.Join(args, " ") {
		case "ls --json":
			return 0, `{"terminals":[{"address":"t1","cwd":"/w","state":"live"},{"address":"t2","cwd":"/x","state":"exited"},{"address":"t3","cwd":"/y","state":"live"}]}`, ""
		case "get t1 --json":
			return 0, `{"state":"live","labels":{"forge":"r/1/n"}}`, ""
		}
		return 1, "", "boom"
	}
	got, err := New(run).Terminals()
	if err != nil {
		t.Fatalf("Terminals: %v", err)
	}
	if len(got) != 1 || got[0].Address != "t1" || got[0].Cwd != "/w" || got[0].State != "live" || got[0].Labels["forge"] != "r/1/n" {
		t.Fatalf("Terminals = %+v, want only t1 with cwd /w and label forge=r/1/n", got)
	}
	want := [][]string{{"ls", "--json"}, {"get", "t1", "--json"}, {"get", "t3", "--json"}}
	if len(calls) != len(want) {
		t.Fatalf("calls = %q, want %q", calls, want)
	}
	for i := range want {
		if !slices.Equal(calls[i], want[i]) {
			t.Fatalf("call %d = %q, want %q", i, calls[i], want[i])
		}
	}
}

// TestRunAddressFallback checks the order id, terminal, address, then the name.
func TestRunAddressFallback(t *testing.T) {
	tests := []struct {
		name   string
		answer string
		want   string
	}{
		{"id wins", `{"id":"a","terminal":"b","address":"c"}`, "a"},
		{"terminal after id", `{"terminal":"b","address":"c"}`, "b"},
		{"address after terminal", `{"address":"c"}`, "c"},
		{"name when none", `{}`, "f-x"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := &recorder{stdout: tt.answer}
			got, raw, err := New(rec.run).Run(RunOptions{Name: "f-x", Cwd: "/w", Label: "l", Argv: []string{"claude"}})
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if got != tt.want {
				t.Fatalf("terminal = %q, want %q", got, tt.want)
			}
			if raw == nil {
				t.Fatalf("raw answer is nil, want the parsed JSON")
			}
		})
	}
}

// TestRunNonZeroExit checks that a failed hc run returns an error with the stderr text.
func TestRunNonZeroExit(t *testing.T) {
	rec := &recorder{code: 2, stderr: "no room left\n"}
	_, _, err := New(rec.run).Run(RunOptions{Name: "f-x", Cwd: "/w", Label: "l", Argv: []string{"claude"}})
	if err == nil {
		t.Fatal("Run returned no error for exit code 2")
	}
	if !strings.Contains(err.Error(), "no room left") {
		t.Fatalf("error %q does not carry the stderr text", err)
	}
}

// TestFirstMessageSent checks the first_message.sent field, including a missing field.
func TestFirstMessageSent(t *testing.T) {
	tests := []struct {
		name      string
		raw       map[string]any
		wantSent  bool
		wantKnown bool
	}{
		{"sent", map[string]any{"first_message": map[string]any{"sent": true}}, true, true},
		{"not sent", map[string]any{"first_message": map[string]any{"sent": false}}, false, true},
		{"field missing", map[string]any{}, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sent, known := FirstMessageSent(tt.raw)
			if sent != tt.wantSent || known != tt.wantKnown {
				t.Fatalf("FirstMessageSent = (%v, %v), want (%v, %v)", sent, known, tt.wantSent, tt.wantKnown)
			}
		})
	}
}

// TestTerminalName checks a short name, a name with odd characters, and a long name with its hash part.
func TestTerminalName(t *testing.T) {
	t.Run("short", func(t *testing.T) {
		got := TerminalName("Test 639", 1, "code/T1", 2)
		if want := "f-test-639-1-code-t1-t2"; got != want {
			t.Fatalf("TerminalName = %q, want %q", got, want)
		}
	})
	t.Run("odd characters", func(t *testing.T) {
		got := TerminalName("a..b__c", 1, "x", 1)
		if want := "f-a-b__c-1-x-t1"; got != want {
			t.Fatalf("TerminalName = %q, want %q", got, want)
		}
	})
	t.Run("long name keeps 23 characters and an 8 character hash", func(t *testing.T) {
		const full = "f-very-long-run-identifier-for-testing-12-proof-some-law-t3"
		sum := sha256.Sum256([]byte(full))
		want := full[:23] + "-" + hex.EncodeToString(sum[:])[:8]
		got := TerminalName("very-long-run-identifier-for-testing", 12, "proof-some-law", 3)
		if got != want {
			t.Fatalf("TerminalName = %q, want %q", got, want)
		}
		if len(got) != maxNameLen {
			t.Fatalf("long name has length %d, want %d", len(got), maxNameLen)
		}
	})
}

// TestAgentStateUsageLimit checks that a stopped agent at a usage-limit screen is limited, not idle.
func TestAgentStateUsageLimit(t *testing.T) {
	f := &Fake{
		Infos:   map[string]Info{"t1": {State: "live", Turn: 2, Status: "error"}},
		Screens: map[string][]string{"t1": {"You've hit your individual spend limit\nUsage limit reached · continuing automatically at 6pm"}},
	}
	if got := AgentState(f, "t1", func(time.Duration) {}); got != Limited {
		t.Fatalf("AgentState = %q, want %q", got, Limited)
	}
	f.Screens["t1"] = []string{"You've hit your individual spend limit, but this line alone is not the limit screen"}
	if got := AgentState(f, "t1", func(time.Duration) {}); got != Idle {
		t.Fatalf("AgentState with spend limit text only = %q, want %q", got, Idle)
	}
	f.Screens["t1"] = []string{"> done"}
	if got := AgentState(f, "t1", func(time.Duration) {}); got != Idle {
		t.Fatalf("AgentState with a normal screen = %q, want %q", got, Idle)
	}
}

// TestAgentState checks each row of the state rule.
func TestAgentState(t *testing.T) {
	code := 0
	tests := []struct {
		name string
		info Info
		want State
	}{
		{"live, busy", Info{State: "live", Turn: 2, Status: "working"}, Working},
		{"live, turn 0 is still starting", Info{State: "live", Turn: 0, Status: "idle"}, Working},
		{"live, done", Info{State: "live", Turn: 2, Status: "done"}, Idle},
		{"live, idle", Info{State: "live", Turn: 2, Status: "idle"}, Idle},
		{"live, blocked", Info{State: "live", Turn: 2, Status: "blocked"}, Idle},
		{"live, error", Info{State: "live", Turn: 2, Status: "error"}, Idle},
		{"exited state", Info{State: "exited", Turn: 3, Status: "idle"}, Gone},
		{"exit code set", Info{State: "live", ExitCode: &code, Turn: 3, Status: "idle"}, Gone},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &Fake{Infos: map[string]Info{"t1": tt.info}}
			var slept []time.Duration
			got := AgentState(f, "t1", func(d time.Duration) { slept = append(slept, d) })
			if got != tt.want {
				t.Fatalf("AgentState = %q, want %q", got, tt.want)
			}
			if len(slept) != 0 {
				t.Fatalf("slept %v after a good read, want no pause", slept)
			}
		})
	}
}

// TestAgentStateThreeFailedReads checks that three failed reads give Gone, with two pauses of 200 ms.
func TestAgentStateThreeFailedReads(t *testing.T) {
	f := &Fake{Errs: map[string]error{"Get": errors.New("hc get failed")}}
	var slept []time.Duration
	got := AgentState(f, "t1", func(d time.Duration) { slept = append(slept, d) })
	if got != Gone {
		t.Fatalf("AgentState = %q, want %q", got, Gone)
	}
	gets := 0
	for _, call := range f.Calls {
		if strings.HasPrefix(call, "Get ") {
			gets++
		}
	}
	if gets != 3 {
		t.Fatalf("hc get was called %d times, want 3", gets)
	}
	if !slices.Equal(slept, []time.Duration{200 * time.Millisecond, 200 * time.Millisecond}) {
		t.Fatalf("pauses = %v, want two pauses of 200ms", slept)
	}
}

// TestIsLive checks that a terminal counts as live only with state live and no exit code.
func TestIsLive(t *testing.T) {
	code := 1
	tests := []struct {
		name string
		info Info
		want bool
	}{
		{"live", Info{State: "live"}, true},
		{"exited", Info{State: "exited"}, false},
		{"live with exit code", Info{State: "live", ExitCode: &code}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &Fake{Infos: map[string]Info{"t1": tt.info}}
			if got := IsLive(f, "t1"); got != tt.want {
				t.Fatalf("IsLive = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestFakeScreensInOrder checks that Fake returns scripted screens in order and repeats the last one.
func TestFakeScreensInOrder(t *testing.T) {
	f := &Fake{Screens: map[string][]string{"t1": {"first", "second"}}}
	want := []string{"first", "second", "second"}
	for i, w := range want {
		got, err := f.Read("t1", 0)
		if err != nil {
			t.Fatalf("Read %d: %v", i, err)
		}
		if got != w {
			t.Fatalf("Read %d = %q, want %q", i, got, w)
		}
	}
}

var _ TabRunner = (*CLI)(nil)

// TestLabelAndRenameTab verifies exact hc label and herdr-app do tab.rename argv and error handling.
func TestLabelAndRenameTab(t *testing.T) {
	t.Run("label ok", func(t *testing.T) {
		rec := &recorder{}
		c := New(rec.run)
		if err := c.Label("t1", "forge", "run1/chat"); err != nil {
			t.Fatalf("Label: %v", err)
		}
		want := []string{"label", "t1", "forge=run1/chat"}
		if len(rec.args) != 1 || !slices.Equal(rec.args[0], want) {
			t.Fatalf("argv = %q, want %q", rec.args, want)
		}
	})

	t.Run("label error", func(t *testing.T) {
		rec := &recorder{code: 1, stderr: "not found\n"}
		c := New(rec.run)
		err := c.Label("t1", "forge", "run1/chat")
		if err == nil || !strings.Contains(err.Error(), "not found") {
			t.Fatalf("Label err = %v, want error containing 'not found'", err)
		}
	})

	t.Run("rename ok", func(t *testing.T) {
		appRec := &recorder{stdout: `{"ok":true}`}
		c := New((&recorder{}).run)
		c.app = appRec.run
		if err := c.RenameTab("tab-9", "Forge: My Chat"); err != nil {
			t.Fatalf("RenameTab: %v", err)
		}
		want := []string{"do", "tab.rename", `{"id":"tab-9","name":"Forge: My Chat"}`}
		if len(appRec.args) != 1 || !slices.Equal(appRec.args[0], want) {
			t.Fatalf("argv = %q, want %q", appRec.args, want)
		}
	})

	t.Run("rename non-zero exit", func(t *testing.T) {
		appRec := &recorder{code: 2, stderr: "app error\n"}
		c := New((&recorder{}).run)
		c.app = appRec.run
		err := c.RenameTab("tab-9", "Forge: My Chat")
		if err == nil || !strings.Contains(err.Error(), "app error") {
			t.Fatalf("RenameTab err = %v, want error containing 'app error'", err)
		}
	})

	t.Run("rename JSON error", func(t *testing.T) {
		appRec := &recorder{stdout: `{"error":"tab not found"}`}
		c := New((&recorder{}).run)
		c.app = appRec.run
		err := c.RenameTab("tab-9", "Forge: My Chat")
		if err == nil || !strings.Contains(err.Error(), "tab not found") {
			t.Fatalf("RenameTab err = %v, want error containing 'tab not found'", err)
		}
	})
}

// TestRunInTabDirectAndLSDiff verifies direct JSON reply and herdr-app ls diff fallback, plus hc label.
func TestRunInTabDirectAndLSDiff(t *testing.T) {
	t.Run("direct JSON reply", func(t *testing.T) {
		hcRec := &recorder{}
		var appCalls [][]string
		c := New(hcRec.run)
		c.app = func(args ...string) (int, string, string) {
			appCalls = append(appCalls, args)
			if len(args) == 1 && args[0] == "ls" {
				return 0, `{"spaces":[{"id":"sp1","tabs":[{"id":"tab-old","name":"Old","terminals":[{"terminal":"t0"}]}]}]}`, ""
			}
			if len(args) == 3 && args[0] == "do" && args[1] == "tab.new" {
				return 0, `{"tab":"tab-new","terminal":"t42"}`, ""
			}
			return 1, "", "unexpected app call"
		}

		term, tab, err := c.RunInTab(TabRunOptions{
			Space: "sp1",
			Name:  "Forge: Chat",
			Cwd:   "/repo",
			Label: "r1/chat",
			Focus: true,
			Argv:  []string{"claude", "--resume", "abc"},
		})
		if err != nil {
			t.Fatalf("RunInTab: %v", err)
		}
		if term != "t42" || tab != "tab-new" {
			t.Fatalf("got (%q, %q), want (%q, %q)", term, tab, "t42", "tab-new")
		}
		if len(appCalls) != 2 {
			t.Fatalf("appCalls len = %d, want 2: %q", len(appCalls), appCalls)
		}
		if !slices.Equal(appCalls[0], []string{"ls"}) {
			t.Fatalf("first app call = %q, want [ls]", appCalls[0])
		}
		if appCalls[1][0] != "do" || appCalls[1][1] != "tab.new" {
			t.Fatalf("second app call = %q, want [do tab.new ...]", appCalls[1])
		}
		var payload map[string]any
		if err := json.Unmarshal([]byte(appCalls[1][2]), &payload); err != nil {
			t.Fatalf("unmarshal tab.new payload: %v", err)
		}
		if payload["name"] != "Forge: Chat" || payload["folder"] != "/repo" || payload["space"] != "sp1" || payload["focus"] != true {
			t.Fatalf("unexpected payload: %+v", payload)
		}
		wantLabel := []string{"label", "t42", "forge=r1/chat"}
		if len(hcRec.args) != 1 || !slices.Equal(hcRec.args[0], wantLabel) {
			t.Fatalf("hc calls = %q, want %q", hcRec.args, wantLabel)
		}
	})

	t.Run("herdr-app ls diff fallback", func(t *testing.T) {
		hcRec := &recorder{}
		lsCount := 0
		var tabNewPayload map[string]any
		c := New(hcRec.run)
		c.app = func(args ...string) (int, string, string) {
			if len(args) == 1 && args[0] == "ls" {
				lsCount++
				switch lsCount {
				case 1:
					return 0, `{"spaces":[{"id":"sp1","tabs":[{"id":"tab-1","name":"Shell","terminals":[{"terminal":"t1"}]}]}]}`, ""
				case 2:
					// First poll after tab.new: new tab has no terminal yet.
					return 0, `{"spaces":[{"id":"sp1","tabs":[{"id":"tab-1","name":"Shell","terminals":[{"terminal":"t1"}]},{"id":"tab-2","name":"Forge: Chat","terminals":[]}]}]}`, ""
				default:
					// Second poll: another unrelated new tab plus the matching space/name tab with terminal.
					return 0, `{"spaces":[{"id":"sp2","tabs":[{"id":"tab-other","name":"Other","terminals":[{"terminal":"t88"}]}]},{"id":"sp1","tabs":[{"id":"tab-1","name":"Shell","terminals":[{"terminal":"t1"}]},{"id":"tab-2","name":"Forge: Chat","terminals":[{"terminal":"t99"}]}]}]}`, ""
				}
			}
			if len(args) == 3 && args[0] == "do" && args[1] == "tab.new" {
				_ = json.Unmarshal([]byte(args[2]), &tabNewPayload)
				return 0, `{}`, ""
			}
			return 1, "", "unexpected app call"
		}

		term, tab, err := c.RunInTab(TabRunOptions{
			Space: "sp1",
			Name:  "Forge: Chat",
			Cwd:   "/repo",
			Label: "r2/chat",
			Focus: false,
			Argv:  []string{"claude"},
		})
		if err != nil {
			t.Fatalf("RunInTab: %v", err)
		}
		if term != "t99" || tab != "tab-2" {
			t.Fatalf("got (%q, %q), want (%q, %q)", term, tab, "t99", "tab-2")
		}
		if lsCount != 3 {
			t.Fatalf("lsCount = %d, want 3", lsCount)
		}
		if tabNewPayload["focus"] != false {
			t.Fatalf("focus = %v, want false", tabNewPayload["focus"])
		}
		wantLabel := []string{"label", "t99", "forge=r2/chat"}
		if len(hcRec.args) != 1 || !slices.Equal(hcRec.args[0], wantLabel) {
			t.Fatalf("hc calls = %q, want %q", hcRec.args, wantLabel)
		}
	})

	t.Run("space omitted when empty", func(t *testing.T) {
		hcRec := &recorder{}
		var tabNewPayload map[string]any
		c := New(hcRec.run)
		c.app = func(args ...string) (int, string, string) {
			if len(args) == 1 && args[0] == "ls" {
				return 0, `{"spaces":[]}`, ""
			}
			if len(args) == 3 && args[0] == "do" && args[1] == "tab.new" {
				_ = json.Unmarshal([]byte(args[2]), &tabNewPayload)
				return 0, `{"tab":"tab-3","terminal":"t3"}`, ""
			}
			return 1, "", "unexpected"
		}
		term, tab, err := c.RunInTab(TabRunOptions{
			Name: "Forge: Chat",
			Cwd:  "/repo",
			Argv: []string{"claude"},
		})
		if err != nil {
			t.Fatalf("RunInTab: %v", err)
		}
		if term != "t3" || tab != "tab-3" {
			t.Fatalf("got (%q, %q), want (%q, %q)", term, tab, "t3", "tab-3")
		}
		if _, hasSpace := tabNewPayload["space"]; hasSpace {
			t.Fatalf("payload unexpectedly includes space: %+v", tabNewPayload)
		}
		if len(hcRec.args) != 0 {
			t.Fatalf("expected no hc label call when Label is empty, got %q", hcRec.args)
		}
	})
}

// TestRunInTabFailsWhenAppUnavailable verifies non-zero herdr-app ls returns an error cleanly.
func TestRunInTabFailsWhenAppUnavailable(t *testing.T) {
	hcRec := &recorder{}
	appRec := &recorder{code: 1, stderr: "herdr-app is not running\n"}
	c := New(hcRec.run)
	c.app = appRec.run

	term, tab, err := c.RunInTab(TabRunOptions{
		Name:  "Forge: Chat",
		Cwd:   "/repo",
		Label: "r1/chat",
		Argv:  []string{"claude"},
	})
	if err == nil {
		t.Fatal("RunInTab returned nil error when herdr-app ls failed")
	}
	if !strings.Contains(err.Error(), "herdr-app is not running") {
		t.Fatalf("error = %v, want 'herdr-app is not running'", err)
	}
	if term != "" || tab != "" {
		t.Fatalf("got (%q, %q), want empty strings on error", term, tab)
	}
	if len(appRec.args) != 1 || !slices.Equal(appRec.args[0], []string{"ls"}) {
		t.Fatalf("app calls = %q, want only [ls]", appRec.args)
	}
	if len(hcRec.args) != 0 {
		t.Fatalf("hc calls = %q, want none", hcRec.args)
	}
}
