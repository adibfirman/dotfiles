package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	oldSession = "3de65961-af47-461c-8ec6-9a5b29c12040"
	newSession = "02185d15-d64a-410b-8ada-a958179d7897"
)

// chatSessionRun runs the chat-session hook command on dir with input as the hook input.
func chatSessionRun(t *testing.T, dir, input string) (int, string) {
	t.Helper()
	e, _ := testEnv(t, t.TempDir(), nil)
	e.Stdin = strings.NewReader(input)
	code, _, errOut := runCmd(e, "chat-session", "--dir", dir)
	return code, errOut
}

// TestChatSessionSavesNewSession checks the /clear case: the hook input has a new session ID,
// so chat.json gets that ID and keeps its terminal and its claude parameters.
func TestChatSessionSavesNewSession(t *testing.T) {
	dir := t.TempDir()
	if err := writeChatFile(dir, chatFile{Terminal: "t7", Session: oldSession, Params: []string{"--model", "fable"}}); err != nil {
		t.Fatal(err)
	}
	input := `{"session_id":"` + newSession + `","hook_event_name":"SessionStart","source":"clear"}`
	if code, errOut := chatSessionRun(t, dir, input); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	saved, err := readChatFile(dir)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Terminal != "t7" || saved.Session != newSession || strings.Join(saved.Params, " ") != "--model fable" {
		t.Fatalf("chat.json = %+v, want the terminal t7, the new session, and the parameters --model fable", saved)
	}
}

// TestChatSessionLeavesFileAlone checks the inputs that must not change chat.json: the same session ID,
// the session of a subagent, an ID that is not a UUID, and text that is not JSON.
// The file has no terminal, as it is between the two writes of startChat, and it must stay byte for byte.
func TestChatSessionLeavesFileAlone(t *testing.T) {
	inputs := map[string]string{
		"same session": `{"session_id":"` + oldSession + `","source":"startup"}`,
		"subagent":     `{"session_id":"` + newSession + `","agent_id":"a1"}`,
		"not a UUID":   `{"session_id":"../../etc/passwd"}`,
		"not JSON":     `hello`,
		"empty":        ``,
	}
	for name, input := range inputs {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "chat.json")
			before := "{\"session\":\"" + oldSession + "\"}"
			if err := os.WriteFile(path, []byte(before), 0o644); err != nil {
				t.Fatal(err)
			}
			if code, errOut := chatSessionRun(t, dir, input); code != 0 {
				t.Fatalf("exit %d: %s", code, errOut)
			}
			after, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if string(after) != before {
				t.Fatalf("chat.json = %q, want it unchanged: %q", after, before)
			}
		})
	}
}

// TestChatSessionMakesNoFile checks that the hook writes no chat.json in a folder that has none.
func TestChatSessionMakesNoFile(t *testing.T) {
	dir := t.TempDir()
	if code, errOut := chatSessionRun(t, dir, `{"session_id":"`+newSession+`"}`); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if exists(filepath.Join(dir, "chat.json")) {
		t.Fatal("the hook made a chat.json in a folder that is not a chat folder")
	}
}

// TestChatSessionRefusedForAgent checks that a forge agent cannot change a chat record.
func TestChatSessionRefusedForAgent(t *testing.T) {
	dir := t.TempDir()
	if err := writeChatFile(dir, chatFile{Terminal: "t7", Session: oldSession}); err != nil {
		t.Fatal(err)
	}
	e, _ := testEnv(t, t.TempDir(), map[string]string{"FORGE_NODE": "code-t1-t1"})
	e.Stdin = strings.NewReader(`{"session_id":"` + newSession + `"}`)
	code, _, errOut := runCmd(e, "chat-session", "--dir", dir)
	if code != 1 || !strings.Contains(errOut, "this command is for the user, not for an agent") {
		t.Fatalf("exit %d, stderr %q: want an agent refusal", code, errOut)
	}
	if saved, _ := readChatFile(dir); saved.Session != oldSession {
		t.Fatalf("session = %q, want it unchanged", saved.Session)
	}
}

func TestChatSessionFromEnvNoOpOutsideForge(t *testing.T) {
	e, _ := testEnv(t, t.TempDir(), nil)
	e.Stdin = strings.NewReader(`{"conversationId":"` + newSession + `","hookEventName":"SessionStart"}`)
	code, out, errOut := runCmd(e, "chat-session", "--from-env")
	if code != 0 || out != "{}\n" {
		t.Fatalf("exit %d, stdout %q, stderr %q; want 0 and {}", code, out, errOut)
	}
}

func TestChatSessionAgySavesSessionAndInjectsPrompt(t *testing.T) {
	dir := t.TempDir()
	promptPath := filepath.Join(dir, "chat-prompt.md")
	writeFile(t, promptPath, "CHAT PROMPT BODY\n")
	if err := writeChatFile(dir, chatFile{Terminal: "t9", Tab: "tab-2", Space: "sp-1", Agent: "agy", Session: oldSession, Params: []string{"--model", "gemini-4-neon-high"}}); err != nil {
		t.Fatal(err)
	}
	vars := map[string]string{
		"FORGE_CHAT_DIR":    dir,
		"FORGE_CHAT_PROMPT": promptPath,
	}
	e, _ := testEnv(t, t.TempDir(), vars)
	e.Stdin = strings.NewReader(`{"conversationId":"` + newSession + `","hookEventName":"SessionStart"}`)
	code, out, errOut := runCmd(e, "chat-session", "--from-env")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	var resp struct {
		InjectSteps []struct {
			SystemMessage struct {
				SystemMessage string `json:"systemMessage"`
			} `json:"systemMessage"`
		} `json:"injectSteps"`
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		t.Fatalf("decode %q: %v", out, err)
	}
	if len(resp.InjectSteps) != 1 || resp.InjectSteps[0].SystemMessage.SystemMessage != "CHAT PROMPT BODY\n" {
		t.Fatalf("unexpected agy hook output: %q", out)
	}
	saved, err := readChatFile(dir)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Terminal != "t9" || saved.Tab != "tab-2" || saved.Space != "sp-1" || saved.Agent != "agy" || saved.Session != newSession || strings.Join(saved.Params, " ") != "--model gemini-4-neon-high" {
		t.Fatalf("chat.json = %+v, want all fields preserved and new session", saved)
	}
}

func TestChatSessionAgyWithoutPromptOutputsEmptyObject(t *testing.T) {
	dir := t.TempDir()
	if err := writeChatFile(dir, chatFile{Agent: "agy"}); err != nil {
		t.Fatal(err)
	}
	vars := map[string]string{"FORGE_CHAT_DIR": dir}
	e, _ := testEnv(t, t.TempDir(), vars)
	e.Stdin = strings.NewReader(`{"conversationId":"` + newSession + `","hookEventName":"SessionStart"}`)
	code, out, errOut := runCmd(e, "chat-session", "--from-env")
	if code != 0 || out != "{}\n" {
		t.Fatalf("exit %d, stdout %q, stderr %q; want 0 and {}", code, out, errOut)
	}
	if saved, _ := readChatFile(dir); saved.Session != newSession {
		t.Fatalf("session = %q, want %q", saved.Session, newSession)
	}
}
