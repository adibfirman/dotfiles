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

// chatFile is chat.json: the chat terminal of the run and the claude session that it runs.
// A new run keeps it in its run folder. An old run keeps it in the state folder, because its folder is read-only.
type chatFile struct {
	Terminal string `json:"terminal"`
	Session  string `json:"session"`
	// Params are the claude parameters that the user gave for the chat, for example --model fable. The next
	// start of the chat uses them again, until the user gives other ones. The row chat of the models file is
	// not kept here: it is read at each start.
	Params []string `json:"params,omitempty"`
}

// chatUse is the usage line of forge chat.
const chatUse = "forge chat [--run <dir>] [--open] [--message <text>] [--model <name>] [--effort <level>] [-- <claude parameters>]"

// chatOwnFlags are the claude flags that forge sets for the chat itself, and the flags that would end the chat at
// once or start another conversation. The user cannot pass them as parameters.
var chatOwnFlags = []string{
	"--resume", "-r", "--continue", "-c", "--session-id", "--settings", "--append-system-prompt-file",
	"--setting-sources", "--mcp-config", "--add-dir", "--print", "-p",
}

// chatParams reads the claude parameters of a forge chat command: --model and --effort first, then the words after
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
		return nil, false, refusef("the claude parameters must start with a flag, and %q is none: claude would read it as the first message", extra[0])
	}
	for _, word := range extra {
		name, _, _ := strings.Cut(word, "=")
		if slices.Contains(chatOwnFlags, name) {
			return nil, false, refusef("the claude parameter %s is not allowed: forge sets it for the chat, or it would not start the chat of the run", name)
		}
	}
	params = append(params, extra...)
	return params, model != "" || effort != "" || hasExtra, nil
}

// startParams returns the claude parameters of a chat start: the ones that chat.json keeps, else the row chat of
// the models file.
func (e Env) startParams(chat chatFile) []string {
	if len(chat.Params) > 0 {
		return chat.Params
	}
	return e.roleChatParams()
}

// roleChatParams returns the parameters from the row chat of the models file: the model, the effort, or both. A
// models file with a fault gives none, so the chat still starts.
func (e Env) roleChatParams() []string {
	choice, err := rules.ModelFor(e.Home, rules.ChatRole)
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

// cmdChat starts the user's own Claude in a herdr-app terminal, in the run's worktree. A chat terminal
// that is still live is reused. The chat is not a forge agent: it gets no forge mode, no node, no bypass
// mode, and no deny list. It runs with the user's own settings.
func cmdChat(e Env, args []string, out io.Writer) error {
	// The words after "--" are parameters for claude, so the flags of forge are read only before it.
	var extra []string
	cut := slices.Index(args, "--")
	if cut >= 0 {
		args, extra = args[:cut], args[cut+1:]
	}
	f, err := parseArgs(args, []string{"run", "message", "model", "effort"}, []string{"open"})
	if err != nil {
		return err
	}
	if len(f.pos) > 0 {
		return usagef("%s", chatUse)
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
		// The parameters of the command win, and chat.json keeps them for the next start. Else the chat uses the
		// ones that it keeps. A chat that keeps none takes the row chat of the models file, as the file is now.
		if paramsGiven {
			chat.Params = params
		}
		if terminal, err = e.startChat(run, place, cwd, chat, e.startParams(chat), message, hasMessage); err != nil {
			return err
		}
	} else if paramsGiven && !slices.Equal(params, chat.Params) {
		return refusef("the chat %s of this run is live, and claude takes these parameters only at its start: close the chat first, or change the model in the chat with /model", terminal)
	} else if hasMessage {
		if err := e.Hc.Send(terminal, message); err != nil {
			return refusef("could not send the message to the chat %s: %v", terminal, err)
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

// startChat writes the prompt and the settings of the chat into place, starts claude in a new terminal
// in cwd with the prompt, the claude parameters, and the message, and records the terminal and the session in
// place/chat.json. params are the parameters of this start. chat.Params are the ones that the user gave, which
// chat.json keeps.
func (e Env) startChat(run store.Run, place, cwd string, chat chatFile, params []string, message string, hasMessage bool) (string, error) {
	prompt, err := e.chatPrompt(run)
	if err != nil {
		return "", err
	}
	promptPath := filepath.Join(place, "chat-prompt.md")
	if err := os.WriteFile(promptPath, []byte(prompt), 0o644); err != nil {
		return "", fmt.Errorf("write %s: %w", promptPath, err)
	}
	session := chat.Session
	if !sessionIDRe.MatchString(session) {
		if session, err = newSessionID(); err != nil {
			return "", err
		}
	}
	resume := sessionSaved(session, e.claudeProjects())
	if err := writeChatFile(place, chatFile{Session: session, Params: chat.Params}); err != nil {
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
	dirs := chatDirs(run, cwd)
	// The same flags as the user's `claude` alias: no repo CLAUDE.md, and the user's own MCP servers.
	argv := []string{"claude", "--setting-sources", "user"}
	if registry := agent.DefaultRegistry(); exists(registry) {
		argv = append(argv, "--mcp-config", registry)
	}
	if resume {
		argv = append(argv, "--resume", session)
	} else {
		argv = append(argv, "--session-id", session)
	}
	if len(dirs) > 0 {
		argv = append(argv, "--add-dir")
		argv = append(argv, dirs...)
	}
	argv = append(argv, "--settings", settingsPath, "--append-system-prompt-file", promptPath)
	argv = append(argv, params...)
	if hasMessage {
		argv = append(argv, message)
	}
	terminal, _, err := e.Hc.Run(hc.RunOptions{
		Name:     hc.TerminalName(run.ID, 0, "chat", 1),
		Cwd:      cwd,
		Label:    run.ID + "/chat",
		Detached: true,
		Argv:     loginShellArgv(e.env("SHELL"), argv),
	})
	if err != nil {
		return "", refusef("start the chat: %v", err)
	}
	if err := writeChatFile(place, chatFile{Terminal: terminal, Session: session, Params: chat.Params}); err != nil {
		return "", err
	}
	// The folders that claude adds can each ask a dialog first. The address is already in chat.json, so
	// herdr-app shows the terminal while the trust dialogs are answered. A dialog that forge does not answer
	// stays on the terminal, where the user sees it.
	agent.New(e.Hc).AcceptTrust(terminal, dirs)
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
