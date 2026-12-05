package cli

import (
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

// TestChatSettingsRunSessionHook checks that the settings of a started chat hold a SessionStart hook,
// and that running the command of that hook with a new session ID moves chat.json to that ID.
func TestChatSettingsRunSessionHook(t *testing.T) {
	e, h, run := chatSetup(t)
	if code, _, errOut := runCmd(e, "chat"); code != 0 {
		t.Fatalf("chat exit %d: %s", code, errOut)
	}
	data, err := os.ReadFile(argAfter(h.runs[0].Argv, "--settings"))
	if err != nil {
		t.Fatal(err)
	}
	want := `"command": "'/fake/forge' chat-session --dir '` + run.Dir + `'"`
	if !strings.Contains(string(data), `"SessionStart"`) || !strings.Contains(string(data), want) {
		t.Fatalf("chat settings lack the SessionStart hook %s:\n%s", want, data)
	}
	e.Stdin = strings.NewReader(`{"session_id":"` + newSession + `","source":"clear"}`)
	if code, _, errOut := runCmd(e, "chat-session", "--dir", run.Dir); code != 0 {
		t.Fatalf("chat-session exit %d: %s", code, errOut)
	}
	saved, err := readChatFile(run.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Session != newSession || saved.Terminal != chatName(run) {
		t.Fatalf("chat.json = %+v, want session %q and terminal %q", saved, newSession, chatName(run))
	}
}
