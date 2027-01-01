package cli

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"forge/internal/agent"
	"forge/internal/hc"
	"forge/internal/refs"
	"forge/internal/rules"
	"forge/internal/store"
	"forge/internal/view"
)

// sessionIDRe matches a claude session id, which is a UUID.
var sessionIDRe = regexp.MustCompile(`^[0-9a-f-]{36}$`)

// oldFollowupNote is the paragraph of the chat prompt that tells the user how to continue an old run.
const oldFollowupNote = "This run is from the earlier forge. It cannot continue. To have forge do more work on it, send a follow-up: `forge followup %s \"<text>\"`. That creates a new run, which starts at EXPLORE in auto mode with this run's spec as input."

// chatFile is chat.json: the chat terminal of the run, the selected agent, and any saved parameters.
// A new run keeps it in its run folder. An old run keeps it in the state folder, because its folder is read-only.
type chatFile struct {
	Terminal string `json:"terminal"`
	Tab      string `json:"tab,omitempty"`
	Space    string `json:"space,omitempty"`
	Agent    string `json:"agent,omitempty"`
	Session  string `json:"session"`
	// Params are the agent parameters that the user gave for the chat, for example --model fable. The next
	// start of the chat uses them again, until the user gives other ones. The row chat of the models file is
	// not kept here: it is read at each start.
	Params []string `json:"params,omitempty"`
	// Cwd is the folder where a grid starts. It is empty for the chat of a run, which starts in the worktree.
	Cwd string `json:"cwd,omitempty"`
	// Program is the agent in front of a normal terminal that became the grid. The shell of such a terminal stays
	// when the agent ends. It is empty for a terminal that forge started: that one ends with its agent.
	Program string `json:"program,omitempty"`
}

// chatUse is the usage line of forge chat.
const chatUse = "forge chat [--run <dir>] [--open] [--focus] [--message <text>] [--agent <name>] [--model <name>] [--effort <level>] [-- <agent parameters>]"

// chatOwnFlags are the flags that forge sets for the chat itself, and the flags that would end the chat at once
// or start another conversation. The user cannot pass them as parameters.
var chatOwnFlags = []string{
	"--resume", "-r", "--continue", "-c", "--session-id", "--settings", "--append-system-prompt-file",
	"--setting-sources", "--mcp-config", "--add-dir", "--print", "-p",
}

// chatParams reads the agent parameters of a forge chat command: --model and --effort first, then the words after
// "--". given is false when the command names none of them, so the chat keeps the parameters that it had. A "--"
// with no word after it gives the empty list on purpose: the chat then forgets the parameters that it kept.
func chatParams(model, effort string, extra []string, hasExtra bool) (params []string, given bool, err error) {
	if model != "" {
		if !rules.ValidModelName(model) {
			return nil, false, refusef("%q is not a model name", model)
		}
		params = append(params, "--model", model)
	}
	if effort != "" {
		if !rules.ValidEffort(effort) {
			return nil, false, refusef("the effort %q is not one of %s", effort, strings.Join(rules.Efforts(), ", "))
		}
		params = append(params, "--effort", effort)
	}
	if len(extra) > 0 && !strings.HasPrefix(extra[0], "-") {
		return nil, false, refusef("the agent parameters must start with a flag, and %q is none: the agent would read it as the first message", extra[0])
	}
	for _, word := range extra {
		name, _, _ := strings.Cut(word, "=")
		if slices.Contains(chatOwnFlags, name) {
			return nil, false, refusef("the parameter %s is not allowed: forge sets it for the chat, or it would not start the chat of the run", name)
		}
	}
	params = append(params, extra...)
	return params, model != "" || effort != "" || hasExtra, nil
}

// startParams returns the agent parameters of a chat start: the ones that chat.json keeps, else the row chat of
// the models file.
func (e Env) startParams(chat chatFile) []string {
	return e.startParamsFor("", chat)
}

// startParamsFor returns the agent parameters of a chat start for runDir: the ones that chat.json keeps,
// else the resolved chat model and effort for runDir.
func (e Env) startParamsFor(runDir string, chat chatFile) []string {
	if len(chat.Params) > 0 {
		return chat.Params
	}
	return e.roleChatParams(runDir)
}

// roleChatParams returns the parameters from the row chat of the models file (with per-run overrides for runDir):
// the model, the effort, or both. A models file with a fault gives none, so the chat still starts.
func (e Env) roleChatParams(runDir string) []string {
	choice, err := rules.ResolveModel(e.Home, runDir, rules.ChatRole)
	if err != nil {
		return nil
	}
	var params []string
	if choice.Model != "" {
		params = append(params, "--model", choice.Model)
	}
	if choice.Effort != "" {
		params = append(params, "--effort", choice.Effort)
	}
	return params
}

// chatValued and chatBoolean are the flags that forge chat and forge grid share.
var (
	chatValued  = []string{"message", "agent", "model", "effort"}
	chatBoolean = []string{"open", "focus"}
)

// chatAsk is what a command asks of a chat: show it, start it, or send it a message.
type chatAsk struct {
	agent       string
	params      []string
	paramsGiven bool
	message     string
	hasMessage  bool
	open, focus bool
}

// readChatAsk reads the flags of forge chat or forge grid, and checks the ones that both share. valued and boolean are
// the own flags of the command, and use is its usage line.
func (e Env) readChatAsk(args, valued, boolean []string, use string) (flagSet, chatAsk, error) {
	// The words after "--" are parameters for the agent, so the flags of forge are read only before it.
	var extra []string
	cut := slices.Index(args, "--")
	if cut >= 0 {
		args, extra = args[:cut], args[cut+1:]
	}
	f, err := parseArgs(args, slices.Concat(valued, chatValued), slices.Concat(boolean, chatBoolean))
	if err != nil {
		return f, chatAsk{}, err
	}
	if len(f.pos) > 0 {
		return f, chatAsk{}, usagef("%s", use)
	}
	ask := chatAsk{
		agent: f.get("agent"), message: f.get("message"), hasMessage: len(f.all("message")) > 0,
		open: f.flag("open"), focus: f.flag("focus"),
	}
	if ask.agent != "" {
		agents, err := rules.ReadAgents(e.Home)
		if err != nil {
			return f, ask, refusef("%v", err)
		}
		if _, ok := agents.Agents[ask.agent]; !ok {
			return f, ask, refusef("%q is not an agent (the agents are %s)", ask.agent, strings.Join(agents.AgentNames(), ", "))
		}
	}
	if ask.params, ask.paramsGiven, err = chatParams(f.get("model"), f.get("effort"), extra, cut >= 0); err != nil {
		return f, ask, err
	}
	if ask.hasMessage && strings.TrimSpace(ask.message) == "" {
		return f, ask, refusef("the chat message is empty")
	}
	if strings.HasPrefix(ask.message, "-") {
		return f, ask, refusef("a chat message cannot start with -: it would be read as a flag")
	}
	return f, ask, nil
}

// cmdChat starts the configured chat agent in a herdr-app terminal, in the run's worktree. A chat terminal
// that is still live is reused. The chat is not a forge worker: it gets no forge mode, no node, no bypass
// mode, and no deny list.
func cmdChat(e Env, args []string, out io.Writer) error {
	f, ask, err := e.readChatAsk(args, []string{"run"}, nil, chatUse)
	if err != nil {
		return err
	}
	run, old, err := e.findRun(f.get("run"))
	if err != nil {
		return err
	}
	place, cwd := run.Dir, run.Worktree
	if old {
		if run, cwd, err = oldChatRun(run.Dir); err != nil {
			return err
		}
		if place, err = oldChatFolder(run.ID); err != nil {
			return err
		}
		if err := os.MkdirAll(place, 0o755); err != nil {
			return fmt.Errorf("make the chat folder %s: %w", place, err)
		}
	}
	start := func(chat chatFile) (string, error) {
		return e.startChatWithFocus(run, place, cwd, chat, e.startParamsFor(run.Dir, chat), ask.message, ask.hasMessage, ask.focus)
	}
	return e.serveChat(ask, "run", run.Dir, place, start, out)
}

// serveChat shows the live chat of place, or starts one with start. subject says in the messages what the chat is
// about: a run or a grid. runDir is the run folder, or "" for a grid.
func (e Env) serveChat(ask chatAsk, subject, runDir, place string, start func(chatFile) (string, error), out io.Writer) error {
	chat, err := readChatFile(place)
	if err != nil {
		return err
	}
	terminal, live := chat.Terminal, e.chatLive(chat)
	// A chat that has a saved session belongs to one agent. The session of one agent cannot resume in another,
	// so the agent changes only after forge handoff clears the session.
	if ask.agent != "" && (live || chat.Session != "") {
		saved := e.savedChatAgent(runDir, chat)
		if ask.agent != saved {
			if live {
				return refusef("the chat %s of this %s is live on %s, and the agent can change only at its start: close the chat first, then run forge handoff to switch to %s", terminal, subject, saved, ask.agent)
			}
			return refusef("this %s already has a %s chat session: run forge handoff first to switch to %s", subject, saved, ask.agent)
		}
	}
	state := "already running"
	if !live {
		state = "started"
		if ask.agent != "" {
			chat.Agent = ask.agent
		}
		// The parameters of the command win, and chat.json keeps them for the next start. Else the chat uses the
		// ones that it keeps. A chat that keeps none takes the row chat of the models file, as the file is now.
		if ask.paramsGiven {
			chat.Params = ask.params
		}
		if terminal, err = start(chat); err != nil {
			return err
		}
	} else {
		if ask.paramsGiven && !slices.Equal(ask.params, chat.Params) {
			return refusef("the chat %s of this %s is live, and the agent takes these parameters only at its start: close the chat first, or change the model in the chat with /model", terminal, subject)
		}
		if ask.hasMessage {
			if err := e.Hc.Send(terminal, ask.message); err != nil {
				return refusef("could not send the message to the chat %s: %v", terminal, err)
			}
		}
	}
	if ask.open {
		if err := e.Hc.Focus(terminal); err != nil {
			return refusef("the chat %s runs, but it could not be shown: %v", terminal, err)
		}
	}
	fmt.Fprintf(out, "chat %s: %s\n", state, terminal)
	return nil
}

// chatLive reports whether the agent of a chat still runs. In a normal terminal that became the grid, the agent must
// be in front: after it ends, the shell would run a message as a command.
func (e Env) chatLive(chat chatFile) bool {
	if chat.Terminal == "" || !hc.IsLive(e.Hc, chat.Terminal) {
		return false
	}
	if chat.Program == "" {
		return true
	}
	info, err := e.Hc.Get(chat.Terminal)
	return err == nil && info.Program == chat.Program
}

// oldChatRun returns the fields of an old run that a chat needs, as a store.Run, and the folder where the
// chat starts. The chat starts in the worktree of the run when that folder exists, else in its main checkout.
func oldChatRun(dir string) (store.Run, string, error) {
	f, err := readOldRun(dir)
	if err != nil {
		return store.Run{}, "", err
	}
	run := store.Run{
		ID: f.Ticket, Branch: f.Branch, Main: f.Main, Worktree: f.Worktree,
		Mode: f.Mode, Repos: oldRepos(f), Dir: dir,
	}
	if run.ID == "" {
		run.ID = filepath.Base(dir)
	}
	cwd := f.Worktree
	if !isDir(cwd) {
		cwd = f.Main
	}
	if !isDir(cwd) {
		return store.Run{}, "", refusef("the old run has no folder to start the chat in: %s", cwd)
	}
	return run, cwd, nil
}

// oldChatFolder returns the folder of the chat files of an old run: <state>/chats/<key>.
// The key is the ticket of the old run.
func oldChatFolder(key string) (string, error) {
	state, err := store.StateDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(state, "chats", key), nil
}

// oldChatFile returns the chat.json path of an old run. It does not make the folder.
func oldChatFile(dir, key string) (string, error) {
	if key == "" {
		key = filepath.Base(dir)
	}
	folder, err := oldChatFolder(key)
	if err != nil {
		return "", err
	}
	return filepath.Join(folder, "chat.json"), nil
}

// chatAgent resolves the agent of the chat: name when set, else the chat role from per-run overrides and
// agents.json, falling back to the built-in default agent on any read error. It returns the agent name and profile.
func (e Env) chatAgent(runDir, name string) (string, rules.AgentProfile) {
	if name != "" {
		agents, err := rules.ReadAgents(e.Home)
		if err != nil {
			agents = rules.DefaultAgents()
		}
		if p, ok := agents.Agents[name]; ok {
			return name, p
		}
		n, p := agents.For(rules.ChatRole)
		return n, p
	}
	n, p, err := rules.ResolveAgent(e.Home, runDir, rules.ChatRole)
	if err != nil {
		n, p = rules.DefaultAgents().For(rules.ChatRole)
	}
	return n, p
}

// savedChatAgent returns the agent that the chat of a run belongs to: chat.json names it, else the chat default.
func (e Env) savedChatAgent(runDir string, chat chatFile) string {
	name, _ := e.chatAgent(runDir, chat.Agent)
	return name
}

// chatTabTitle returns the herdr-app tab name for a run's chat.
func chatTabTitle(run store.Run) string {
	return "Forge: " + firstOf(run.Title, run.ID, "New chat")
}

// splitModelEffort pulls --model and --effort values out of params and returns them alongside
// any remaining extra flags.
func splitModelEffort(params []string) (model, effort string, extra []string) {
	for i := 0; i < len(params); i++ {
		switch {
		case params[i] == "--model" && i+1 < len(params):
			model = params[i+1]
			i++
		case strings.HasPrefix(params[i], "--model="):
			model = strings.TrimPrefix(params[i], "--model=")
		case params[i] == "--effort" && i+1 < len(params):
			effort = params[i+1]
			i++
		case strings.HasPrefix(params[i], "--effort="):
			effort = strings.TrimPrefix(params[i], "--effort=")
		default:
			extra = append(extra, params[i])
		}
	}
	return model, effort, extra
}

// startChat writes the prompt of the chat into place, starts the configured agent in a new terminal
// in cwd, records the terminal in place/chat.json, waits for trust dialogs, and sends the prompt path
// (plus message when hasMessage). params are the parameters of this start. chat.Params are the ones that
// the user gave, which chat.json keeps.
func (e Env) startChat(run store.Run, place, cwd string, chat chatFile, params []string, message string, hasMessage bool) (string, error) {
	return e.startChatWithFocus(run, place, cwd, chat, params, message, hasMessage, false)
}

// startChatWithFocus is like startChat, and passes focus when starting inside a herdr-app tab.
func (e Env) startChatWithFocus(run store.Run, place, cwd string, chat chatFile, params []string, message string, hasMessage bool, focus bool) (string, error) {
	prompt, err := e.chatPrompt(run)
	if err != nil {
		return "", err
	}
	return e.launchChat(chatStart{
		run: run, place: place, cwd: cwd, prompt: prompt, dirs: chatDirs(run, cwd), chat: chat,
		params: params, message: message, hasMessage: hasMessage, focus: focus, try: 1,
	})
}

// chatStart is one start of a chat.
type chatStart struct {
	// run gives the chat its id, title, and space. A grid has a run with no folder.
	run store.Run
	// place is the folder of chat.json and of the prompt file. cwd is the folder where the agent starts.
	place, cwd string
	// prompt is the text that the agent starts with. dirs are the other folders that claude gets with --add-dir.
	prompt string
	dirs   []string
	// chat is the chat.json before the start. params are the agent parameters of this start.
	chat   chatFile
	params []string
	// message is the first message, when hasMessage is true.
	message    string
	hasMessage bool
	// focus starts the chat in a tab of herdr-app.
	focus bool
	// try is the number in the terminal name.
	try int
}

// launchChat starts the agent of a chat in a new terminal and records it in chat.json. See startChat.
func (e Env) launchChat(s chatStart) (string, error) {
	run, place, cwd, chat, params := s.run, s.place, s.cwd, s.chat, s.params
	message, hasMessage, focus := s.message, s.hasMessage, s.focus
	var err error
	promptPath := filepath.Join(place, "chat-prompt.md")
	if err := os.WriteFile(promptPath, []byte(s.prompt), 0o644); err != nil {
		return "", fmt.Errorf("write %s: %w", promptPath, err)
	}
	agentName, profile := e.chatAgent(run.Dir, chat.Agent)
	chat.Agent = agentName
	command := filepath.Base(profile.Command)
	model, effort, extraParams := splitModelEffort(params)
	pathEnv := "PATH=" + rules.AgentPath(e.loginPath)
	var argv []string
	var readPrompt bool
	switch command {
	case "claude":
		session := chat.Session
		if !sessionIDRe.MatchString(session) {
			if session, err = newSessionID(); err != nil {
				return "", err
			}
		}
		chat.Session = session
		resume := sessionSaved(session, e.claudeProjects())
		if err := writeChatFile(place, chatFile{Agent: chat.Agent, Session: chat.Session, Params: chat.Params, Cwd: chat.Cwd}); err != nil {
			return "", err
		}
		settingsPath := filepath.Join(place, "chat-settings.json")
		settings, err := json.MarshalIndent(map[string]any{
			"env":   map[string]string{"FORGE_RUN": run.Dir, "PATH": rules.AgentPath(e.loginPath)},
			"hooks": e.chatSessionHook(place),
		}, "", "  ")
		if err != nil {
			return "", fmt.Errorf("encode chat settings: %w", err)
		}
		if err := os.WriteFile(settingsPath, append(settings, '\n'), 0o644); err != nil {
			return "", fmt.Errorf("write %s: %w", settingsPath, err)
		}
		argv = []string{"env", "FORGE_RUN=" + run.Dir, pathEnv, profile.Command}
		argv = append(argv, profile.ChatArgsFor(model, effort)...)
		if registry := agent.DefaultRegistry(); exists(registry) {
			argv = append(argv, "--mcp-config", registry)
		}
		if resume {
			argv = append(argv, "--resume", session)
		} else {
			argv = append(argv, "--session-id", session)
		}
		if len(s.dirs) > 0 {
			argv = append(argv, "--add-dir")
			argv = append(argv, s.dirs...)
		}
		argv = append(argv, "--settings", settingsPath, "--append-system-prompt-file", promptPath)
	default:
		// agy gets the prompt from its SessionStart hook (forge chat-session --from-env) and saves its session
		// there. Any other agent has no hook, so it is told to read the prompt file.
		if err := writeChatFile(place, chatFile{Agent: chat.Agent, Session: chat.Session, Params: chat.Params, Cwd: chat.Cwd}); err != nil {
			return "", err
		}
		argv = []string{"env", "FORGE_RUN=" + run.Dir, "FORGE_CHAT_DIR=" + place, "FORGE_CHAT_PROMPT=" + promptPath, pathEnv, profile.Command}
		argv = append(argv, profile.ChatArgsFor(model, effort)...)
		if command == "agy" {
			if sessionIDRe.MatchString(chat.Session) && agySessionSaved(chat.Session, e.agyBrain()) {
				argv = append(argv, "--resume", chat.Session)
			}
		} else {
			readPrompt = true
		}
	}
	argv = append(argv, extraParams...)
	shellArgv := loginShellArgv(e.env("SHELL"), argv)
	var terminal string
	if focus {
		if tr, ok := e.Hc.(hc.TabRunner); ok {
			t, tab, tabErr := tr.RunInTab(hc.TabRunOptions{
				Space: run.Space,
				Name:  chatTabTitle(run),
				Cwd:   cwd,
				Label: run.ID + "/chat",
				Focus: focus,
				Argv:  shellArgv,
			})
			if tabErr == nil && t != "" {
				terminal = t
				chat.Tab = tab
				chat.Space = run.Space
			} else if tabErr != nil {
				return "", refusef("open chat tab: %v", tabErr)
			}
		}
	}
	if terminal == "" {
		var runErr error
		terminal, _, runErr = e.Hc.Run(hc.RunOptions{
			Name:     hc.TerminalName(run.ID, 0, "chat", s.try),
			Cwd:      cwd,
			Label:    run.ID + "/chat",
			Detached: true,
			Argv:     shellArgv,
		})
		if runErr != nil {
			return "", refusef("start the chat: %v", runErr)
		}
		chat.Tab = ""
	}
	if chat.Session == "" {
		if latest, err := readChatFile(place); err == nil && latest.Session != "" {
			chat.Session = latest.Session
		}
	}
	if err := writeChatFile(place, chatFile{Terminal: terminal, Tab: chat.Tab, Space: chat.Space, Agent: chat.Agent, Session: chat.Session, Params: chat.Params, Cwd: chat.Cwd}); err != nil {
		return "", err
	}
	var initialPrompt string
	if readPrompt {
		initialPrompt = "Read " + promptPath + " and follow it."
		if hasMessage {
			initialPrompt += "\n\n" + message
		}
	} else if hasMessage {
		initialPrompt = message
	}
	starter := agent.New(e.Hc)
	_, stuck, _, err := agent.WaitAndSend(e.Hc, terminal, initialPrompt, starter.TrustWait, starter.Sleep, starter.Now)
	if err != nil {
		return "", refusef("send the chat prompt: %v", err)
	}
	if stuck {
		return "", refusef("the chat %s stopped at a start dialog; open it to answer", terminal)
	}
	return terminal, nil
}

// loginShellArgv returns argv started by the user's login shell, as an interactive shell. So the program gets the
// values of the user's shell files, for example the secrets that an MCP server of the registry reads from the
// environment. The shell replaces itself with the program. The arguments are passed as they are: the shell
// reads no argument as code, and it uses no alias.
func loginShellArgv(shell string, argv []string) []string {
	if shell == "" {
		shell = "/bin/zsh"
	}
	return append([]string{shell, "-ilc", `exec "$@"`, "forge-chat"}, argv...)
}

// chatPrompt returns the chat prompt: the role text, then the paths of this run and the status now.
// An old run gets its own paths, and the note on how to continue it.
func (e Env) chatPrompt(run store.Run) (string, error) {
	old := view.IsOldRun(run.Dir)
	role, err := os.ReadFile(filepath.Join(e.Home, "roles", "chat.md"))
	if err != nil {
		return "", fmt.Errorf("read the chat role: %w", err)
	}
	st, err := statusOf(run, old, 0)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString(strings.TrimSpace(string(role)))
	b.WriteString("\n\n## This run\n\n")
	if old {
		oldRunLines(&b, run)
	} else {
		if err := newRunLines(&b, run); err != nil {
			return "", err
		}
	}
	if index, ok := refs.IndexPath(run.Dir); ok {
		fmt.Fprintf(&b, "- References index: %s\n", index)
	}
	b.WriteString("\n## Status now\n\n")
	b.WriteString(view.Text(st))
	return b.String(), nil
}

// newRunLines writes the paths of a new run to the chat prompt.
func newRunLines(b *strings.Builder, run store.Run) error {
	fmt.Fprintf(b, "- Run folder: %s\n", run.Dir)
	fmt.Fprintf(b, "- Spec: %s\n", pathNote(run.SpecPath()))
	fmt.Fprintf(b, "- Laws: %s\n", pathNote(filepath.Join(run.LawsDir(), "laws.md")))
	if exists(run.ExploreDir()) {
		fmt.Fprintf(b, "- Explore folder: %s\n", run.ExploreDir())
	}
	n, found, err := newestReport(run)
	if err != nil {
		return err
	}
	if found {
		roundDir := run.RoundDir(n)
		fmt.Fprintf(b, "- Newest round with a report: %s\n", roundDir)
		fmt.Fprintf(b, "  - Report: %s\n", run.ReportPath(n))
		fmt.Fprintf(b, "  - Plan: %s\n", pathNote(run.PlanPath(n)))
		fmt.Fprintf(b, "  - PR: %s\n", pathNote(run.PRPath(n)))
		for _, r := range run.Repos {
			fmt.Fprintf(b, "  - PR for %s: %s\n", r.Name, pathNote(filepath.Join(roundDir, "PR-"+r.Name+".md")))
		}
	} else {
		b.WriteString("- Newest round with a report: none yet\n")
	}
	fmt.Fprintf(b, "- Worktree of the run: %s\n", run.Worktree)
	for _, r := range run.Repos {
		fmt.Fprintf(b, "- Repo %s: %s (%s)\n", r.Name, r.Worktree, branchNote(r))
	}
	return nil
}

// branchNote names the branch of a repo entry, and its pull request when forge pr add recorded one.
func branchNote(r store.Repo) string {
	if r.PR > 0 {
		return fmt.Sprintf("branch %s, pull request #%d", r.Branch, r.PR)
	}
	return "branch " + r.Branch
}

// oldRunLines writes the paths of an old run to the chat prompt, then the note on how to continue it.
func oldRunLines(b *strings.Builder, run store.Run) {
	fmt.Fprintf(b, "- Old run folder (read only): %s\n", run.Dir)
	if spec := view.OldSpecPath(run.Dir); spec != "" {
		fmt.Fprintf(b, "- Spec: %s\n", spec)
	} else {
		b.WriteString("- Spec: none\n")
	}
	if cycle := newestCycle(run.Dir); cycle != "" {
		fmt.Fprintf(b, "- Newest cycle: %s\n", cycle)
		if report := filepath.Join(cycle, "report.md"); exists(report) {
			fmt.Fprintf(b, "  - Report: %s\n", report)
		}
	} else {
		b.WriteString("- Newest cycle: none\n")
	}
	fmt.Fprintf(b, "- Worktree of the run: %s\n", run.Worktree)
	for _, r := range run.Repos {
		fmt.Fprintf(b, "- Repo %s: %s (branch %s)\n", r.Name, r.Worktree, r.Branch)
	}
	fmt.Fprintf(b, "\n"+oldFollowupNote+"\n", run.Dir)
}

// newestCycle returns the folder of the newest cycle of an old run, or "" when there is none.
// The cycle folders are named in order, so the last name is the newest.
func newestCycle(dir string) string {
	entries, err := os.ReadDir(filepath.Join(dir, "cycles"))
	if err != nil {
		return ""
	}
	last := ""
	for _, e := range entries {
		if e.IsDir() {
			last = e.Name()
		}
	}
	if last == "" {
		return ""
	}
	return filepath.Join(dir, "cycles", last)
}

// newestReport returns the number of the newest round that has a report.md, and whether one exists.
func newestReport(run store.Run) (int, bool, error) {
	rounds, err := store.Rounds(run)
	if err != nil {
		return 0, false, err
	}
	best, found := 0, false
	for _, n := range rounds {
		if exists(run.ReportPath(n)) && (!found || n > best) {
			best, found = n, true
		}
	}
	return best, found, nil
}

// pathNote returns p, and adds "(not written yet)" when nothing is at p. The path stays in the prompt either way.
func pathNote(p string) string {
	if exists(p) {
		return p
	}
	return p + " (not written yet)"
}

// chatDirs returns the run folder and the repo worktrees, without the working folder of the chat, and only
// the ones that exist. claude gets them with --add-dir.
func chatDirs(run store.Run, cwd string) []string {
	var dirs []string
	add := func(d string) {
		if d == "" || d == cwd || slices.Contains(dirs, d) || !exists(d) {
			return
		}
		dirs = append(dirs, d)
	}
	add(run.Dir)
	for _, r := range run.Repos {
		add(r.Worktree)
	}
	return dirs
}

// claudeProjects returns the folder where claude keeps its saved conversations.
func (e Env) claudeProjects() string {
	dir := e.env("CLAUDE_CONFIG_DIR")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			home = "."
		}
		dir = filepath.Join(home, ".claude")
	}
	return filepath.Join(dir, "projects")
}

// sessionSaved reports whether claude saved a conversation with this id in any project folder under root.
func sessionSaved(id, root string) bool {
	matches, _ := filepath.Glob(filepath.Join(root, "*", id+".jsonl"))
	return len(matches) > 0
}

// agyBrain returns the folder where agy keeps its conversations: FORGE_AGY_BRAIN_DIR, else
// ~/.gemini/antigravity-cli/brain.
func (e Env) agyBrain() string {
	if dir := e.env("FORGE_AGY_BRAIN_DIR"); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		home = "."
	}
	return filepath.Join(home, ".gemini", "antigravity-cli", "brain")
}

// agySessionSaved reports whether agy has a conversation with this id under root.
func agySessionSaved(id, root string) bool {
	return isDir(filepath.Join(root, id))
}

// newSessionID returns a random UUID version 4, which claude accepts as a session id.
func newSessionID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("make a session id: %w", err)
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

// readChatFile reads chat.json in folder dir. A missing file gives the zero value.
func readChatFile(dir string) (chatFile, error) {
	data, err := os.ReadFile(filepath.Join(dir, "chat.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return chatFile{}, nil
	}
	if err != nil {
		return chatFile{}, fmt.Errorf("read chat.json: %w", err)
	}
	var c chatFile
	if err := json.Unmarshal(data, &c); err != nil {
		return chatFile{}, refusef("chat.json is not valid JSON: %v", err)
	}
	return c, nil
}

// writeChatFile writes chat.json in folder dir atomically via a temp file.
func writeChatFile(dir string, c chatFile) error {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return fmt.Errorf("encode chat.json: %w", err)
	}
	path := filepath.Join(dir, "chat.json")
	f, err := os.CreateTemp(dir, "chat.json.tmp-*")
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	tmp := f.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmp)
		}
	}()
	if _, err := f.Write(append(data, '\n')); err != nil {
		_ = f.Close()
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := f.Chmod(0o644); err != nil {
		_ = f.Close()
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	cleanup = false
	return nil
}
