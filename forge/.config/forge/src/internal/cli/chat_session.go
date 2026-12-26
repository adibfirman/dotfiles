package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// sessionStartInput is the part of the SessionStart hook input that forge reads. Claude sends session_id and
// agent_id. Agy sends conversationId and hookEventName.
type sessionStartInput struct {
	SessionID      string `json:"session_id"`
	AgentID        string `json:"agent_id"`
	ConversationID string `json:"conversationId"`
	HookEventName  string `json:"hookEventName"`
}

// isAgy reports whether the input comes from an agy hook.
func (in sessionStartInput) isAgy() bool {
	return in.ConversationID != "" || in.HookEventName != ""
}

// session returns the session ID of the input, from whichever agent sent it.
func (in sessionStartInput) session() string {
	if in.ConversationID != "" {
		return in.ConversationID
	}
	return in.SessionID
}

// chatSessionHook returns the hooks setting of the chat. Claude runs the command on each SessionStart:
// at the start, after /clear, and after /resume. The command saves the session ID in chat.json of place.
func (e Env) chatSessionHook(place string) map[string]any {
	command := shellQuote(e.Executable) + " chat-session --dir " + shellQuote(place)
	return map[string]any{
		"SessionStart": []any{
			map[string]any{"hooks": []any{
				map[string]any{"type": "command", "command": command, "timeout": 10},
			}},
		},
	}
}

// shellQuote returns s as one word of a POSIX shell command.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// chatSessionUse is the usage line of forge chat-session.
const chatSessionUse = "forge chat-session [--dir <chat folder>] [--from-env]"

// cmdChatSession is the SessionStart hook of the chat. It reads the hook input from the standard input
// and saves a changed session ID in chat.json. The other fields of chat.json stay.
// It writes nothing when the ID is the same, so it cannot undo a write of startChat.
// An input without a valid session ID changes nothing, and the session of a subagent is not saved.
//
// With --from-env the folder comes from FORGE_CHAT_DIR and the prompt file from FORGE_CHAT_PROMPT. Outside a
// forge chat FORGE_CHAT_DIR is empty, and the command prints {} and does nothing else.
// For an agy input the command prints the chat prompt as a system message that agy injects into the session.
func cmdChatSession(e Env, args []string, out io.Writer) error {
	f, err := parseArgs(args, []string{"dir"}, []string{"from-env"})
	if err != nil {
		return err
	}
	fromEnv := f.flag("from-env")
	dir, promptPath := f.get("dir"), ""
	if fromEnv {
		envDir := e.env("FORGE_CHAT_DIR")
		if envDir == "" && dir == "" {
			fmt.Fprint(out, "{}\n")
			return nil
		}
		if dir == "" {
			dir = envDir
		}
		promptPath = e.env("FORGE_CHAT_PROMPT")
	}
	if len(f.pos) > 0 || dir == "" {
		return usagef("%s", chatSessionUse)
	}
	var in sessionStartInput
	decoded := e.Stdin != nil && json.NewDecoder(e.Stdin).Decode(&in) == nil
	if !decoded {
		in = sessionStartInput{}
	}
	if err := saveChatSession(dir, in); err != nil {
		return err
	}
	if in.isAgy() || (fromEnv && !decoded) {
		return writeAgyHookOutput(out, promptPath, in.isAgy())
	}
	return nil
}

// saveChatSession saves the session ID of the hook input in chat.json of dir, and keeps every other field.
// It changes nothing when chat.json is missing, when the ID is no UUID, when a subagent sent the input,
// or when the ID is the saved one.
func saveChatSession(dir string, in sessionStartInput) error {
	id := in.session()
	if in.AgentID != "" || !sessionIDRe.MatchString(id) || !exists(filepath.Join(dir, "chat.json")) {
		return nil
	}
	chat, err := readChatFile(dir)
	if err != nil {
		return err
	}
	if chat.Session == id {
		return nil
	}
	chat.Session = id
	return writeChatFile(dir, chat)
}

// writeAgyHookOutput prints the JSON answer of an agy SessionStart hook: the content of the prompt file as an
// injected system message, or {} when there is no readable prompt.
func writeAgyHookOutput(out io.Writer, promptPath string, inject bool) error {
	if inject && promptPath != "" {
		if data, err := os.ReadFile(promptPath); err == nil && strings.TrimSpace(string(data)) != "" {
			return writeCompactJSON(out, map[string]any{"injectSteps": []any{
				map[string]any{"systemMessage": map[string]any{"systemMessage": string(data)}},
			}})
		}
	}
	fmt.Fprint(out, "{}\n")
	return nil
}

// writeCompactJSON prints v as one line of JSON with a final newline.
func writeCompactJSON(out io.Writer, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("encode JSON: %w", err)
	}
	fmt.Fprintf(out, "%s\n", data)
	return nil
}
