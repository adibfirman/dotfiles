package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"forge/internal/hc"
	"forge/internal/refs"
	"forge/internal/rules"
)

func TestHandoffSavesRefAndClearsChat(t *testing.T) {
	e, h, run := chatSetup(t)
	if err := writeChatFile(run.Dir, chatFile{
		Terminal: "t-chat",
		Tab:      "tab-1",
		Space:    "space-1",
		Agent:    "claude",
		Session:  oldSession,
		Params:   []string{"--model", "opus"},
	}); err != nil {
		t.Fatal(err)
	}
	h.Infos["t-chat"] = hc.Info{State: "live"}
	skill := filepath.Join(t.TempDir(), "SKILL.md")
	writeFile(t, skill, "---\nname: handoff\n---\nKeep it crisp.\n")
	vars := map[string]string{"FORGE_HANDOFF_SKILL": skill}
	e.Getenv = func(k string) string { return vars[k] }

	var gotCwd, gotSession, gotPrompt, gotCmd string
	e.HandoffRunner = func(cwd string, profile rules.AgentProfile, session, prompt string) (string, error) {
		gotCwd = cwd
		gotCmd = profile.Command
		gotSession = session
		gotPrompt = prompt
		return "\x1b[32m# Handoff\n\nSummary text.\x1b[0m\n", nil
	}

	code, out, errOut := runCmd(e, "handoff", "--run", run.Dir, "focus", "on", "tests")
	if code != 0 {
		t.Fatalf("handoff exit %d: %s", code, errOut)
	}
	if !slices.Contains(h.Calls, "Kill t-chat") {
		t.Fatalf("calls = %q, want Kill t-chat", h.Calls)
	}
	if gotCwd != run.Worktree || gotCmd != "claude" || gotSession != oldSession {
		t.Fatalf("runner got cwd=%q cmd=%q session=%q, want %q claude %q", gotCwd, gotCmd, gotSession, run.Worktree, oldSession)
	}
	for _, want := range []string{"Keep it crisp.", "Do not write any file", "Focus of the next session: focus on tests"} {
		if !strings.Contains(gotPrompt, want) {
			t.Fatalf("prompt lacks %q:\n%s", want, gotPrompt)
		}
	}
	if !strings.HasPrefix(out, "handoff saved: refs/") {
		t.Fatalf("stdout = %q, want handoff saved: refs/...", out)
	}
	rel := strings.TrimSpace(strings.TrimPrefix(out, "handoff saved: "))
	data, err := os.ReadFile(filepath.Join(run.Dir, rel))
	if err != nil {
		t.Fatalf("read saved handoff %s: %v", rel, err)
	}
	if strings.Contains(string(data), "\x1b[") || !strings.Contains(string(data), "# Handoff\n\nSummary text.") {
		t.Fatalf("saved handoff = %q, want ANSI stripped markdown", data)
	}
	items, err := refs.List(run.Dir)
	if err != nil || len(items) != 1 {
		t.Fatalf("refs = %+v, err=%v, want 1 item", items, err)
	}
	saved, err := readChatFile(run.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Terminal != "" || saved.Session != "" || saved.Agent != "" || len(saved.Params) != 0 {
		t.Fatalf("chat.json = %+v, want cleared state", saved)
	}
}

func TestHandoffJSONOutput(t *testing.T) {
	e, _, run := chatSetup(t)
	if err := writeChatFile(run.Dir, chatFile{Agent: "agy", Session: oldSession}); err != nil {
		t.Fatal(err)
	}
	e.HandoffRunner = func(_ string, _ rules.AgentProfile, _, _ string) (string, error) {
		return "# Recap\n\nDone.\n", nil
	}
	code, out, errOut := runCmd(e, "handoff", "--run", run.Dir, "--json")
	if code != 0 {
		t.Fatalf("handoff --json exit %d: %s", code, errOut)
	}
	var res struct {
		File  string `json:"file"`
		Agent string `json:"agent"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("decode %q: %v", out, err)
	}
	if !strings.HasPrefix(res.File, "refs/") || res.Agent != "agy" {
		t.Fatalf("json = %+v, want refs/... and agent agy", res)
	}
}

func TestHandoffFailureOrEmptyKeepsChatFile(t *testing.T) {
	cases := map[string]func(string, rules.AgentProfile, string, string) (string, error){
		"runner error": func(string, rules.AgentProfile, string, string) (string, error) {
			return "", errors.New("boom")
		},
		"empty output": func(string, rules.AgentProfile, string, string) (string, error) {
			return "\x1b[0m   \n", nil
		},
	}
	for name, runner := range cases {
		t.Run(name, func(t *testing.T) {
			e, _, run := chatSetup(t)
			if err := writeChatFile(run.Dir, chatFile{Agent: "claude", Session: oldSession}); err != nil {
				t.Fatal(err)
			}
			e.HandoffRunner = runner
			code, _, _ := runCmd(e, "handoff", "--run", run.Dir)
			if code == 0 {
				t.Fatalf("handoff exit 0, want failure")
			}
			saved, err := readChatFile(run.Dir)
			if err != nil {
				t.Fatal(err)
			}
			if saved.Session != oldSession || saved.Agent != "claude" {
				t.Fatalf("chat.json = %+v, want session and agent preserved", saved)
			}
		})
	}
}

func TestHandoffResetAndNoSession(t *testing.T) {
	e, h, run := chatSetup(t)
	if err := writeChatFile(run.Dir, chatFile{Terminal: "t-live", Agent: "claude"}); err != nil {
		t.Fatal(err)
	}
	code, _, errOut := runCmd(e, "handoff", "--run", run.Dir)
	if code == 0 || !strings.Contains(errOut, "no saved chat session") || !strings.Contains(errOut, "--reset") {
		t.Fatalf("no session: exit %d, stderr %q", code, errOut)
	}

	h.Infos["t-live"] = hc.Info{State: "live"}
	code, out, errOut := runCmd(e, "handoff", "--run", run.Dir, "--reset")
	if code != 0 || out != "chat state reset\n" {
		t.Fatalf("reset: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	if !slices.Contains(h.Calls, "Kill t-live") {
		t.Fatalf("calls = %q, want Kill t-live", h.Calls)
	}
	if saved, _ := readChatFile(run.Dir); saved.Terminal != "" || saved.Agent != "" {
		t.Fatalf("chat.json = %+v, want cleared", saved)
	}
}

func TestHandoffRefusesOldRunAndAgent(t *testing.T) {
	e, _, oldDir, _ := oldChatSetup(t)
	code, _, errOut := runCmd(e, "handoff", "--run", oldDir)
	if code == 0 || !strings.Contains(errOut, "read-only") {
		t.Fatalf("old run: exit %d, stderr %q", code, errOut)
	}

	e2, _, run := chatSetup(t)
	e2.Getenv = func(k string) string {
		if k == "FORGE_NODE" {
			return "code-t1-t1"
		}
		return ""
	}
	code, _, errOut = runCmd(e2, "handoff", "--run", run.Dir)
	if code != 1 || !strings.Contains(errOut, "this command is for the user, not for an agent") {
		t.Fatalf("agent: exit %d, stderr %q", code, errOut)
	}
}
