package cli

import (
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
}

// chatUse is the usage line of forge chat.
const chatUse = "forge chat [--run <dir>] [--open] [--focus] [--message <text>] [--agent <name>] [--model <name>] [--effort <level>] [-- <agent parameters>]"

// chatOwnFlags are the flags that would end the chat at once instead of starting an interactive session.
// The user cannot pass them as parameters.
var chatOwnFlags = []string{"--print", "-p"}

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

// cmdChat starts the configured chat agent in a herdr-app terminal, in the run's worktree. A chat terminal
// that is still live is reused. The chat is not a forge worker: it gets no forge mode, no node, no bypass
// mode, and no deny list.
func cmdChat(e Env, args []string, out io.Writer) error {
	// The words after "--" are parameters for the agent, so the flags of forge are read only before it.
	var extra []string
	cut := slices.Index(args, "--")
	if cut >= 0 {
		args, extra = args[:cut], args[cut+1:]
	}
	f, err := parseArgs(args, []string{"run", "message", "agent", "model", "effort"}, []string{"open", "focus"})
	if err != nil {
		return err
	}
	if len(f.pos) > 0 {
		return usagef("%s", chatUse)
	}
	agentName := f.get("agent")
	if agentName != "" {
		agents, err := rules.ReadAgents(e.Home)
		if err != nil {
			return refusef("%v", err)
		}
		if _, ok := agents.Agents[agentName]; !ok {
			return refusef("%q is not an agent (the agents are %s)", agentName, strings.Join(agents.AgentNames(), ", "))
		}
	}
	params, paramsGiven, err := chatParams(f.get("model"), f.get("effort"), extra, cut >= 0)
	if err != nil {
		return err
	}
	message, hasMessage := f.get("message"), len(f.all("message")) > 0
	if hasMessage && strings.TrimSpace(message) == "" {
		return refusef("the chat message is empty")
	}
	if strings.HasPrefix(message, "-") {
		return refusef("a chat message cannot start with -: it would be read as a flag")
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
	chat, err := readChatFile(place)
	if err != nil {
		return err
	}
	terminal, reused := chat.Terminal, true
	if terminal == "" || !hc.IsLive(e.Hc, terminal) {
		reused = false
		if agentName != "" {
			chat.Agent = agentName
		}
		// The parameters of the command win, and chat.json keeps them for the next start. Else the chat uses the
		// ones that it keeps. A chat that keeps none takes the row chat of the models file, as the file is now.
		if paramsGiven {
			chat.Params = params
		}
		if terminal, err = e.startChatWithFocus(run, place, cwd, chat, e.startParamsFor(run.Dir, chat), message, hasMessage, f.flag("focus")); err != nil {
			return err
		}
	} else {
		if agentName != "" {
			effectiveLiveAgent := chat.Agent
			if effectiveLiveAgent == "" {
				if resolved, _, err := rules.ResolveAgent(e.Home, run.Dir, rules.ChatRole); err == nil {
					effectiveLiveAgent = resolved
				} else {
					effectiveLiveAgent, _ = rules.DefaultAgents().For(rules.ChatRole)
				}
			}
			if agentName != effectiveLiveAgent {
				return refusef("the chat %s of this run is live on %s, and the agent can change only at its start: close the chat first", terminal, effectiveLiveAgent)
			}
		}
		if paramsGiven && !slices.Equal(params, chat.Params) {
			return refusef("the chat %s of this run is live, and the agent takes these parameters only at its start: close the chat first, or change the model in the chat with /model", terminal)
		}
		if hasMessage {
			if err := e.Hc.Send(terminal, message); err != nil {
				return refusef("could not send the message to the chat %s: %v", terminal, err)
			}
		}
	}
	if f.flag("open") {
		if err := e.Hc.Focus(terminal); err != nil {
			return refusef("the chat %s runs, but it could not be shown: %v", terminal, err)
		}
	}
	state := "started"
	if reused {
		state = "already running"
	}
	fmt.Fprintf(out, "chat %s: %s\n", state, terminal)
	return nil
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

// chatAgentProfile resolves the agent profile for chat: chat.Agent when set, else the chat role
// from per-run overrides and agents.json, falling back to the built-in default agent on any read error.
func (e Env) chatAgentProfile(runDir, name string) rules.AgentProfile {
	if name != "" {
		agents, err := rules.ReadAgents(e.Home)
		if err != nil {
			agents = rules.DefaultAgents()
		}
		if p, ok := agents.Agents[name]; ok {
			return p
		}
		_, p := agents.For(rules.ChatRole)
		return p
	}
	_, p, err := rules.ResolveAgent(e.Home, runDir, rules.ChatRole)
	if err != nil {
		_, p = rules.DefaultAgents().For(rules.ChatRole)
	}
	return p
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
	promptPath := filepath.Join(place, "chat-prompt.md")
	if err := os.WriteFile(promptPath, []byte(prompt), 0o644); err != nil {
		return "", fmt.Errorf("write %s: %w", promptPath, err)
	}
	if err := writeChatFile(place, chatFile{Agent: chat.Agent, Session: chat.Session, Params: chat.Params}); err != nil {
		return "", err
	}
	profile := e.chatAgentProfile(run.Dir, chat.Agent)
	usesSystemPromptFile := filepath.Base(profile.Command) == "claude"
	model, effort, extraParams := splitModelEffort(params)
	argv := []string{
		"env",
		"FORGE_RUN=" + run.Dir,
		"PATH=" + rules.AgentPath(e.loginPath),
		profile.Command,
	}
	argv = append(argv, profile.ChatArgsFor(model, effort)...)
	if usesSystemPromptFile {
		argv = append(argv, "--append-system-prompt-file", promptPath)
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
			Name:     hc.TerminalName(run.ID, 0, "chat", 1),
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
	if err := writeChatFile(place, chatFile{Terminal: terminal, Tab: chat.Tab, Space: chat.Space, Agent: chat.Agent, Session: chat.Session, Params: chat.Params}); err != nil {
		return "", err
	}
	var initialPrompt string
	if usesSystemPromptFile {
		if hasMessage {
			initialPrompt = message
		}
	} else {
		initialPrompt = "Read " + promptPath + " and follow it."
		if hasMessage {
			initialPrompt += "\n\n" + message
		}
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
	if reqBytes, reqErr := os.ReadFile(run.RequestPath()); !found && (reqErr != nil || strings.TrimSpace(string(reqBytes)) == "") {
		b.WriteString("- State: chat-only (no round started yet; use `forge begin` when ready to start round 1)\n")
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

// writeChatFile writes chat.json in folder dir.
func writeChatFile(dir string, c chatFile) error {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return fmt.Errorf("encode chat.json: %w", err)
	}
	path := filepath.Join(dir, "chat.json")
	if err := os.WriteFile(path, append(data, '\n'), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}
