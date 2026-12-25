package hc

import (
	"crypto/sha256"
	"encoding/hex"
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
		got := TerminalName("Int 639", 1, "code/T1", 2)
		if want := "f-int-639-1-code-t1-t2"; got != want {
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
