package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"forge/internal/hc"
	"forge/internal/rules"
	"forge/internal/store"
)

// gridSpace is the id of the space in the grid tests.
const gridSpace = "sp1234"

// readyHC is a chatHC whose terminals always show an empty input line, so a start never waits.
type readyHC struct{ *chatHC }

// Read returns an empty input line.
func (readyHC) Read(string, int) (string, error) { return "❯ \n", nil }

// gridSetup makes a run with no driver that the sidebar shows in gridSpace, and an Env with the given variables.
func gridSetup(t *testing.T, vars map[string]string) (Env, *chatHC, store.Run) {
	t.Helper()
	e, h, run := chatSetup(t)
	shared := filepath.Join(t.TempDir(), "shared.json")
	writeFile(t, shared, fmt.Sprintf(`{"forge.runs":[{"dir":%q,"space":%q},{"dir":"/gone","space":null}]}`, run.Dir, gridSpace))
	e.Getenv = func(k string) string {
		if k == "FORGE_HERDR_SHARED" {
			return shared
		}
		return vars[k]
	}
	e.Hc = readyHC{h}
	return e, h, run
}

// gridChat returns chat.json of the grid of gridSpace, and its folder.
func gridChat(t *testing.T) (chatFile, string) {
	t.Helper()
	place, err := gridFolder(gridSpace)
	if err != nil {
		t.Fatal(err)
	}
	chat, err := readChatFile(place)
	if err != nil {
		t.Fatal(err)
	}
	return chat, place
}

// saveGrid writes chat.json of the grid of gridSpace.
func saveGrid(t *testing.T, chat chatFile) string {
	t.Helper()
	_, place := gridChat(t)
	if err := os.MkdirAll(place, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeChatFile(place, chat); err != nil {
		t.Fatal(err)
	}
	return place
}

// sends returns the Send calls of h.
func sends(h *chatHC) []string {
	var out []string
	for _, c := range h.Calls {
		if strings.HasPrefix(c, "Send ") {
			out = append(out, c)
		}
	}
	return out
}

// TestStartSavesTheSpaceOfItsTerminal checks that a run keeps the space of the terminal that started it, and that
// forge runs --space finds the run there with no list of the sidebar.
func TestStartSavesTheSpaceOfItsTerminal(t *testing.T) {
	vars := map[string]string{"HC_TERMINAL_ID": "t-own", "FORGE_HERDR_SHARED": filepath.Join(t.TempDir(), "none.json")}
	e, _ := testEnv(t, newRepo(t), vars)
	e.Hc = &chatHC{Fake: &hc.Fake{Infos: map[string]hc.Info{"t-own": {State: "live", Labels: map[string]string{spaceLabel: gridSpace}}}}}
	dir := startNoDrive(t, e, "Show the update notice once\n")
	if got := loadRunFile(t, dir).Space; got != gridSpace {
		t.Fatalf("space = %q, want %q", got, gridSpace)
	}
	if code, out, errOut := runCmd(e, "runs", "--space", gridSpace); code != 0 || !strings.Contains(out, dir) {
		t.Fatalf("runs of the space: exit %d, %q, %q", code, out, errOut)
	}
}

// TestRunsOfOneSpace checks that a run with no saved space is in the space where the sidebar shows it, and in no other.
func TestRunsOfOneSpace(t *testing.T) {
	e, _, run := gridSetup(t, nil)
	if code, out, errOut := runCmd(e, "runs", "--space", gridSpace); code != 0 || !strings.Contains(out, run.Dir) {
		t.Fatalf("runs of the space: exit %d, %q, %q", code, out, errOut)
	}
	if code, out, errOut := runCmd(e, "runs", "--space", "sp9", "--json"); code != 0 || strings.TrimSpace(out) != "[]" {
		t.Fatalf("runs of another space: exit %d, %q, %q", code, out, errOut)
	}
}

// TestGridStartsOneChatForTheSpace checks the first grid of a space: the agent starts in the main checkout of the run,
// its prompt names the skill and the run, and a second call shows the same terminal.
func TestGridStartsOneChatForTheSpace(t *testing.T) {
	e, h, run := gridSetup(t, nil)
	if code, _, errOut := runCmd(e, "grid", "--space", gridSpace); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	chat, place := gridChat(t)
	if len(h.runs) != 1 || h.runs[0].Cwd != run.Main || chat.Terminal != h.runs[0].Name || chat.Cwd != run.Main {
		t.Fatalf("starts = %+v, chat = %+v; want one start in %s", h.runs, chat, run.Main)
	}
	prompt, err := os.ReadFile(filepath.Join(place, "chat-prompt.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{gridSkill, "Space: " + gridSpace, run.Dir} {
		if !strings.Contains(string(prompt), want) {
			t.Errorf("the prompt lacks %q:\n%s", want, prompt)
		}
	}
	if got := sends(h); len(got) != 1 || !strings.HasSuffix(got[0], gridHello) {
		t.Errorf("first message = %q", got)
	}
	h.Infos[chat.Terminal] = hc.Info{State: "live"}
	if code, out, errOut := runCmd(e, "grid", "--space", gridSpace); code != 0 || len(h.runs) != 1 || !strings.Contains(out, "already running: "+chat.Terminal) {
		t.Fatalf("second call: exit %d, starts %d, %q, %q", code, len(h.runs), out, errOut)
	}
}

// TestGridHereTakesTheTerminal checks that an agent in a normal terminal becomes the grid with its session, and that a
// shell does not.
func TestGridHereTakesTheTerminal(t *testing.T) {
	const own, session = "t-own", "11111111-2222-4333-8444-555555555555"
	e, h, run := gridSetup(t, map[string]string{"HC_TERMINAL_ID": own, "CLAUDE_CODE_SESSION_ID": session})
	front := func(program string) {
		h.Infos[own] = hc.Info{State: "live", Program: program, Cwd: run.Main, Labels: map[string]string{spaceLabel: gridSpace}}
	}
	front("zsh")
	if code, _, errOut := runCmd(e, "grid", "--here"); code == 0 || !strings.Contains(errOut, "no agent runs in this terminal") {
		t.Fatalf("in a shell: exit %d, %q", code, errOut)
	}
	front("claude")
	code, out, errOut := runCmd(e, "grid", "--here")
	if code != 0 || !strings.Contains(out, run.Dir) {
		t.Fatalf("exit %d, %q, %q; want the runs of the space", code, out, errOut)
	}
	want := chatFile{Terminal: own, Space: gridSpace, Agent: "claude", Session: session, Cwd: run.Main, Program: "claude"}
	if chat, _ := gridChat(t); !reflect.DeepEqual(chat, want) {
		t.Fatalf("chat = %+v, want %+v", chat, want)
	}
}

// TestTellGrid checks who gets the news of a run: a live grid, and never the shell that stays after the agent ended.
func TestTellGrid(t *testing.T) {
	idle := hc.Info{State: "live", Turn: 1, Status: "idle"}
	front := func(program string) hc.Info {
		i := idle
		i.Program = program
		return i
	}
	cases := []struct {
		name string
		chat chatFile
		info hc.Info
		want int
	}{
		{"a grid that forge started", chatFile{Terminal: "t-grid"}, idle, 1},
		{"an agent in a normal terminal", chatFile{Terminal: "t-grid", Program: "claude"}, front("claude"), 1},
		{"only the shell is left", chatFile{Terminal: "t-grid", Program: "claude"}, front("zsh"), 0},
		{"the terminal ended", chatFile{Terminal: "t-grid"}, hc.Info{State: "exited"}, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e, h, run := gridSetup(t, nil)
			waitingRound(t, run)
			saveGrid(t, c.chat)
			h.Infos["t-grid"] = c.info
			e.tellGrid(run, nil, io.Discard)
			got := sends(h)
			if len(got) != c.want {
				t.Fatalf("messages = %q, want %d", got, c.want)
			}
			if c.want == 0 {
				return
			}
			for _, part := range []string{"Send t-grid forge news: the run " + run.ID + " stopped in round 1", "needs the user", run.Dir} {
				if !strings.Contains(got[0], part) {
					t.Errorf("the message lacks %q: %q", part, got[0])
				}
			}
		})
	}
}

// TestGridNews checks the message for each end of a driver. A reason with many lines becomes one short line.
func TestGridNews(t *testing.T) {
	_, _, run := chatSetup(t)
	if got := gridNews(run, nil); got != "" {
		t.Errorf("a run with no round has news: %q", got)
	}
	if err := store.SaveRound(run, store.Round{N: 1, Status: store.RoundDone}); err != nil {
		t.Fatal(err)
	}
	if got := gridNews(run, nil); !strings.Contains(got, "is done with round 1.") {
		t.Errorf("done: %q", got)
	}
	got := gridNews(run, errors.New("line one\nline two "+strings.Repeat("x", 2*newsLimit)))
	if !strings.Contains(got, "ended with an error: line one line two") || strings.Contains(got, "\n") || len([]rune(got)) > newsLimit+300 {
		t.Errorf("an error: %q", got)
	}
}

// TestGridHandoff checks that a handoff of the grid keeps the recap for the next grid, and clears the session.
func TestGridHandoff(t *testing.T) {
	e, _, run := gridSetup(t, nil)
	place := saveGrid(t, chatFile{Agent: "claude", Session: "11111111-2222-4333-8444-555555555555", Cwd: run.Main})
	e.HandoffRunner = func(cwd string, _ rules.AgentProfile, _, _ string) (string, error) {
		if cwd != run.Main {
			t.Errorf("handoff runs in %q, want %q", cwd, run.Main)
		}
		return "# Recap\n", nil
	}
	if code, _, errOut := runCmd(e, "handoff", "--space", gridSpace); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	file := newestHandoff(place)
	if data, err := os.ReadFile(file); err != nil || string(data) != "# Recap\n" {
		t.Fatalf("recap = %q, %v", data, err)
	}
	if chat, _ := gridChat(t); chat.Session != "" {
		t.Errorf("the session stays: %+v", chat)
	}
	if prompt := gridPrompt(gridSpace, place, nil); !strings.Contains(prompt, file) {
		t.Errorf("the next prompt does not name the recap:\n%s", prompt)
	}
}

// TestHandoffWithAnEmptySpace checks that an empty --space is refused, and that the chat of the run in the working
// folder stays.
func TestHandoffWithAnEmptySpace(t *testing.T) {
	e, _, run := gridSetup(t, nil)
	saved := chatFile{Agent: "claude", Session: "11111111-2222-4333-8444-555555555555"}
	if err := writeChatFile(run.Dir, saved); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := runCmd(e, "handoff", "--space", "", "--reset"); code == 0 || !strings.Contains(errOut, "is not the id of a space") {
		t.Errorf("exit %d, %q; want a refusal", code, errOut)
	}
	if chat, err := readChatFile(run.Dir); err != nil || chat.Session != saved.Session {
		t.Errorf("the chat of the run = %+v, %v; want it as it was", chat, err)
	}
}
