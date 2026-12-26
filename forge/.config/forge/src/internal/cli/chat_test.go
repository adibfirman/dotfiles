package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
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
// It writes the chat role file into the forge home and seeds a ready screen for fast trust waits.
func chatSetup(t *testing.T) (Env, *chatHC, store.Run) {
	t.Helper()
	t.Setenv("FORGE_TRUST_WAIT_MS", "1")
	e, _ := testEnv(t, newRepo(t), nil)
	writeFile(t, filepath.Join(e.Home, "roles", "chat.md"), "CHAT ROLE TEXT\n")
	h := &chatHC{Fake: &hc.Fake{
		Infos:   map[string]hc.Info{},
		Screens: map[string][]string{},
	}}
	e.Hc = h
	run := loadRunFile(t, startNoDrive(t, e, "Show the pre-order notice once\n"))
	h.Screens[chatName(run)] = []string{"❯ \n"}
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
// the agnostic env argv, the hc.Send prompt delivery, and chat.json.
func TestChatStartsTerminalInWorktree(t *testing.T) {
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
	// The login shell starts env with FORGE_RUN, PATH, the agent command, and its chat args.
	if want := []string{"/bin/zsh", "-ilc", `exec "$@"`, "forge-chat", "env"}; !slices.Equal(opts.Argv[:min(5, len(opts.Argv))], want) {
		t.Fatalf("argv starts with %q, want %q", opts.Argv[:min(5, len(opts.Argv))], want)
	}
	envArgs := opts.Argv[5:]
	if len(envArgs) < 3 || envArgs[0] != "FORGE_RUN="+run.Dir || !strings.HasPrefix(envArgs[1], "PATH=") {
		t.Fatalf("env args = %q, want FORGE_RUN=%s and PATH=...", envArgs, run.Dir)
	}
	promptPath := filepath.Join(run.Dir, "chat-prompt.md")
	settingsPath := filepath.Join(run.Dir, "chat-settings.json")
	saved, err := readChatFile(run.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if !sessionIDRe.MatchString(saved.Session) {
		t.Fatalf("chat.json session = %q, want a UUID", saved.Session)
	}
	if envArgs[2] != "claude" || !slices.Equal(envArgs[3:5], []string{"--setting-sources", "user"}) {
		t.Fatalf("command args = %q, want claude --setting-sources user first", envArgs[2:])
	}
	if got := argAfter(envArgs, "--session-id"); got != saved.Session {
		t.Fatalf("--session-id = %q, want the saved session %q", got, saved.Session)
	}
	if got := argAfter(envArgs, "--settings"); got != settingsPath {
		t.Fatalf("--settings = %q, want %q", got, settingsPath)
	}
	if got := argAfter(envArgs, "--append-system-prompt-file"); got != promptPath {
		t.Fatalf("--append-system-prompt-file = %q, want %q", got, promptPath)
	}
	if got := argAfter(envArgs, "--add-dir"); got != run.Dir {
		t.Fatalf("--add-dir = %q, want the run folder %q", got, run.Dir)
	}
	for _, banned := range []string{"--permission-mode", "--disallowedTools", "--resume"} {
		if slices.Contains(envArgs, banned) {
			t.Fatalf("argv has %s: unexpected flag", banned)
		}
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
	settingsData, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	var settings struct {
		Env   map[string]string `json:"env"`
		Hooks map[string][]struct {
			Hooks []struct {
				Command string `json:"command"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(settingsData, &settings); err != nil {
		t.Fatal(err)
	}
	if settings.Env["FORGE_RUN"] != run.Dir || settings.Env["PATH"] == "" {
		t.Fatalf("chat-settings.json env = %v, want FORGE_RUN and PATH", settings.Env)
	}
	if hooks := settings.Hooks["SessionStart"]; len(hooks) != 1 || len(hooks[0].Hooks) != 1 || !strings.Contains(hooks[0].Hooks[0].Command, "chat-session --dir '"+run.Dir+"'") {
		t.Fatalf("chat-settings.json hooks = %+v, want a SessionStart chat-session hook for %s", settings.Hooks, run.Dir)
	}
	for _, call := range h.Calls {
		if strings.HasPrefix(call, "Send ") {
			t.Fatalf("claude chat without --message should not Send a bootstrap prompt; calls = %q", h.Calls)
		}
	}
	saved, err = readChatFile(run.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Terminal != chatName(run) || saved.Agent != "claude" || !sessionIDRe.MatchString(saved.Session) {
		t.Fatalf("chat.json = %+v, want terminal %q, agent claude, and a session", saved, chatName(run))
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

// TestChatMessageStartsNewChat checks that --message on a new chat is delivered via hc.Send after the prompt path.
func TestChatMessageStartsNewChat(t *testing.T) {
	e, h, run := chatSetup(t)
	if code, _, errOut := runCmd(e, "chat", "--message", "summarise the run"); code != 0 {
		t.Fatalf("chat exit %d: %s", code, errOut)
	}
	argv := h.runs[0].Argv
	if slices.Contains(argv, "summarise the run") {
		t.Fatalf("argv = %q: message should be delivered via hc.Send, not argv", argv)
	}
	wantSend := "Send " + chatName(run) + " summarise the run"
	if !slices.Contains(h.Calls, wantSend) {
		t.Fatalf("calls = %q, want %q", h.Calls, wantSend)
	}
}

// TestChatWithAgentFlag checks --agent selection (such as agy) and refusal of unknown agents.
func TestChatWithAgentFlag(t *testing.T) {
	e, h, run := chatSetup(t)
	if code, _, errOut := runCmd(e, "chat", "--agent", "nope"); code != 1 || !strings.Contains(errOut, "is not an agent") {
		t.Fatalf("unknown agent: exit %d, stderr %q, want refusal", code, errOut)
	}
	if len(h.runs) != 0 {
		t.Fatalf("unknown agent opened %d terminals", len(h.runs))
	}

	code, _, errOut := runCmd(e, "chat", "--agent", "agy", "--model", "gemini-4-neon-high", "--", "--verbose")
	if code != 0 {
		t.Fatalf("chat --agent agy exit %d: %s", code, errOut)
	}
	if len(h.runs) != 1 {
		t.Fatalf("hc run calls = %d, want 1", len(h.runs))
	}
	promptPath := filepath.Join(run.Dir, "chat-prompt.md")
	wantEnv := []string{"FORGE_RUN=" + run.Dir, "FORGE_CHAT_DIR=" + run.Dir, "FORGE_CHAT_PROMPT=" + promptPath}
	envArgs := h.runs[0].Argv[5:]
	if len(envArgs) < 5 || !slices.Equal(envArgs[:3], wantEnv) || !strings.HasPrefix(envArgs[3], "PATH=") {
		t.Fatalf("env args = %q, want %q and PATH=...", envArgs, wantEnv)
	}
	wantCmd := []string{"agy", "--model", "gemini-4-neon-high", "--verbose"}
	if !slices.Equal(envArgs[4:], wantCmd) {
		t.Fatalf("command args = %q, want %q", envArgs[4:], wantCmd)
	}
	for _, call := range h.Calls {
		if strings.HasPrefix(call, "Send ") {
			t.Fatalf("agy chat without --message should not Send a bootstrap prompt; calls = %q", h.Calls)
		}
	}
	saved, err := readChatFile(run.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Agent != "agy" || saved.Terminal != chatName(run) {
		t.Fatalf("chat.json = %+v, want agent agy and terminal %q", saved, chatName(run))
	}
}

// TestChatAgyResumesSavedSession checks that agy gets --resume only when its saved session exists in the brain folder,
// and that a message is the only thing that is sent.
func TestChatAgyResumesSavedSession(t *testing.T) {
	e, h, run := chatSetup(t)
	brain := t.TempDir()
	vars := map[string]string{"FORGE_AGY_BRAIN_DIR": brain}
	e.Getenv = func(k string) string { return vars[k] }
	if err := writeChatFile(run.Dir, chatFile{Agent: "agy", Session: oldSession}); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := runCmd(e, "chat"); code != 0 {
		t.Fatalf("chat exit %d: %s", code, errOut)
	}
	if slices.Contains(h.runs[0].Argv, "--resume") {
		t.Fatalf("argv = %q: the session has no folder in the brain, so there is nothing to resume", h.runs[0].Argv)
	}
	if err := os.MkdirAll(filepath.Join(brain, oldSession), 0o755); err != nil {
		t.Fatal(err)
	}
	h.Infos[chatName(run)] = hc.Info{State: "exited"}
	if code, _, errOut := runCmd(e, "chat", "--message", "carry on"); code != 0 {
		t.Fatalf("second chat exit %d: %s", code, errOut)
	}
	if got := argAfter(h.runs[1].Argv, "--resume"); got != oldSession {
		t.Fatalf("--resume = %q, want %q; argv = %q", got, oldSession, h.runs[1].Argv)
	}
	if want := "Send " + chatName(run) + " carry on"; !slices.Contains(h.Calls, want) {
		t.Fatalf("calls = %q, want %q", h.Calls, want)
	}
	for _, call := range h.Calls {
		if strings.Contains(call, "and follow it") {
			t.Fatalf("calls = %q: the chat must not send a Read prompt", h.Calls)
		}
	}
	if saved, _ := readChatFile(run.Dir); saved.Session != oldSession || saved.Agent != "agy" {
		t.Fatalf("chat.json = %+v, want the session and agent kept", saved)
	}
}

// TestChatClaudeResumesSavedSession checks that claude resumes a session that it saved, and starts it with
// --session-id when it saved none.
func TestChatClaudeResumesSavedSession(t *testing.T) {
	e, h, run := chatSetup(t)
	cfg := t.TempDir()
	vars := map[string]string{"CLAUDE_CONFIG_DIR": cfg}
	e.Getenv = func(k string) string { return vars[k] }
	if err := writeChatFile(run.Dir, chatFile{Agent: "claude", Session: oldSession}); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := runCmd(e, "chat"); code != 0 {
		t.Fatalf("chat exit %d: %s", code, errOut)
	}
	if got := argAfter(h.runs[0].Argv, "--session-id"); got != oldSession || slices.Contains(h.runs[0].Argv, "--resume") {
		t.Fatalf("argv = %q, want --session-id %s with no --resume", h.runs[0].Argv, oldSession)
	}
	writeFile(t, filepath.Join(cfg, "projects", "p1", oldSession+".jsonl"), "{}\n")
	h.Infos[chatName(run)] = hc.Info{State: "exited"}
	if code, _, errOut := runCmd(e, "chat"); code != 0 {
		t.Fatalf("second chat exit %d: %s", code, errOut)
	}
	if got := argAfter(h.runs[1].Argv, "--resume"); got != oldSession || slices.Contains(h.runs[1].Argv, "--session-id") {
		t.Fatalf("argv = %q, want --resume %s with no --session-id", h.runs[1].Argv, oldSession)
	}
}

// TestChatSessionLockRefusesOtherAgent checks the harness lock: a run that has a saved chat session refuses
// --agent with another agent, also when the terminal is dead, and names forge handoff. The same agent is allowed.
func TestChatSessionLockRefusesOtherAgent(t *testing.T) {
	e, h, run := chatSetup(t)
	if err := writeChatFile(run.Dir, chatFile{Terminal: "t-dead", Agent: "claude", Session: oldSession}); err != nil {
		t.Fatal(err)
	}
	code, _, errOut := runCmd(e, "chat", "--agent", "agy")
	if code != 1 || !strings.Contains(errOut, "already has a claude chat session") || !strings.Contains(errOut, "forge handoff") {
		t.Fatalf("exit %d, stderr %q, want a refusal that names claude and forge handoff", code, errOut)
	}
	if len(h.runs) != 0 {
		t.Fatalf("a refused chat opened %d terminals", len(h.runs))
	}
	// A saved session with no agent belongs to the chat default.
	if err := writeChatFile(run.Dir, chatFile{Session: oldSession}); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := runCmd(e, "chat", "--agent", "agy"); code != 1 || !strings.Contains(errOut, "already has a claude chat session") {
		t.Fatalf("exit %d, stderr %q, want the default agent to be claude", code, errOut)
	}
	if code, _, errOut := runCmd(e, "chat", "--agent", "claude"); code != 0 {
		t.Fatalf("the same agent: exit %d: %s", code, errOut)
	}
	// With no session, the agent can change.
	if err := writeChatFile(run.Dir, chatFile{Agent: "claude"}); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := runCmd(e, "chat", "--agent", "agy"); code != 0 {
		t.Fatalf("no session: exit %d: %s", code, errOut)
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
	t.Setenv("FORGE_TRUST_WAIT_MS", "1")
	repo := newRepo(t)
	e, _ := testEnv(t, repo, nil)
	writeFile(t, filepath.Join(e.Home, "roles", "chat.md"), "CHAT ROLE TEXT\n")
	h := &chatHC{Fake: &hc.Fake{
		Infos:   map[string]hc.Info{},
		Screens: map[string][]string{hc.TerminalName("old-4", 0, "chat", 1): {"❯ \n"}},
	}}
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
	if want := []string{"/bin/zsh", "-ilc", `exec "$@"`, "forge-chat", "env"}; !slices.Equal(opts.Argv[:min(5, len(opts.Argv))], want) {
		t.Fatalf("argv starts with %q, want %q", opts.Argv[:min(5, len(opts.Argv))], want)
	}
	envArgs := opts.Argv[5:]
	if len(envArgs) < 3 || envArgs[0] != "FORGE_RUN="+oldDir || !strings.HasPrefix(envArgs[1], "PATH=") || envArgs[2] != "claude" {
		t.Fatalf("env args = %q, want FORGE_RUN=%s, PATH=..., and claude", envArgs, oldDir)
	}
	chatDir := filepath.Join(filepath.Dir(os.Getenv("FORGE_REGISTRY")), "chats", "old-4")
	promptPath := filepath.Join(chatDir, "chat-prompt.md")
	if got := argAfter(envArgs, "--append-system-prompt-file"); got != promptPath {
		t.Fatalf("--append-system-prompt-file = %q, want %q", got, promptPath)
	}
	if got := argAfter(envArgs, "--settings"); got != filepath.Join(chatDir, "chat-settings.json") {
		t.Fatalf("--settings = %q, want the file in the chat folder", got)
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
	for _, call := range h.Calls {
		if strings.HasPrefix(call, "Send ") {
			t.Fatalf("claude chat without --message should not Send a bootstrap prompt; calls = %q", h.Calls)
		}
	}
	saved, err := readChatFile(chatDir)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Terminal != name {
		t.Fatalf("chat.json = %+v, want terminal %q", saved, name)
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

// TestChatLiveRefusesDifferentAgent checks that a live chat refuses --agent when it names a different agent,
// both when chat.json leaves Agent empty (resolved via chat role) and when chat.json names an agent.
func TestChatLiveRefusesDifferentAgent(t *testing.T) {
	e, h, run := chatSetup(t)
	if code, _, errOut := runCmd(e, "chat"); code != 0 {
		t.Fatalf("first chat exit %d: %s", code, errOut)
	}
	h.Infos[chatName(run)] = hc.Info{State: "live"}

	code, _, errOut := runCmd(e, "chat", "--agent", "agy")
	if code != 1 || !strings.Contains(errOut, "is live on claude, and the agent can change only at its start: close the chat first") || !strings.Contains(errOut, "forge handoff") {
		t.Fatalf("live chat with --agent agy: exit %d, stderr %q, want refusal naming claude", code, errOut)
	}
	if len(h.runs) != 1 {
		t.Fatalf("hc run calls = %d, want 1", len(h.runs))
	}

	if code, out, errOut := runCmd(e, "chat", "--agent", "claude"); code != 0 || !strings.Contains(out, "chat already running") {
		t.Fatalf("live chat with matching --agent claude: exit %d, stdout %q, stderr %q", code, out, errOut)
	}

	// A live agy chat refuses claude too. This chat has no session, so it can restart on another agent first.
	h.Infos[chatName(run)] = hc.Info{State: "exited"}
	if err := writeChatFile(run.Dir, chatFile{}); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := runCmd(e, "chat", "--agent", "agy"); code != 0 {
		t.Fatalf("restart with --agent agy exit %d: %s", code, errOut)
	}
	h.Infos[chatName(run)] = hc.Info{State: "live"}

	code, _, errOut = runCmd(e, "chat", "--agent", "claude")
	if code != 1 || !strings.Contains(errOut, "is live on agy, and the agent can change only at its start: close the chat first") || !strings.Contains(errOut, "forge handoff") {
		t.Fatalf("live agy chat with --agent claude: exit %d, stderr %q, want refusal naming agy and forge handoff", code, errOut)
	}
}

// TestChatStartRefusesStuckDialog checks that startChat refuses when WaitAndSend reports a stuck start dialog.
func TestChatStartRefusesStuckDialog(t *testing.T) {
	e, h, run := chatSetup(t)
	h.Screens[chatName(run)] = []string{"Yes, add it\nNo, exit\n"}

	code, _, errOut := runCmd(e, "chat")
	if code != 1 || !strings.Contains(errOut, "stopped at a start dialog; open it to answer") {
		t.Fatalf("stuck start dialog: exit %d, stderr %q, want stuck dialog refusal", code, errOut)
	}
	if slices.ContainsFunc(h.Calls, func(c string) bool { return strings.HasPrefix(c, "Send ") }) {
		t.Fatalf("Send should not run when the start dialog is stuck: calls = %q", h.Calls)
	}
}

// sessionDuringRunHC writes a session into chat.json during Run, simulating Agy's SessionStart hook
// firing before Hc.Run returns.
type sessionDuringRunHC struct {
	*chatHC
	place   string
	session string
}

// Run writes the session into chat.json as the child process hook would, then runs the embedded chatHC.
func (s *sessionDuringRunHC) Run(opts hc.RunOptions) (string, map[string]any, error) {
	cur, err := readChatFile(s.place)
	if err != nil {
		return "", nil, err
	}
	cur.Session = s.session
	if err := writeChatFile(s.place, cur); err != nil {
		return "", nil, err
	}
	return s.chatHC.Run(opts)
}

// TestChatPreservesConcurrentAgySession checks that startChatWithFocus preserves a session ID written
// into chat.json by Agy's SessionStart hook while Hc.Run is executing, alongside the new terminal.
func TestChatPreservesConcurrentAgySession(t *testing.T) {
	e, h, run := chatSetup(t)
	e.Hc = &sessionDuringRunHC{
		chatHC:  h,
		place:   run.Dir,
		session: oldSession,
	}
	if code, _, errOut := runCmd(e, "chat", "--agent", "agy"); code != 0 {
		t.Fatalf("chat --agent agy exit %d: %s", code, errOut)
	}
	saved, err := readChatFile(run.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Session != oldSession {
		t.Fatalf("chat.json session = %q, want %q", saved.Session, oldSession)
	}
	if saved.Terminal != chatName(run) {
		t.Fatalf("chat.json terminal = %q, want %q", saved.Terminal, chatName(run))
	}
	if saved.Agent != "agy" {
		t.Fatalf("chat.json agent = %q, want agy", saved.Agent)
	}
}
