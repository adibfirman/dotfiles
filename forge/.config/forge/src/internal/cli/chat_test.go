package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"forge/internal/hc"
	"forge/internal/store"
)

// chatHC is an hc.Client that records each Run call and answers the other calls from a hc.Fake.
type chatHC struct {
	*hc.Fake
	runs []hc.RunOptions
}

// Run records the options, then answers from the fake.
func (c *chatHC) Run(opts hc.RunOptions) (string, map[string]any, error) {
	c.runs = append(c.runs, opts)
	return c.Fake.Run(opts)
}

// chatSetup makes a repo run without a driver, and an Env whose hc calls go to a chatHC.
// It writes the chat role file into the forge home and turns the trust wait off.
func chatSetup(t *testing.T) (Env, *chatHC, store.Run) {
	t.Helper()
	t.Setenv("FORGE_TRUST_WAIT_MS", "0")
	e, _ := testEnv(t, newRepo(t), nil)
	writeFile(t, filepath.Join(e.Home, "roles", "chat.md"), "CHAT ROLE TEXT\n")
	h := &chatHC{Fake: &hc.Fake{Infos: map[string]hc.Info{}}}
	e.Hc = h
	run := loadRunFile(t, startNoDrive(t, e, "Show the pre-order notice once\n"))
	return e, h, run
}

// TestChatPromptListsExploreFolder checks that the chat prompt names the explore folder once it exists,
// and leaves it out before that.
func TestChatPromptListsExploreFolder(t *testing.T) {
	e, _, run := chatSetup(t)
	before, err := e.chatPrompt(run)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(before, "Explore folder") {
		t.Fatal("the prompt names an explore folder before the folder exists")
	}
	writeFile(t, run.QuestionsPath(1), "Q1 [choice]: keep the name?\n")
	after, err := e.chatPrompt(run)
	if err != nil {
		t.Fatal(err)
	}
	if want := "- Explore folder: " + run.ExploreDir() + "\n"; !strings.Contains(after, want) {
		t.Fatalf("prompt lacks %q:\n%s", want, after)
	}
}

// chatName is the hc terminal name of the chat of a run.
func chatName(run store.Run) string {
	return hc.TerminalName(run.ID, 0, "chat", 1)
}

// argAfter returns the argument that follows flag in argv, or "" when there is none.
func argAfter(argv []string, flag string) string {
	i := slices.Index(argv, flag)
	if i < 0 || i+1 >= len(argv) {
		return ""
	}
	return argv[i+1]
}

// TestChatStartsTerminalInWorktree checks the first chat: one terminal in the worktree, the prompt file,
// the settings file, the argv, and chat.json.
func TestChatStartsTerminalInWorktree(t *testing.T) {
	registry := filepath.Join(t.TempDir(), "mcp-servers.json")
	if err := os.WriteFile(registry, []byte(`{"mcpServers":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FORGE_MCP_REGISTRY", registry)
	e, h, run := chatSetup(t)
	code, out, errOut := runCmd(e, "chat")
	if code != 0 {
		t.Fatalf("chat exit %d: %s", code, errOut)
	}
	if len(h.runs) != 1 {
		t.Fatalf("hc run calls = %d, want 1", len(h.runs))
	}
	opts := h.runs[0]
	if opts.Name != chatName(run) || opts.Cwd != run.Worktree || opts.Label != run.ID+"/chat" || !opts.Detached {
		t.Fatalf("run options = %+v, want name %q, cwd %q, label %q, detached", opts, chatName(run), run.Worktree, run.ID+"/chat")
	}
	// The login shell starts claude, so that claude has the values of the user's shell files.
	if want := []string{"/bin/zsh", "-ilc", `exec "$@"`, "forge-chat", "claude"}; !slices.Equal(opts.Argv[:min(5, len(opts.Argv))], want) {
		t.Fatalf("argv starts with %q, want %q", opts.Argv[:min(5, len(opts.Argv))], want)
	}
	argv := opts.Argv[4:]
	for _, banned := range []string{"--permission-mode", "--disallowedTools"} {
		if slices.Contains(argv, banned) {
			t.Fatalf("argv has %s: the chat is not a forge agent", banned)
		}
	}
	if got := argAfter(argv, "--setting-sources"); got != "user" {
		t.Fatalf("--setting-sources = %q, want user, the same as the user's claude alias", got)
	}
	if got := argAfter(argv, "--mcp-config"); got != registry {
		t.Fatalf("--mcp-config = %q, want %q", got, registry)
	}
	promptPath := filepath.Join(run.Dir, "chat-prompt.md")
	if got := argAfter(argv, "--append-system-prompt-file"); got != promptPath {
		t.Fatalf("prompt file = %q, want %q", got, promptPath)
	}
	settingsPath := filepath.Join(run.Dir, "chat-settings.json")
	if got := argAfter(argv, "--settings"); got != settingsPath {
		t.Fatalf("settings file = %q, want %q", got, settingsPath)
	}
	if argv[len(argv)-1] != promptPath {
		t.Fatalf("last argument = %q, want the prompt file: no message was given", argv[len(argv)-1])
	}
	prompt, err := os.ReadFile(promptPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"CHAT ROLE TEXT", run.SpecPath(), "Status now"} {
		if !strings.Contains(string(prompt), want) {
			t.Fatalf("chat-prompt.md lacks %q", want)
		}
	}
	settings, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(settings), "FORGE_NODE") || !strings.Contains(string(settings), "FORGE_RUN") {
		t.Fatalf("chat settings = %s: want FORGE_RUN and no FORGE_NODE", settings)
	}
	uuid := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	if got := argAfter(argv, "--session-id"); !uuid.MatchString(got) {
		t.Fatalf("session id = %q, want a UUID", got)
	}
	saved, err := readChatFile(run.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Terminal != chatName(run) || saved.Session != argAfter(argv, "--session-id") {
		t.Fatalf("chat.json = %+v, want terminal %q and the session of the argv", saved, chatName(run))
	}
	if want := "chat started: " + chatName(run) + "\n"; out != want {
		t.Fatalf("stdout = %q, want %q", out, want)
	}
}

// readHookHC reads chat.json on its first Read call, which is the first step of the trust wait.
type readHookHC struct {
	*chatHC
	path   string
	text   string
	hooked bool
}

// Read stores the text of chat.json on the first call, then answers from the embedded chatHC.
func (r *readHookHC) Read(terminal string, lines int) (string, error) {
	if !r.hooked {
		r.hooked = true
		data, err := os.ReadFile(r.path)
		if err == nil {
			r.text = string(data)
		}
	}
	return r.chatHC.Read(terminal, lines)
}

// TestChatWritesTerminalBeforeTrustWait checks that chat.json names the terminal while the trust wait runs.
func TestChatWritesTerminalBeforeTrustWait(t *testing.T) {
	e, h, run := chatSetup(t)
	t.Setenv("FORGE_TRUST_WAIT_MS", "200")
	hook := &readHookHC{chatHC: h, path: filepath.Join(run.Dir, "chat.json")}
	e.Hc = hook
	if code, _, errOut := runCmd(e, "chat", "--open"); code != 0 {
		t.Fatalf("chat exit %d: %s", code, errOut)
	}
	if !hook.hooked {
		t.Fatal("the trust wait made no Read call")
	}
	var saved chatFile
	if err := json.Unmarshal([]byte(hook.text), &saved); err != nil {
		t.Fatalf("chat.json at the first Read = %q: %v", hook.text, err)
	}
	if saved.Terminal != h.runs[0].Name {
		t.Fatalf("terminal in chat.json at the first Read = %q, want %q", saved.Terminal, h.runs[0].Name)
	}
}

// TestChatReusesLiveTerminal checks that a second chat with the terminal still live starts no terminal.
func TestChatReusesLiveTerminal(t *testing.T) {
	e, h, run := chatSetup(t)
	if code, _, errOut := runCmd(e, "chat"); code != 0 {
		t.Fatalf("first chat exit %d: %s", code, errOut)
	}
	h.Infos[chatName(run)] = hc.Info{State: "live"}
	code, out, errOut := runCmd(e, "chat")
	if code != 0 {
		t.Fatalf("second chat exit %d: %s", code, errOut)
	}
	if len(h.runs) != 1 {
		t.Fatalf("hc run calls = %d, want 1: a live chat is reused", len(h.runs))
	}
	if want := "chat already running: " + chatName(run) + "\n"; out != want {
		t.Fatalf("stdout = %q, want %q", out, want)
	}
}

// TestChatMessageToLiveChat checks that --message on a live chat sends the text to the terminal.
func TestChatMessageToLiveChat(t *testing.T) {
	e, h, run := chatSetup(t)
	if code, _, errOut := runCmd(e, "chat"); code != 0 {
		t.Fatalf("first chat exit %d: %s", code, errOut)
	}
	h.Infos[chatName(run)] = hc.Info{State: "live"}
	if code, _, errOut := runCmd(e, "chat", "--message", "why is the notice missing?"); code != 0 {
		t.Fatalf("chat --message exit %d: %s", code, errOut)
	}
	want := "Send " + chatName(run) + " why is the notice missing?"
	if !slices.Contains(h.Calls, want) {
		t.Fatalf("calls = %q, want %q", h.Calls, want)
	}
	if len(h.runs) != 1 {
		t.Fatalf("hc run calls = %d, want 1", len(h.runs))
	}
}

// TestChatMessageStartsNewChat checks that --message on a new chat is the first argument of claude.
func TestChatMessageStartsNewChat(t *testing.T) {
	e, h, _ := chatSetup(t)
	if code, _, errOut := runCmd(e, "chat", "--message", "summarise the run"); code != 0 {
		t.Fatalf("chat exit %d: %s", code, errOut)
	}
	argv := h.runs[0].Argv
	if argv[len(argv)-1] != "summarise the run" {
		t.Fatalf("last argument = %q, want the message", argv[len(argv)-1])
	}
	for _, c := range h.Calls {
		if strings.HasPrefix(c, "Send ") {
			t.Fatalf("calls = %q: a new chat takes the message in argv, not by send", h.Calls)
		}
	}
}

// TestChatOpenShowsTerminal checks that --open asks herdr-app to show the chat terminal.
func TestChatOpenShowsTerminal(t *testing.T) {
	e, h, run := chatSetup(t)
	if code, _, errOut := runCmd(e, "chat", "--open"); code != 0 {
		t.Fatalf("chat --open exit %d: %s", code, errOut)
	}
	if want := "Focus " + chatName(run); !slices.Contains(h.Calls, want) {
		t.Fatalf("calls = %q, want %q", h.Calls, want)
	}
}

// oldChatSetup makes an old run in a repo, and an Env whose hc calls go to a chatHC.
// It returns the Env, the chatHC, the old run folder, and the repo folder.
func oldChatSetup(t *testing.T) (Env, *chatHC, string, string) {
	t.Helper()
	t.Setenv("FORGE_TRUST_WAIT_MS", "0")
	repo := newRepo(t)
	e, _ := testEnv(t, repo, nil)
	writeFile(t, filepath.Join(e.Home, "roles", "chat.md"), "CHAT ROLE TEXT\n")
	h := &chatHC{Fake: &hc.Fake{Infos: map[string]hc.Info{}}}
	e.Hc = h
	return e, h, writeOldRun(t, e, repo, "old-4", "fix/old-4"), repo
}

// TestChatOnOldRunStartsOutsideOldFolder checks a chat on an old run: one terminal in the worktree of the old
// run, the prompt and chat.json in the state folder, and no change in the old run folder.
func TestChatOnOldRunStartsOutsideOldFolder(t *testing.T) {
	e, h, oldDir, repo := oldChatSetup(t)
	before := folderSnapshot(t, oldDir)
	code, out, errOut := runCmd(e, "chat", "--run", oldDir)
	if code != 0 {
		t.Fatalf("chat on an old run: exit %d: %s", code, errOut)
	}
	if len(h.runs) != 1 {
		t.Fatalf("hc run calls = %d, want 1", len(h.runs))
	}
	opts := h.runs[0]
	name := hc.TerminalName("old-4", 0, "chat", 1)
	if opts.Name != name || opts.Cwd != repo || opts.Label != "old-4/chat" || !opts.Detached {
		t.Fatalf("run options = %+v, want name %q, cwd %q, label old-4/chat, detached", opts, name, repo)
	}
	chatDir := filepath.Join(filepath.Dir(os.Getenv("FORGE_REGISTRY")), "chats", "old-4")
	promptPath := filepath.Join(chatDir, "chat-prompt.md")
	if got := argAfter(opts.Argv, "--append-system-prompt-file"); got != promptPath {
		t.Fatalf("prompt file = %q, want %q", got, promptPath)
	}
	prompt, err := os.ReadFile(promptPath)
	if err != nil {
		t.Fatal(err)
	}
	specPath := filepath.Join(oldDir, "cycles", "001-initial", "grill", "SPEC.md")
	for _, want := range []string{"CHAT ROLE TEXT", oldDir, specPath, "This run is from the earlier forge", "Status now"} {
		if !strings.Contains(string(prompt), want) {
			t.Fatalf("chat-prompt.md lacks %q", want)
		}
	}
	if !strings.Contains(string(prompt), "forge followup "+oldDir+" ") || strings.Contains(string(prompt), "<old run folder>") {
		t.Fatalf("chat-prompt.md must show the real old run folder in the follow-up command, not the placeholder")
	}
	saved, err := readChatFile(chatDir)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Terminal != name || saved.Session == "" {
		t.Fatalf("chat.json = %+v, want terminal %q and a session", saved, name)
	}
	if want := "chat started: " + name + "\n"; out != want {
		t.Fatalf("stdout = %q, want %q", out, want)
	}
	if after := folderSnapshot(t, oldDir); !reflect.DeepEqual(before, after) {
		t.Fatalf("the old run folder changed during the chat")
	}
}

// TestChatRefusedForAgent checks that an agent cannot run forge chat.
func TestChatRefusedForAgent(t *testing.T) {
	e, h, _ := chatSetup(t)
	e.Getenv = func(k string) string {
		if k == "FORGE_NODE" {
			return "code-t1-t1"
		}
		return ""
	}
	code, _, errOut := runCmd(e, "chat")
	if code != 1 || !strings.Contains(errOut, "this command is for the user, not for an agent") {
		t.Fatalf("exit %d, stderr %q: want an agent refusal", code, errOut)
	}
	if len(h.runs) != 0 || len(h.Calls) != 0 {
		t.Fatalf("hc calls = %q, runs = %d: want none", h.Calls, len(h.runs))
	}
}
