// Package agent starts, watches, and closes the claude agents that forge runs in herdr-app terminals.
// It builds the prompt, the settings, and the MCP config of each try, answers the start dialogs,
// and sends the task. Every call to the outside goes through hc, so tests use hc.Fake.
package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"forge/internal/hc"
	"forge/internal/refs"
	"forge/internal/rules"
	"forge/internal/store"
)

// defaultTrustWait is how long the start dialogs may take before the agent counts as stuck.
const defaultTrustWait = 20 * time.Second

// trustStepWait is how long the screen may stay the same after a key press.
const trustStepWait = 3 * time.Second

// trustPoll is the pause between two reads of the screen while the start dialogs run.
const trustPoll = 500 * time.Millisecond

// changePoll is the pause between two reads while the screen is checked for a change.
const changePoll = 200 * time.Millisecond

// stuckTail is how many characters of the screen a stuck error keeps.
const stuckTail = 500

// taskCheckLines is how many screen lines are read to see whether the task arrived.
const taskCheckLines = 80

// taskCheckChars is how many characters of the task must be on screen to count as arrived.
const taskCheckChars = 40

// Starter starts agents through an hc client. Its fields are the outside world, so tests replace them.
// Build it with New, or set every field.
type Starter struct {
	// HC runs the terminals.
	HC hc.Client
	// Home is the forge home, which holds roles/, models.json, deny-floor.json, and SOURCES.md.
	Home string
	// Sleep waits for the given time. Tests use a fake clock.
	Sleep func(time.Duration)
	// Now returns the current time. Tests use a fake clock.
	Now func() time.Time
	// LoginPath returns the PATH of the login shell.
	LoginPath func() []string
	// MCPRegistry is the file with the mcpServers of the MCP roles.
	MCPRegistry string
	// TrustWait is how long the start dialogs may take.
	TrustWait time.Duration
}

// Spec describes one try of one node that Start runs.
type Spec struct {
	// Run is the run that the node belongs to.
	Run store.Run
	// Round is the round number.
	Round int
	// Node is the node id.
	Node string
	// Try is the try number, from 1.
	Try int
	// Role is the agent role, which picks the prompt, the model, and the MCP config.
	Role string
	// ModelRole is the row of the models file that the node takes its model and its effort from, when that row
	// is not the row of Role. A fix node has the code role and the model row "fix". Empty means Role.
	ModelRole string
	// Cwd is the folder the terminal starts in.
	Cwd string
	// Task is the task text that the agent gets.
	Task string
	// ExtraDirs are more folders the agent may read and write.
	ExtraDirs []string
}

// Started describes a terminal that Start left running.
type Started struct {
	// Terminal is the hc address of the terminal.
	Terminal string
	// Name is the hc terminal name.
	Name string
	// Model is the model that the agent runs.
	Model string
}

// New returns a Starter that uses the real defaults: the forge home, the MCP registry, the trust wait,
// and the real clock. The client is the hc client that runs the terminals.
func New(client hc.Client) Starter {
	return Starter{
		HC:          client,
		Home:        rules.Home(),
		Sleep:       time.Sleep,
		Now:         time.Now,
		LoginPath:   rules.LoginShellPath,
		MCPRegistry: DefaultRegistry(),
		TrustWait:   defaultTrustWaitFromEnv(),
	}
}

// DefaultRegistry returns $FORGE_MCP_REGISTRY, else ~/.claude/mcp-servers.json.
// The forge agents and the chat read their MCP servers from this file.
func DefaultRegistry() string {
	if p := os.Getenv("FORGE_MCP_REGISTRY"); p != "" {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(".claude", "mcp-servers.json")
	}
	return filepath.Join(home, ".claude", "mcp-servers.json")
}

// defaultTrustWaitFromEnv returns $FORGE_TRUST_WAIT_MS in milliseconds, else 20 seconds.
func defaultTrustWaitFromEnv() time.Duration {
	ms, err := strconv.Atoi(os.Getenv("FORGE_TRUST_WAIT_MS"))
	if err != nil {
		return defaultTrustWait
	}
	return time.Duration(ms) * time.Millisecond
}

// Start runs one try of a node: it writes the files of the try, starts claude in a terminal,
// answers the start dialogs, sends the task when it did not arrive, and writes the spawn record.
// A dialog that stays open closes the terminal and returns an error.
func (s Starter) Start(sp Spec) (Started, error) {
	modelRole := sp.Role
	if sp.ModelRole != "" {
		modelRole = sp.ModelRole
	}
	choice, err := s.model(modelRole)
	if err != nil {
		return Started{}, err
	}
	dir := sp.Run.SpawnDir(sp.Round)
	base := fmt.Sprintf("%s-t%d", sp.Node, sp.Try)
	prompt, err := s.promptText(sp.Role)
	if err != nil {
		return Started{}, err
	}
	promptPath := filepath.Join(dir, base+"-prompt.md")
	if err := writeFile(promptPath, []byte(prompt)); err != nil {
		return Started{}, err
	}
	deny, err := rules.Deny(rules.DenyInput{
		Home:        s.Home,
		Main:        sp.Run.Main,
		RunDir:      sp.Run.Dir,
		RunWorktree: sp.Run.Worktree,
		Cwd:         sp.Cwd,
		Role:        sp.Role,
	})
	if err != nil {
		return Started{}, err
	}
	settings, err := s.settingsJSON(sp, deny)
	if err != nil {
		return Started{}, err
	}
	settingsPath := filepath.Join(dir, base+"-settings.json")
	if err := writeFile(settingsPath, settings); err != nil {
		return Started{}, err
	}
	mcp, err := s.mcpConfig(sp.Role)
	if err != nil {
		return Started{}, err
	}
	mcpPath := filepath.Join(dir, base+"-mcp.json")
	if err := writeFile(mcpPath, mcp); err != nil {
		return Started{}, err
	}
	srcDirs, err := s.sourceDirs(sp)
	if err != nil {
		return Started{}, err
	}
	withSources := sp
	withSources.ExtraDirs = append(append([]string{}, sp.ExtraDirs...), srcDirs...)
	dirs := addDirs(withSources)
	task := taskText(sp)
	if err := writeFile(sp.Run.TaskPath(sp.Round, sp.Node, sp.Try), []byte(task)); err != nil {
		return Started{}, err
	}
	args := claudeArgs(claudeFiles{
		role:     sp.Role,
		mcp:      mcpPath,
		settings: settingsPath,
		prompt:   promptPath,
		model:    choice.Model,
		effort:   choice.Effort,
		deny:     deny,
		dirs:     dirs,
	})
	name := hc.TerminalName(sp.Run.ID, sp.Round, sp.Node, sp.Try)
	label := fmt.Sprintf("%s/%d/%s", sp.Run.ID, sp.Round, sp.Node)
	terminal, raw, err := s.HC.Run(hc.RunOptions{
		Name:  name,
		Cwd:   sp.Cwd,
		Label: label,
		Argv:  append(append([]string{"claude"}, args...), task),
	})
	if err != nil {
		return Started{}, fmt.Errorf("spawn: hc run failed: %w", err)
	}
	trust := s.acceptTrust(terminal, append([]string{sp.Cwd}, dirs...))
	if err := s.deliverTask(terminal, task, raw); err != nil {
		return Started{}, errors.Join(err, s.Close(sp.Run, sp.Round, sp.Node, sp.Try, terminal))
	}
	if err := writeRecord(filepath.Join(dir, base+".json"), record{
		Role:     sp.Role,
		Name:     name,
		Terminal: terminal,
		Model:    choice.Model,
		Trusted:  trust.trusted,
		Stuck:    trust.stuck,
	}); err != nil {
		return Started{}, errors.Join(err, s.Close(sp.Run, sp.Round, sp.Node, sp.Try, terminal))
	}
	if trust.stuck {
		closeErr := s.Close(sp.Run, sp.Round, sp.Node, sp.Try, terminal)
		return Started{}, errors.Join(fmt.Errorf("spawn: dialog not answered: %s", lastChars(trust.screen, stuckTail)), closeErr)
	}
	return Started{Terminal: terminal, Name: name, Model: choice.Model}, nil
}

// model returns the model and the effort of a role from <home>/models.json. The file holds for every run.
func (s Starter) model(role string) (rules.ModelChoice, error) {
	return rules.ModelFor(s.Home, role)
}

// sourceDirs returns the read and write folders of the home and project SOURCES.md files that apply
// to the role of the spec. Only folders that exist on disk are returned.
func (s Starter) sourceDirs(sp Spec) ([]string, error) {
	home, err := os.ReadFile(filepath.Join(s.Home, "SOURCES.md"))
	if err != nil {
		return nil, fmt.Errorf("read home SOURCES.md: %w", err)
	}
	project, err := readOptional(filepath.Join(sp.Run.Main, ".forge", "SOURCES.md"))
	if err != nil {
		return nil, err
	}
	var out []string
	for _, d := range rules.SourceDirs(sp.Role, string(home), string(project)) {
		if info, err := os.Stat(d); err == nil && info.IsDir() {
			out = append(out, d)
		}
	}
	return out, nil
}

// promptText joins roles/_common.md, roles/_bare.md for a bare role, and roles/<role>.md.
// A missing _common.md is skipped. A missing _bare.md is an error for a bare role, because a bare role
// has no user setup. A missing role file is an error.
func (s Starter) promptText(role string) (string, error) {
	var parts []string
	common, err := os.ReadFile(filepath.Join(s.Home, "roles", "_common.md"))
	switch {
	case err == nil:
		parts = append(parts, strings.TrimSpace(string(common)))
	case !errors.Is(err, fs.ErrNotExist):
		return "", fmt.Errorf("read common role prompt: %w", err)
	}
	if rules.BareRole(role) {
		bare, err := os.ReadFile(filepath.Join(s.Home, "roles", "_bare.md"))
		if err != nil {
			return "", fmt.Errorf("read bare role prompt for %s: %w", role, err)
		}
		parts = append(parts, strings.TrimSpace(string(bare)))
	}
	own, err := os.ReadFile(filepath.Join(s.Home, "roles", role+".md"))
	if err != nil {
		return "", fmt.Errorf("no role prompt for %s: %w", role, err)
	}
	parts = append(parts, strings.TrimSpace(string(own)))
	return strings.Join(parts, "\n\n---\n\n") + "\n", nil
}

// settingsFile is the JSON shape of the settings file of one agent.
type settingsFile struct {
	Permissions                       permissions       `json:"permissions"`
	SkipDangerousModePermissionPrompt bool              `json:"skipDangerousModePermissionPrompt"`
	EnableAllProjectMcpServers        bool              `json:"enableAllProjectMcpServers"`
	Attribution                       attribution       `json:"attribution"`
	IncludeCoAuthoredBy               bool              `json:"includeCoAuthoredBy"`
	Env                               map[string]string `json:"env"`
}

// permissions is the permissions block of the settings file.
type permissions struct {
	Deny        []string `json:"deny"`
	DefaultMode string   `json:"defaultMode"`
}

// attribution turns off the commit and PR credit lines that claude adds.
type attribution struct {
	Commit string `json:"commit"`
	PR     string `json:"pr"`
}

// settingsJSON builds the settings file of one try. Only an MCP role loads the project MCP servers.
func (s Starter) settingsJSON(sp Spec, deny []string) ([]byte, error) {
	out := settingsFile{
		Permissions:                       permissions{Deny: deny, DefaultMode: "bypassPermissions"},
		SkipDangerousModePermissionPrompt: true,
		EnableAllProjectMcpServers:        rules.MCPRole(sp.Role),
		Env: map[string]string{
			"FORGE_RUN":  sp.Run.Dir,
			"FORGE_NODE": fmt.Sprintf("%s-t%d", sp.Node, sp.Try),
			"PATH":       rules.AgentPath(s.LoginPath),
		},
	}
	data, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode settings: %w", err)
	}
	return append(data, '\n'), nil
}

// mcpFile is the content of the MCP config file of one agent.
type mcpFile struct {
	MCPServers json.RawMessage `json:"mcpServers"`
}

// mcpConfig returns the MCP config of a role. An MCP role gets the mcpServers of the registry.
// Any other role gets an empty list, and claude runs with --strict-mcp-config.
func (s Starter) mcpConfig(role string) ([]byte, error) {
	servers := json.RawMessage("{}")
	if rules.MCPRole(role) {
		data, err := os.ReadFile(s.MCPRegistry)
		switch {
		case err == nil:
			var reg mcpFile
			if err := json.Unmarshal(data, &reg); err != nil {
				return nil, fmt.Errorf("parse MCP registry %s: %w", s.MCPRegistry, err)
			}
			if len(reg.MCPServers) > 0 {
				servers = reg.MCPServers
			}
		case !errors.Is(err, fs.ErrNotExist):
			return nil, fmt.Errorf("read MCP registry %s: %w", s.MCPRegistry, err)
		}
	}
	out, err := json.MarshalIndent(mcpFile{MCPServers: servers}, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode MCP config: %w", err)
	}
	return append(out, '\n'), nil
}

// claudeFiles holds the parts of the claude command line that depend on the try.
type claudeFiles struct {
	role     string
	mcp      string
	settings string
	prompt   string
	model    string
	effort   string
	deny     []string
	dirs     []string
}

// claudeArgs returns the claude flags in the order that forge uses. The task is added by the caller.
func claudeArgs(f claudeFiles) []string {
	args := []string{"--setting-sources", "user", "--mcp-config", f.mcp}
	if rules.BareRole(f.role) {
		args = []string{"--safe-mode", "--mcp-config", f.mcp}
	}
	if !rules.MCPRole(f.role) {
		args = append(args, "--strict-mcp-config")
	}
	args = append(args, "--disallowedTools")
	args = append(args, f.deny...)
	args = append(args, "--add-dir")
	args = append(args, f.dirs...)
	args = append(args, "--permission-mode", "bypassPermissions", "--settings", f.settings,
		"--append-system-prompt-file", f.prompt, "--model", f.model)
	// With no effort in the models file, claude takes its own level.
	if f.effort != "" {
		args = append(args, "--effort", f.effort)
	}
	return args
}

// addDirs returns the run folder, the round folder, and the extra folders, without the cwd and without duplicates.
func addDirs(sp Spec) []string {
	candidates := append([]string{sp.Run.Dir, sp.Run.RoundDir(sp.Round)}, sp.ExtraDirs...)
	cwd := filepath.Clean(sp.Cwd)
	var out []string
	for _, d := range candidates {
		if d == "" {
			continue
		}
		clean := filepath.Clean(d)
		if clean == cwd || containsString(out, clean) {
			continue
		}
		out = append(out, clean)
	}
	return out
}

// containsString reports whether list holds s.
func containsString(list []string, s string) bool {
	for _, item := range list {
		if item == s {
			return true
		}
	}
	return false
}

// taskText returns the task that claude gets: the task, a separator, and the forge lines with the output path.
// When the run has references, the forge lines name their index first.
func taskText(sp Spec) string {
	refLine := ""
	if index, ok := refs.IndexPath(sp.Run.Dir); ok {
		refLine = fmt.Sprintf("\nReferences for this run: %s (read it first; open only the references you need).", index)
	}
	return fmt.Sprintf("%s\n\n---\nforge: run %s, round %d, node %s, try %d.%s\nWrite your full output to %s.",
		sp.Task, sp.Run.ID, sp.Round, sp.Node, sp.Try, refLine, sp.Run.OutPath(sp.Round, sp.Node))
}

// deliverTask sends the task when the first message was not sent and the task is not on the screen.
// It reads the screen first, because a send that failed may still have arrived.
func (s Starter) deliverTask(terminal, task string, raw map[string]any) error {
	sent, known := hc.FirstMessageSent(raw)
	if !known || sent {
		return nil
	}
	screen, _ := s.HC.Read(terminal, taskCheckLines)
	if strings.Contains(screen, firstChars(task, taskCheckChars)) {
		return nil
	}
	if err := s.HC.Send(terminal, task); err != nil {
		return fmt.Errorf("spawn: send task: %w", err)
	}
	return nil
}

// firstChars returns the first n characters of text.
func firstChars(text string, n int) string {
	runes := []rune(text)
	if len(runes) <= n {
		return text
	}
	return string(runes[:n])
}

// lastChars returns the last n characters of text.
func lastChars(text string, n int) string {
	runes := []rune(text)
	if len(runes) <= n {
		return text
	}
	return string(runes[len(runes)-n:])
}

// record is the spawn record of one try, saved as <node>-t<try>.json.
type record struct {
	Role     string `json:"role"`
	Name     string `json:"name"`
	Terminal string `json:"terminal"`
	Model    string `json:"model"`
	Trusted  bool   `json:"trusted"`
	Stuck    bool   `json:"stuck"`
}

// writeRecord saves the spawn record of a try.
func writeRecord(path string, rec record) error {
	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return fmt.Errorf("encode spawn record: %w", err)
	}
	return writeFile(path, append(data, '\n'))
}

// Nudge sends the reminder to an agent that has not written its output. A proof node reminds it about result.md.
func (s Starter) Nudge(terminal, outPath string, proof bool) error {
	text := fmt.Sprintf("forge: your output file %s is missing or has no STATUS: line. Write it now, with your result, a SUMMARY: line, and STATUS: done or STATUS: failed: <reason> as the last line.", outPath)
	if proof {
		text = fmt.Sprintf("forge: your result file %s is missing or has no VERDICT: line. Write it now, with VERDICT:, MUTATION:, the sections, a SUMMARY: line, and STATUS: done as the last line.", outPath)
	}
	if err := s.HC.Send(terminal, text); err != nil {
		return fmt.Errorf("nudge %s: %w", terminal, err)
	}
	return nil
}

// State returns the state of an agent terminal.
func (s Starter) State(terminal string) hc.State {
	return hc.AgentState(s.HC, terminal, s.Sleep)
}

// Close saves the screen of a live terminal to the spawn folder and then kills it.
// A terminal that is not live is not an error, and an empty terminal address does nothing.
func (s Starter) Close(run store.Run, round int, node string, try int, terminal string) error {
	if terminal == "" || !hc.IsLive(s.HC, terminal) {
		return nil
	}
	screen, err := s.HC.Read(terminal, 400)
	if err != nil {
		return fmt.Errorf("read screen of %s: %w", terminal, err)
	}
	path := filepath.Join(run.SpawnDir(round), fmt.Sprintf("%s-t%d-%d.screen.txt", node, try, s.Now().UnixMilli()))
	if err := writeFile(path, []byte(screen+"\n")); err != nil {
		return err
	}
	if err := s.HC.Kill(terminal); err != nil {
		return fmt.Errorf("kill %s: %w", terminal, err)
	}
	return nil
}

// ArchiveOutput moves the output file of a node to its try name, so a new try starts with no output file.
// A missing output file is not an error.
func ArchiveOutput(run store.Run, round int, node string, try int) error {
	src := run.OutPath(round, node)
	if _, err := os.Stat(src); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return fmt.Errorf("stat output %s: %w", src, err)
	}
	if err := os.Rename(src, run.OutTryPath(round, node, try)); err != nil {
		return fmt.Errorf("archive output %s: %w", src, err)
	}
	return nil
}

// trustResult is what the start dialogs ended with.
type trustResult struct {
	trusted bool
	stuck   bool
	screen  string
}

// Patterns of the start dialogs. dialogRe names every dialog button that forge knows.
var (
	addedDirRe = regexp.MustCompile(`Adding a new directory:\s*\n\s*([^\n]+?)\s*\n`)
	readyRe    = regexp.MustCompile(`(?m)^\s*❯ \s*$`)
	dialogRe   = regexp.MustCompile(`No, exit|Yes, add it|Yes, I trust this folder|Yes, I accept|Allow external CLAUDE\.md file imports`)
)

// acceptTrust answers the start dialogs of claude. It says yes to a new folder and to an --add-dir folder
// that is in allowed. It never says yes to another folder. It answers bypass mode, and it keeps the safe
// answer to the CLAUDE.md import question. It returns when claude is ready, or when the wait runs out.
func (s Starter) acceptTrust(terminal string, allowed []string) trustResult {
	allowedSet := make(map[string]bool, len(allowed))
	for _, d := range allowed {
		allowedSet[realPath(d)] = true
	}
	until := s.Now().Add(s.TrustWait)
	trusted := false
	screen := ""
	answer := func(keys ...string) {
		_ = s.HC.Keys(terminal, keys...)
		s.waitChange(terminal, screen)
	}
	for s.Now().Before(until) {
		screen = s.readScreen(terminal)
		if m := addedDirRe.FindStringSubmatch(screen); m != nil {
			if !allowedSet[realPath(m[1])] {
				return trustResult{trusted: trusted, stuck: true, screen: screen}
			}
			answer("down", "enter")
			continue
		}
		if strings.Contains(screen, "Yes, I trust this folder") {
			answer("down", "enter")
			trusted = true
			continue
		}
		if strings.Contains(screen, "Yes, I accept") {
			answer("down", "enter")
			continue
		}
		if strings.Contains(screen, "Allow external CLAUDE.md file imports") {
			answer("enter")
			continue
		}
		if readyRe.MatchString(screen) || strings.Contains(screen, "esc to interrupt") || strings.Contains(screen, "⏺") {
			return trustResult{trusted: trusted, stuck: false, screen: screen}
		}
		s.Sleep(trustPoll)
	}
	return trustResult{trusted: trusted, stuck: dialogRe.MatchString(screen), screen: screen}
}

// AcceptTrust answers the start dialogs of a terminal that claude started with these folders.
// It says yes to the folders in allowed and leaves any other dialog on the screen. It reports whether the folder was trusted.
func (s Starter) AcceptTrust(terminal string, allowed []string) bool {
	return s.acceptTrust(terminal, allowed).trusted
}

// waitChange waits up to 3 seconds for the screen to differ from before, so one dialog never gets two answers.
func (s Starter) waitChange(terminal, before string) {
	until := s.Now().Add(trustStepWait)
	for s.Now().Before(until) {
		if s.readScreen(terminal) != before {
			return
		}
		s.Sleep(changePoll)
	}
}

// readScreen returns the whole screen of a terminal. A failed read gives an empty screen, so the wait goes on.
func (s Starter) readScreen(terminal string) string {
	screen, err := s.HC.Read(terminal, 0)
	if err != nil {
		return ""
	}
	return screen
}

// realPath returns the path with symbolic links resolved. A path that cannot be resolved stays as it is.
func realPath(p string) string {
	resolved, err := filepath.EvalSymlinks(p)
	if err != nil {
		return p
	}
	return resolved
}

// writeFile writes data to path and creates the folder first.
func writeFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create folder for %s: %w", path, err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// readOptional returns the text of a file, or "" when the file does not exist.
func readOptional(path string) (string, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	return string(data), nil
}
