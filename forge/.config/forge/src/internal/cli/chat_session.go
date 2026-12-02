package cli

import (
	"encoding/json"
	"io"
	"path/filepath"
	"strings"
)

// sessionStartInput is the part of the SessionStart hook input of Claude that forge reads.
type sessionStartInput struct {
	SessionID string `json:"session_id"`
	AgentID   string `json:"agent_id"`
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

// cmdChatSession is the SessionStart hook of the chat. It reads the hook input from the standard input
// and saves a changed session ID in chat.json. The terminal of chat.json stays.
// It writes nothing when the ID is the same, so it cannot undo a write of startChat.
// An input without a valid session ID changes nothing, and the session of a subagent is not saved.
func cmdChatSession(e Env, args []string, _ io.Writer) error {
	f, err := parseArgs(args, []string{"dir"}, nil)
	if err != nil {
		return err
	}
	dir := f.get("dir")
	if len(f.pos) > 0 || dir == "" {
		return usagef("forge chat-session --dir <chat folder>")
	}
	if e.Stdin == nil || !exists(filepath.Join(dir, "chat.json")) {
		return nil
	}
	var in sessionStartInput
	if err := json.NewDecoder(e.Stdin).Decode(&in); err != nil {
		return nil
	}
	if in.AgentID != "" || !sessionIDRe.MatchString(in.SessionID) {
		return nil
	}
	chat, err := readChatFile(dir)
	if err != nil {
		return err
	}
	if chat.Session == in.SessionID {
		return nil
	}
	chat.Session = in.SessionID
	return writeChatFile(dir, chat)
}
