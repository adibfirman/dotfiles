package cli

import (
	"errors"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"forge/internal/hc"
)

// chatTail returns what the chat start number i gave the agent after the command and its base chatArgs:
// the agent parameters (--model, --effort, and any extra parameters).
func chatTail(t *testing.T, h *chatHC, i int) []string {
	t.Helper()
	if len(h.runs) <= i {
		t.Fatalf("hc run calls = %d, want more than %d", len(h.runs), i)
	}
	argv := h.runs[i].Argv
	at := slices.Index(argv, "env")
	if at < 0 || at+4 > len(argv) {
		t.Fatalf("argv has no env command: %q", argv)
	}
	j := at + 1
	var assigns []string
	for j < len(argv) && strings.Contains(argv[j], "=") && !strings.HasPrefix(argv[j], "-") {
		assigns = append(assigns, argv[j])
		j++
	}
	if len(assigns) < 2 || !strings.HasPrefix(assigns[0], "FORGE_RUN=") || !strings.HasPrefix(assigns[len(assigns)-1], "PATH=") {
		t.Fatalf("env prefix = %q, want FORGE_RUN= first and PATH= last", assigns)
	}
	cmd := argv[j]
	tail := argv[j+1:]
	if cmd == "claude" && len(tail) >= 2 && tail[0] == "--setting-sources" && tail[1] == "user" {
		tail = tail[2:]
	}
	if cmd == "claude" {
		// Drop the flags that forge sets for the claude chat. The rest are the parameters of the user.
		for _, flag := range []string{"--session-id", "--resume", "--settings", "--append-system-prompt-file", "--mcp-config"} {
			if idx := slices.Index(tail, flag); idx >= 0 && idx+1 < len(tail) {
				tail = append(slices.Clone(tail[:idx]), tail[idx+2:]...)
			}
		}
		if idx := slices.Index(tail, "--add-dir"); idx >= 0 {
			end := idx + 1
			for end < len(tail) && !strings.HasPrefix(tail[end], "-") {
				end++
			}
			tail = append(slices.Clone(tail[:idx]), tail[end:]...)
		}
	}
	return tail
}

// chatCommand returns the agent command of a chat argv: the word after env and its NAME=value assignments.
func chatCommand(argv []string) string {
	at := slices.Index(argv, "env")
	if at < 0 {
		return ""
	}
	i := at + 1
	for i < len(argv) && strings.Contains(argv[i], "=") && !strings.HasPrefix(argv[i], "-") {
		i++
	}
	if i >= len(argv) {
		return ""
	}
	return argv[i]
}

// TestChatPassesTheParametersToClaudeAndKeepsThem checks the agent parameters of forge chat: --model and --effort
// first, then the words after "--", all after the command and its base chatArgs. The message is sent via hc.Send,
// not argv. chat.json keeps the parameters, so the next start of the chat uses them again with no flag. New
// parameters replace the kept ones, and "--" alone makes the chat forget them.
func TestChatPassesTheParametersToClaudeAndKeepsThem(t *testing.T) {
	e, h, run := chatSetup(t)
	code, _, errOut := runCmd(e, "chat", "--model", "fable", "--effort", "high", "--message", "summarise the run", "--", "--verbose", "--name=forge chat")
	if code != 0 {
		t.Fatalf("chat exit %d: %s", code, errOut)
	}
	want := []string{"--model", "fable", "--effort", "high", "--verbose", "--name=forge chat"}
	if got := chatTail(t, h, 0); !slices.Equal(got, want) {
		t.Fatalf("agent got %q after base chatArgs, want %q", got, want)
	}
	if slices.Contains(h.runs[0].Argv, "summarise the run") {
		t.Fatalf("argv = %q: message should be sent via hc.Send, not argv", h.runs[0].Argv)
	}
	wantSend := "Send " + chatName(run) + " summarise the run"
	if !slices.Contains(h.Calls, wantSend) {
		t.Fatalf("calls = %q, want %q", h.Calls, wantSend)
	}
	saved, err := readChatFile(run.Dir)
	if err != nil || !slices.Equal(saved.Params, want) {
		t.Fatalf("chat.json params = %q, %v, want %q", saved.Params, err, want)
	}

	// The terminal is gone. A new chat command with no parameter uses the kept ones.
	if code, _, errOut := runCmd(e, "chat"); code != 0 {
		t.Fatalf("second chat exit %d: %s", code, errOut)
	}
	if got := chatTail(t, h, 1); !slices.Equal(got, want) {
		t.Fatalf("the second chat gave agent %q, want the kept parameters %q", got, want)
	}

	if code, _, errOut := runCmd(e, "chat", "--", "--model", "opus"); code != 0 {
		t.Fatalf("third chat exit %d: %s", code, errOut)
	}
	if got := chatTail(t, h, 2); !slices.Equal(got, []string{"--model", "opus"}) {
		t.Fatalf("the third chat gave agent %q, want only the new parameters", got)
	}

	if code, _, errOut := runCmd(e, "chat", "--"); code != 0 {
		t.Fatalf("fourth chat exit %d: %s", code, errOut)
	}
	if got := chatTail(t, h, 3); len(got) != 0 {
		t.Fatalf("the fourth chat gave agent %q, want no parameter", got)
	}
	if saved, _ := readChatFile(run.Dir); len(saved.Params) != 0 {
		t.Fatalf("chat.json params = %q after \"--\" alone, want none", saved.Params)
	}
}

// TestChatWithNoParameterTakesTheChatRowOfTheModelsFile checks a chat that keeps no parameter: it takes the row
// chat of the models file, as the file is each time, and chat.json does not keep that value. A models file with a
// fault gives no parameter, and the chat still opens.
func TestChatWithNoParameterTakesTheChatRowOfTheModelsFile(t *testing.T) {
	e, h, run := chatSetup(t)
	models := filepath.Join(e.Home, "models.json")
	writeFile(t, models, `{"default":{"model":"sonnet","effort":"medium"},"roles":{"chat":{"model":"fable","effort":"high"}}}`)
	if code, _, errOut := runCmd(e, "chat"); code != 0 {
		t.Fatalf("chat exit %d: %s", code, errOut)
	}
	if got := chatTail(t, h, 0); !slices.Equal(got, []string{"--model", "fable", "--effort", "high"}) {
		t.Fatalf("claude got %q, want the model and the effort of the row chat", got)
	}
	if saved, _ := readChatFile(run.Dir); len(saved.Params) != 0 {
		t.Fatalf("chat.json params = %q, want none: the row chat is read each time", saved.Params)
	}

	writeFile(t, models, `{"default":{"model":"sonnet","effort":"medium"},"roles":{"chat":{"model":"opus"}}}`)
	if code, _, errOut := runCmd(e, "chat"); code != 0 {
		t.Fatalf("second chat exit %d: %s", code, errOut)
	}
	if got := chatTail(t, h, 1); !slices.Equal(got, []string{"--model", "opus"}) {
		t.Fatalf("the second chat gave claude %q, want the new row chat, with no effort of the default", got)
	}

	// The parameters of the user win over the row chat.
	if code, _, errOut := runCmd(e, "chat", "--model", "haiku"); code != 0 {
		t.Fatalf("third chat exit %d: %s", code, errOut)
	}
	if got := chatTail(t, h, 2); !slices.Equal(got, []string{"--model", "haiku"}) {
		t.Fatalf("the third chat gave claude %q, want the parameter of the command", got)
	}

	e2, h2, _ := chatSetup(t)
	writeFile(t, filepath.Join(e2.Home, "models.json"), `not JSON`)
	if code, _, errOut := runCmd(e2, "chat"); code != 0 {
		t.Fatalf("chat with a bad models file: exit %d: %s", code, errOut)
	}
	if got := chatTail(t, h2, 0); len(got) != 0 {
		t.Fatalf("claude got %q with a bad models file, want no parameter", got)
	}
}

// TestChatRefusesParametersThatItCannotPass checks each refusal: a model name or an effort that is none, a flag
// that forge sets for the chat itself, and a first word that is no flag. No terminal opens.
func TestChatRefusesParametersThatItCannotPass(t *testing.T) {
	for name, c := range map[string]struct {
		want string
		args []string
	}{
		"a bad model name":             {"is not a model name", []string{"--model", "fable --verbose"}},
		"a bad effort":                 {`the effort "huge" is not one of`, []string{"--effort", "huge"}},
		"print mode, long flag":        {"the parameter --print is not allowed", []string{"--", "--print"}},
		"print mode, with an equals":   {"the parameter --print is not allowed", []string{"--", "--verbose", "--print=json"}},
		"print mode":                   {"the parameter -p is not allowed", []string{"--", "-p"}},
		"a first word that is no flag": {`"fable" is none`, []string{"--", "fable"}},
		"a plain word before --":       {"forge chat [--run <dir>]", []string{"fable"}},
	} {
		t.Run(name, func(t *testing.T) {
			e, h, _ := chatSetup(t)
			code, _, errOut := runCmd(e, append([]string{"chat"}, c.args...)...)
			if code == 0 || !strings.Contains(errOut, c.want) {
				t.Fatalf("exit %d, stderr %q, want a refusal with %q", code, errOut, c.want)
			}
			if len(h.runs) != 0 {
				t.Fatalf("a refused chat opened %d terminals", len(h.runs))
			}
		})
	}
}

// TestALiveChatTakesNoNewParameters checks a chat that is live: claude reads its parameters only when it begins, so
// other parameters are refused, with the way out. The same parameters, and no parameter, reuse the chat.
func TestALiveChatTakesNoNewParameters(t *testing.T) {
	e, h, run := chatSetup(t)
	if code, _, errOut := runCmd(e, "chat", "--model", "fable"); code != 0 {
		t.Fatalf("chat exit %d: %s", code, errOut)
	}
	h.Infos[chatName(run)] = hc.Info{State: "live"}

	code, _, errOut := runCmd(e, "chat", "--model", "opus")
	if code != 1 || !strings.Contains(errOut, "is live") || !strings.Contains(errOut, "/model") {
		t.Fatalf("other parameters on a live chat: exit %d, stderr %q, want a refusal that names /model", code, errOut)
	}
	if saved, _ := readChatFile(run.Dir); !slices.Equal(saved.Params, []string{"--model", "fable"}) {
		t.Fatalf("chat.json params = %q after the refusal, want the ones of the live chat", saved.Params)
	}
	for _, args := range [][]string{{"chat", "--model", "fable"}, {"chat"}} {
		code, out, errOut := runCmd(e, args...)
		if code != 0 || !strings.Contains(out, "chat already running") {
			t.Fatalf("%v on a live chat: exit %d, %q, %q, want the chat reused", args, code, out, errOut)
		}
	}
	if len(h.runs) != 1 {
		t.Fatalf("hc run calls = %d, want 1", len(h.runs))
	}
}

// TestDriverStartsTheChatWithItsParameters checks the chat that the driver opens when a round waits for the user:
// it gets the parameters that the chat keeps, and sends the first prompt via hc.Send.
func TestDriverStartsTheChatWithItsParameters(t *testing.T) {
	e, h, run := chatSetup(t)
	waitingRound(t, run)
	if err := writeChatFile(run.Dir, chatFile{Params: []string{"--model", "fable"}}); err != nil {
		t.Fatal(err)
	}
	e.tellChatAboutWait(run, io.Discard)
	tail := chatTail(t, h, 0)
	if !slices.Equal(tail, []string{"--model", "fable"}) {
		t.Fatalf("agent got %q after base chatArgs, want [--model fable]", tail)
	}
	prefix := "Send " + chatName(run) + " "
	sent := slices.ContainsFunc(h.Calls, func(c string) bool {
		return strings.HasPrefix(c, prefix) && strings.Contains(c, run.AsksPath())
	})
	if !sent {
		t.Fatalf("calls = %q, want Send with asks path %q", h.Calls, run.AsksPath())
	}
}

// TestChatAgentPersistsInChatFile checks that --agent is saved in chat.json and reused on the next start.
func TestChatAgentPersistsInChatFile(t *testing.T) {
	e, h, run := chatSetup(t)
	if code, _, errOut := runCmd(e, "chat", "--agent", "agy", "--model", "gemini-4-neon-high"); code != 0 {
		t.Fatalf("first chat exit %d: %s", code, errOut)
	}
	saved, err := readChatFile(run.Dir)
	if err != nil || saved.Agent != "agy" {
		t.Fatalf("chat.json = %+v, %v, want agent agy", saved, err)
	}
	// Terminal is not live; next start without --agent reuses the saved agent and parameters.
	if code, _, errOut := runCmd(e, "chat"); code != 0 {
		t.Fatalf("second chat exit %d: %s", code, errOut)
	}
	if chatCommand(h.runs[1].Argv) != "agy" {
		t.Fatalf("second chat argv = %q, want agy command", h.runs[1].Argv)
	}
	if got := chatTail(t, h, 1); !slices.Equal(got, []string{"--model", "gemini-4-neon-high"}) {
		t.Fatalf("second chat tail = %q, want [--model gemini-4-neon-high]", got)
	}
	// Switching --agent updates chat.json.
	if code, _, errOut := runCmd(e, "chat", "--agent", "claude"); code != 0 {
		t.Fatalf("third chat exit %d: %s", code, errOut)
	}
	if chatCommand(h.runs[2].Argv) != "claude" {
		t.Fatalf("third chat argv = %q, want claude command", h.runs[2].Argv)
	}
	if saved, err := readChatFile(run.Dir); err != nil || saved.Agent != "claude" {
		t.Fatalf("chat.json = %+v, %v, want agent claude", saved, err)
	}
}

// failRunHC is a chatHC whose terminal never opens.
type failRunHC struct{ *chatHC }

// Run always fails.
func (f failRunHC) Run(hc.RunOptions) (string, map[string]any, error) {
	return "", nil, errors.New("no terminal today")
}

// TestChatKeepsTheParametersWhenTheTerminalDoesNotOpen checks a chat whose terminal fails to open: the parameters
// of the command are already in chat.json, so the next try needs no flag.
func TestChatKeepsTheParametersWhenTheTerminalDoesNotOpen(t *testing.T) {
	e, h, run := chatSetup(t)
	e.Hc = failRunHC{h}
	if code, _, errOut := runCmd(e, "chat", "--model", "fable"); code != 1 || !strings.Contains(errOut, "no terminal today") {
		t.Fatalf("exit %d, stderr %q, want the failed terminal", code, errOut)
	}
	if saved, err := readChatFile(run.Dir); err != nil || !slices.Equal(saved.Params, []string{"--model", "fable"}) {
		t.Fatalf("chat.json params = %q, %v, want --model fable", saved.Params, err)
	}
}
