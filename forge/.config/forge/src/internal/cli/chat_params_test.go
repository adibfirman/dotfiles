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

// chatTail returns what the chat start number i gave claude after the prompt file: the claude parameters, then the
// message.
func chatTail(t *testing.T, h *chatHC, i int) []string {
	t.Helper()
	if len(h.runs) <= i {
		t.Fatalf("hc run calls = %d, want more than %d", len(h.runs), i)
	}
	argv := h.runs[i].Argv
	at := slices.Index(argv, "--append-system-prompt-file")
	if at < 0 {
		t.Fatalf("argv has no prompt file: %q", argv)
	}
	return argv[at+2:]
}

// TestChatPassesTheParametersToClaudeAndKeepsThem checks the claude parameters of forge chat: --model and --effort
// first, then the words after "--", all after the flags of forge and before the message. chat.json keeps them, so
// the next start of the chat uses them again with no flag. New parameters replace the kept ones, and "--" alone
// makes the chat forget them.
func TestChatPassesTheParametersToClaudeAndKeepsThem(t *testing.T) {
	e, h, run := chatSetup(t)
	code, _, errOut := runCmd(e, "chat", "--model", "fable", "--effort", "high", "--message", "summarise the run", "--", "--verbose", "--name=forge chat")
	if code != 0 {
		t.Fatalf("chat exit %d: %s", code, errOut)
	}
	want := []string{"--model", "fable", "--effort", "high", "--verbose", "--name=forge chat", "summarise the run"}
	if got := chatTail(t, h, 0); !slices.Equal(got, want) {
		t.Fatalf("claude got %q after the prompt file, want %q", got, want)
	}
	saved, err := readChatFile(run.Dir)
	if err != nil || !slices.Equal(saved.Params, want[:6]) {
		t.Fatalf("chat.json params = %q, %v, want %q", saved.Params, err, want[:6])
	}

	// The terminal is gone. A new chat command with no parameter uses the kept ones.
	if code, _, errOut := runCmd(e, "chat"); code != 0 {
		t.Fatalf("second chat exit %d: %s", code, errOut)
	}
	if got := chatTail(t, h, 1); !slices.Equal(got, want[:6]) {
		t.Fatalf("the second chat gave claude %q, want the kept parameters %q", got, want[:6])
	}

	if code, _, errOut := runCmd(e, "chat", "--", "--model", "opus"); code != 0 {
		t.Fatalf("third chat exit %d: %s", code, errOut)
	}
	if got := chatTail(t, h, 2); !slices.Equal(got, []string{"--model", "opus"}) {
		t.Fatalf("the third chat gave claude %q, want only the new parameters", got)
	}

	if code, _, errOut := runCmd(e, "chat", "--"); code != 0 {
		t.Fatalf("fourth chat exit %d: %s", code, errOut)
	}
	if got := chatTail(t, h, 3); len(got) != 0 {
		t.Fatalf("the fourth chat gave claude %q, want no parameter", got)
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
		"the session of the chat":      {"the claude parameter --resume is not allowed", []string{"--", "--resume", "abc"}},
		"the settings, with an equals": {"the claude parameter --settings is not allowed", []string{"--", "--verbose", "--settings=/tmp/x.json"}},
		"print mode":                   {"the claude parameter -p is not allowed", []string{"--", "-p"}},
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
// it gets the parameters that the chat keeps, before the first prompt.
func TestDriverStartsTheChatWithItsParameters(t *testing.T) {
	e, h, run := chatSetup(t)
	waitingRound(t, run)
	if err := writeChatFile(run.Dir, chatFile{Params: []string{"--model", "fable"}}); err != nil {
		t.Fatal(err)
	}
	e.tellChatAboutWait(run, io.Discard)
	tail := chatTail(t, h, 0)
	if len(tail) != 3 || !slices.Equal(tail[:2], []string{"--model", "fable"}) || !strings.Contains(tail[2], run.AsksPath()) {
		t.Fatalf("claude got %q after the prompt file, want --model fable and then the first prompt", tail)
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
