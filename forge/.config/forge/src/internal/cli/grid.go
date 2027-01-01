package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"forge/internal/rules"
	"forge/internal/store"
)

// gridUse is the usage line of forge grid.
const gridUse = "forge grid [--space <id>] [--here | --json] [--open] [--focus] [--cwd <dir>] [--message <text>] [--agent <name>] [--model <name>] [--effort <level>] [-- <agent parameters>]"

// gridSkill is the file that tells an agent how to work as grid.
const gridSkill = "~/.agents/skills/grid/SKILL.md"

// gridHello is the first message of a grid with no saved session.
const gridHello = "Show me the state of the forge runs of this space."

// newsLimit is the longest reason, in characters, in a message to the grid.
const newsLimit = 300

// notAgents are the programs that are in front of a terminal when no agent runs in it.
var notAgents = []string{"", "forge", "zsh", "bash", "sh", "fish"}

// gridState is what forge grid --json prints. The mod grid of herdr-app reads these names.
type gridState struct {
	Space string `json:"space"`
	// Chat is the path of chat.json of the grid. The file is missing when the space never had a grid.
	Chat string `json:"chat"`
	// Terminal is the terminal of the live grid, or "" when none is live.
	Terminal string `json:"terminal"`
	// Agent and Session are the agent and the saved session that the next start uses.
	Agent   string `json:"agent"`
	Session string `json:"session"`
}

// gridFolder returns the folder of the grid of a space: <state>/grid/<space>. It does not make the folder.
func gridFolder(space string) (string, error) {
	if !spaceRe.MatchString(space) {
		return "", refusef("%q is not the id of a space", space)
	}
	state, err := store.StateDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(state, "grid", space), nil
}

// cmdGrid shows or starts the grid of a herdr-app space: one chat that has all the runs of the space as its context.
// With --here, the agent in this terminal becomes the grid. The newest grid takes over from an earlier one.
func cmdGrid(e Env, args []string, out io.Writer) error {
	f, ask, err := e.readChatAsk(args, []string{"space", "cwd"}, []string{"here", "json"}, gridUse)
	if err != nil {
		return err
	}
	if f.flag("here") && f.flag("json") {
		return usagef("%s", gridUse)
	}
	space := f.get("space")
	if space == "" {
		space = e.currentSpace()
	}
	if space == "" {
		return refusef("no space: run forge grid in a terminal of herdr-app, or name the space with --space <id>")
	}
	place, err := gridFolder(space)
	if err != nil {
		return err
	}
	if f.flag("json") {
		return e.writeGridState(out, space, place)
	}
	rows, err := e.spaceRows(space)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(place, 0o755); err != nil {
		return fmt.Errorf("make the grid folder %s: %w", place, err)
	}
	if f.flag("here") {
		return e.gridHere(out, space, place, rows)
	}
	start := func(chat chatFile) (string, error) {
		chat.Space, chat.Cwd = space, e.gridCwd(chat, rows, f.get("cwd"))
		message := ask.message
		if message == "" && chat.Session == "" {
			message = gridHello
		}
		return e.launchChat(chatStart{
			run:   store.Run{ID: "grid-" + space, Title: "Grid", Space: space},
			place: place, cwd: chat.Cwd, prompt: gridPrompt(space, place, rows), dirs: gridDirs(rows, chat.Cwd),
			chat: chat, params: e.startParamsFor("", chat), message: message, hasMessage: message != "", focus: ask.focus,
			// An earlier grid that is a normal chat now can still hold its terminal name, so each start has its own.
			try: int(time.Now().Unix()),
		})
	}
	return e.serveChat(ask, "grid", "", place, start, out)
}

// writeGridState prints the state of the grid of a space as JSON. It starts nothing.
func (e Env) writeGridState(out io.Writer, space, place string) error {
	chat, err := readChatFile(place)
	if err != nil {
		return err
	}
	st := gridState{Space: space, Chat: filepath.Join(place, "chat.json"), Agent: e.savedChatAgent("", chat), Session: chat.Session}
	if e.chatLive(chat) {
		st.Terminal = chat.Terminal
	}
	return writeJSON(out, st)
}

// gridHere makes the agent in this terminal the grid of the space, and prints the space and its runs for it. A
// terminal that forge started as the grid stays as it is.
func (e Env) gridHere(out io.Writer, space, place string, rows []runRow) error {
	own := e.env("HC_TERMINAL_ID")
	if own == "" {
		return refusef("this is no terminal of herdr-app, so forge cannot send it a message")
	}
	chat, err := readChatFile(place)
	if err != nil {
		return err
	}
	live := e.chatLive(chat)
	if !live || chat.Terminal != own {
		info, err := e.Hc.Get(own)
		if err != nil {
			return refusef("could not read this terminal: %v", err)
		}
		if slices.Contains(notAgents, info.Program) {
			return refusef("no agent runs in this terminal: start one here, for example claude, and type /grid in it")
		}
		next := chatFile{Terminal: own, Space: space, Agent: e.agentOf(info.Program), Cwd: info.Cwd, Program: info.Program}
		if id := e.env("CLAUDE_CODE_SESSION_ID"); info.Program == "claude" && sessionIDRe.MatchString(id) {
			next.Session = id
		}
		if err := writeChatFile(place, next); err != nil {
			return err
		}
		if live {
			fmt.Fprintf(out, "The earlier grid %s is a normal chat now.\n", chat.Terminal)
		}
	}
	fmt.Fprintf(out, "This terminal is the grid of the space now.\n\n%s", gridFacts(space, place, rows))
	return nil
}

// agentOf returns the name of the agent whose command is program, or "" when agents.json has none.
func (e Env) agentOf(program string) string {
	agents, err := rules.ReadAgents(e.Home)
	if err != nil {
		return ""
	}
	for _, name := range agents.AgentNames() {
		if filepath.Base(agents.Agents[name].Command) == program {
			return name
		}
	}
	return ""
}

// gridCwd returns the folder where the grid starts. A saved session starts in its own folder again, because an agent
// finds a session only there. Else it is the main checkout of the newest run of the space, then the folder that the
// command names, then the working folder.
func (e Env) gridCwd(chat chatFile, rows []runRow, named string) string {
	if chat.Session != "" && isDir(chat.Cwd) {
		return chat.Cwd
	}
	main, created := "", ""
	for _, r := range rows {
		if r.Created >= created && isDir(r.Main) {
			main, created = r.Main, r.Created
		}
	}
	if main != "" {
		return main
	}
	if named != "" && isDir(e.absPath(named)) {
		return e.absPath(named)
	}
	return e.Cwd
}

// gridDirs returns the run folders that are not inside cwd. claude gets them with --add-dir.
func gridDirs(rows []runRow, cwd string) []string {
	var dirs []string
	for _, r := range rows {
		rel, err := filepath.Rel(cwd, r.Dir)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, "../") {
			continue
		}
		if isDir(r.Dir) {
			dirs = append(dirs, r.Dir)
		}
	}
	return dirs
}

// gridPrompt returns the start prompt of a grid that forge starts.
func gridPrompt(space, place string, rows []runRow) string {
	return "# grid\n\nYou are `grid`: the agent that looks after the forge runs of one herdr-app space. Read `" + gridSkill +
		"` first, and follow it. This terminal is the grid of the space already, so do not run `forge grid --here`.\n\n" +
		gridFacts(space, place, rows)
}

// gridFacts returns the space, the newest handoff, and the runs of the space, as text for the agent.
func gridFacts(space, place string, rows []runRow) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Space: %s\n", space)
	if file := newestHandoff(place); file != "" {
		fmt.Fprintf(&b, "Handoff of an earlier grid of this space: %s\n", file)
	}
	fmt.Fprintf(&b, "Runs of this space now (`forge runs --space %s` reads them again):\n", space)
	if len(rows) == 0 {
		b.WriteString("- none\n")
	}
	for _, r := range rows {
		b.WriteString("- " + spaceLine(r))
	}
	return b.String()
}

// newestHandoff returns the newest handoff file of a grid, or "" when it has none.
func newestHandoff(place string) string {
	files, _ := filepath.Glob(filepath.Join(place, "handoff-*.md"))
	if len(files) == 0 {
		return ""
	}
	// The name has the time first, so the last name is the newest one.
	return slices.Max(files)
}

// gridHandoff returns the target of forge handoff for the grid of a space. The recap stays in the folder of the grid,
// and the next grid gets its path in the start prompt.
func (e Env) gridHandoff(space string) (handoffTarget, error) {
	place, err := gridFolder(space)
	if err != nil {
		return handoffTarget{}, err
	}
	chat, err := readChatFile(place)
	if err != nil {
		return handoffTarget{}, err
	}
	cwd := chat.Cwd
	if !isDir(cwd) {
		cwd = e.Cwd
	}
	save := func(agentName, doc string) (string, error) {
		file := filepath.Join(place, fmt.Sprintf("handoff-%s-%s.md", time.Now().Format("20060102-150405"), agentName))
		if err := os.WriteFile(file, []byte(doc+"\n"), 0o644); err != nil {
			return "", fmt.Errorf("write %s: %w", file, err)
		}
		return file, nil
	}
	return handoffTarget{place: place, cwd: cwd, save: save}, nil
}

// tellGrid gives the grid of the space of a run one message when the driver of the run ends. With no live grid it does
// nothing. A message that cannot be sent is one line in the output of the driver. It never changes the run.
func (e Env) tellGrid(run store.Run, driveErr error, out io.Writer) {
	place, err := gridFolder(spaceOf(run.Dir, run.Space, e.sidebarSpaces()))
	if err != nil {
		return
	}
	chat, err := readChatFile(place)
	if err != nil || !e.chatLive(chat) {
		return
	}
	news := gridNews(run, driveErr)
	if news == "" {
		return
	}
	if err := e.sendWhenIdle(chat.Terminal, news); err != nil {
		fmt.Fprintf(out, "could not tell the grid %s about this run: %v\n", chat.Terminal, err)
	}
}

// gridNews returns the message for the grid after the driver of a run ended, or "" when there is no news.
func gridNews(run store.Run, driveErr error) string {
	r, ok, err := store.LatestRound(run)
	what := ""
	switch {
	case driveErr != nil:
		what = "has a driver that ended with an error: " + driveErr.Error()
	case err != nil || !ok:
		return ""
	case r.Status == store.RoundDone:
		what = fmt.Sprintf("is done with round %d.", r.N)
	case r.Status == store.RoundStopped:
		what = fmt.Sprintf("stopped in round %d at %s and needs the user: %s", r.N, r.Step, r.StopReason)
	default:
		return ""
	}
	return fmt.Sprintf("forge news: the run %s %s Run folder: %s . Follow \"A message from forge\" of the grid skill.", run.ID, oneLine(what, newsLimit), run.Dir)
}

// oneLine returns text as one line of at most limit characters.
func oneLine(text string, limit int) string {
	runes := []rune(strings.Join(strings.Fields(text), " "))
	if len(runes) > limit {
		return string(runes[:limit]) + "…"
	}
	return string(runes)
}
