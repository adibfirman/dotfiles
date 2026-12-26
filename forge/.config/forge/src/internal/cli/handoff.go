package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"forge/internal/hc"
	"forge/internal/refs"
	"forge/internal/rules"
)

// handoffTimeout is how long the headless agent may take to write the recap.
const handoffTimeout = 10 * time.Minute

// ansiRe matches the terminal escape sequences that a headless agent can print: CSI and OSC sequences.
var ansiRe = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)`)

// handoffFallback is the handoff instruction that forge uses when the handoff skill file is missing.
const handoffFallback = `Write a handoff document that summarises this conversation so a fresh agent can continue the work.

Start the document with the date and time you wrote it. Tell the next agent that every claim was true then but may have moved on, so it must check any state (branches, PRs, issues) before it acts on it.

Include a "Suggested skills" section that names the skills the next agent should load.

Do not copy content that other artifacts already hold (specs, plans, issues, commits, diffs). Reference them by path or URL instead.

Redact any sensitive information, such as API keys, passwords, or personal data.`

// cmdHandoff asks the chat agent of the run for a handoff recap, saves the recap as a reference of the run,
// and clears the chat state, so the next forge chat can start on any agent.
// With --reset it clears the chat state with no recap.
func cmdHandoff(e Env, args []string, out io.Writer) error {
	f, err := parseArgs(args, []string{"run"}, []string{"reset", "json"})
	if err != nil {
		return err
	}
	run, old, err := e.findRun(f.get("run"))
	if err != nil {
		return err
	}
	if old {
		return refusef("an old run is read-only: forge handoff works on a run of the new format")
	}
	chat, err := readChatFile(run.Dir)
	if err != nil {
		return err
	}
	live := chat.Terminal != "" && hc.IsLive(e.Hc, chat.Terminal)
	if f.flag("reset") {
		if live {
			if err := e.Hc.Kill(chat.Terminal); err != nil {
				return refusef("could not close the chat %s: %v", chat.Terminal, err)
			}
		}
		if err := writeChatFile(run.Dir, chatFile{}); err != nil {
			return err
		}
		if f.flag("json") {
			return writeJSON(out, map[string]any{"reset": true})
		}
		fmt.Fprint(out, "chat state reset\n")
		return nil
	}
	if chat.Session == "" {
		return refusef("no saved chat session to hand off (use --reset to clear chat state without a recap)")
	}
	if live {
		if err := e.Hc.Kill(chat.Terminal); err != nil {
			return refusef("could not close the chat %s: %v", chat.Terminal, err)
		}
	}
	agentName, profile := e.chatAgent(run.Dir, chat.Agent)
	cwd := run.Worktree
	if !isDir(cwd) {
		cwd = run.Dir
	}
	prompt := e.handoffPrompt(strings.Join(f.pos, " "))
	raw, err := e.runHandoff(cwd, profile, chat.Session, prompt)
	if err != nil {
		return refusef("the handoff of the %s chat failed, and chat.json stays: %v", agentName, err)
	}
	doc := strings.TrimSpace(ansiRe.ReplaceAllString(raw, ""))
	if doc == "" {
		return refusef("the %s agent returned no handoff text, and chat.json stays", agentName)
	}
	item, err := e.saveHandoff(run.Dir, agentName, doc)
	if err != nil {
		return err
	}
	if err := writeChatFile(run.Dir, chatFile{}); err != nil {
		return err
	}
	if f.flag("json") {
		return writeJSON(out, map[string]any{"file": "refs/" + item.File, "agent": agentName})
	}
	fmt.Fprintf(out, "handoff saved: refs/%s\n", item.File)
	return nil
}

// saveHandoff writes the recap in a temp folder and adds it as a reference of the run.
func (e Env) saveHandoff(runDir, agentName, doc string) (refs.Item, error) {
	tmpDir, err := os.MkdirTemp("", "forge-handoff-")
	if err != nil {
		return refs.Item{}, fmt.Errorf("make a temp folder for the handoff: %w", err)
	}
	defer os.RemoveAll(tmpDir)
	name := fmt.Sprintf("handoff-%s-%s.md", agentName, time.Now().Format("20060102-150405"))
	tmpFile := filepath.Join(tmpDir, name)
	if err := os.WriteFile(tmpFile, []byte(doc+"\n"), 0o644); err != nil {
		return refs.Item{}, fmt.Errorf("write %s: %w", tmpFile, err)
	}
	added, err := e.fetchRefs(runDir, []refReq{{refs: []string{tmpFile}, cwd: tmpDir}})
	if err != nil {
		return refs.Item{}, err
	}
	if len(added) == 0 {
		return refs.Item{}, refusef("the handoff was not added to the references, and chat.json stays")
	}
	return added[0], nil
}

// handoffPrompt returns the prompt for the headless agent: the handoff instructions, the rules that make it print
// the document instead of saving it, and the focus text.
func (e Env) handoffPrompt(focus string) string {
	instructions := handoffFallback
	if data, err := os.ReadFile(e.handoffSkillPath()); err == nil {
		if body := strings.TrimSpace(frontMatterRe.ReplaceAllString(string(data), "")); body != "" {
			instructions = body
		}
	}
	var b strings.Builder
	b.WriteString("Hand off this conversation to a fresh agent. Follow the handoff instructions below, with these overrides:\n")
	b.WriteString("- Do not write any file, not in the temporary folder and not in the workspace. Do not edit any file.\n")
	b.WriteString("- Print ONLY the complete markdown handoff document to standard output. Add no preface and no closing remark.\n\n")
	b.WriteString("Handoff instructions:\n\n")
	b.WriteString(instructions)
	b.WriteString("\n")
	if focus = strings.TrimSpace(focus); focus != "" {
		b.WriteString("\nFocus of the next session: " + focus + "\n")
	}
	return b.String()
}

// handoffSkillPath returns the path of the handoff skill: FORGE_HANDOFF_SKILL, else ~/.claude/skills/handoff/SKILL.md.
func (e Env) handoffSkillPath() string {
	if p := e.env("FORGE_HANDOFF_SKILL"); p != "" {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil {
		home = "."
	}
	return filepath.Join(home, ".claude", "skills", "handoff", "SKILL.md")
}

// runHandoff runs the agent headless through HandoffRunner, or the real command when that is nil.
func (e Env) runHandoff(cwd string, profile rules.AgentProfile, session, prompt string) (string, error) {
	if e.HandoffRunner != nil {
		return e.HandoffRunner(cwd, profile, session, prompt)
	}
	argv := append(profile.ChatArgsFor("", ""), "--resume", session, "-p", prompt)
	ctx, cancel := context.WithTimeout(context.Background(), handoffTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, profile.Command, argv...)
	cmd.Dir = cwd
	cmd.Env = append(os.Environ(), "PATH="+rules.AgentPath(e.loginPath))
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return "", fmt.Errorf("%s took longer than %s", profile.Command, handoffTimeout)
		}
		tail := strings.TrimSpace(stderr.String())
		if len(tail) > 400 {
			tail = tail[len(tail)-400:]
		}
		return "", fmt.Errorf("%s failed: %v: %s", profile.Command, err, tail)
	}
	return stdout.String(), nil
}
