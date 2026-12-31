// Package agent starts, watches, and closes the CLI agents that forge runs in herdr-app terminals.
// It builds the brief file of each try, starts the configured agent CLI via env, answers the start
// dialogs, and sends the brief path. Every call to the outside goes through hc, so tests use hc.Fake.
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

// Starter starts agents through an hc client. Its fields are the outside world, so tests replace them.
// Build it with New, or set every field.
type Starter struct {
	// HC runs the terminals.
	HC hc.Client
	// Home is the forge home, which holds roles/, agents.json, models.json, deny-floor.json, and SOURCES.md.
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
	// Role is the agent role, which picks the prompt and the rules.
	Role string
	// ModelRole is the row of the models and agents files that the node takes its agent, model, and effort from,
	// when that row is not the row of Role. A fix node has the code role and the model row "fix", and a proof node has
	// the model row "proof-retry" from its second try on. Empty means Role.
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
// Callers such as forge chat read their MCP servers from this file.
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

// Start runs one try of a node: it writes the brief and task files of the try, starts the configured
// agent in a terminal, answers the start dialogs, sends the brief path, and writes the spawn record.
// A dialog that stays open closes the terminal and returns an error.
func (s Starter) Start(sp Spec) (Started, error) {
	modelRole := sp.Role
	if sp.ModelRole != "" {
		modelRole = sp.ModelRole
	}
	choice, err := s.modelForRun(sp.Run.Dir, modelRole)
	if err != nil {
		return Started{}, err
	}
	agentName, profile, err := rules.ResolveAgent(s.Home, sp.Run.Dir, modelRole)
	if err != nil {
		return Started{}, err
	}
	dir := sp.Run.SpawnDir(sp.Round)
	base := fmt.Sprintf("%s-t%d", sp.Node, sp.Try)
	prompt, err := s.promptText(sp.Role)
	if err != nil {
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
	briefPath := filepath.Join(dir, base+"-brief.md")
	brief := briefText(prompt, deny, dirs, task)
	if err := writeFile(briefPath, []byte(brief)); err != nil {
		return Started{}, err
	}
	argv := []string{
		"env",
		"FORGE_RUN=" + sp.Run.Dir,
		fmt.Sprintf("FORGE_NODE=%s-t%d", sp.Node, sp.Try),
		"PATH=" + rules.AgentPath(s.LoginPath),
		profile.Command,
	}
	argv = append(argv, profile.WorkerArgs(choice.Model, choice.Effort)...)
	name := hc.TerminalName(sp.Run.ID, sp.Round, sp.Node, sp.Try)
	label := fmt.Sprintf("%s/%d/%s", sp.Run.ID, sp.Round, sp.Node)
	terminal, _, err := s.HC.Run(hc.RunOptions{
		Name:  name,
		Cwd:   sp.Cwd,
		Label: label,
		Argv:  argv,
	})
	if err != nil {
		return Started{}, fmt.Errorf("spawn: hc run failed: %w", err)
	}
	trusted, stuck, screen, err := WaitAndSend(s.HC, terminal, "Read "+briefPath+" and follow it.", s.TrustWait, s.Sleep, s.Now)
	if err != nil {
		return Started{}, errors.Join(err, s.Close(sp.Run, sp.Round, sp.Node, sp.Try, terminal))
	}
	if err := writeRecord(filepath.Join(dir, base+".json"), record{
		Role:     sp.Role,
		Agent:    agentName,
		Name:     name,
		Terminal: terminal,
		Model:    choice.Model,
		Trusted:  trusted,
		Stuck:    stuck,
	}); err != nil {
		return Started{}, errors.Join(err, s.Close(sp.Run, sp.Round, sp.Node, sp.Try, terminal))
	}
	if stuck {
		closeErr := s.Close(sp.Run, sp.Round, sp.Node, sp.Try, terminal)
		return Started{}, errors.Join(fmt.Errorf("spawn: dialog not answered: %s", lastChars(screen, stuckTail)), closeErr)
	}
	return Started{Terminal: terminal, Name: name, Model: choice.Model}, nil
}

// model returns the model and the effort of a role from <home>/models.json. The file holds for every run.
func (s Starter) model(role string) (rules.ModelChoice, error) {
	return rules.ModelFor(s.Home, role)
}

// modelForRun resolves the effective model and effort of a role for a run.
func (s Starter) modelForRun(runDir, role string) (rules.ModelChoice, error) {
	return rules.ResolveModel(s.Home, runDir, role)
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

// briefText builds the brief markdown file for one try: the role prompt, the Forge Rules section
// with active deny rules and extra allowed directories, and the task with its output path.
func briefText(prompt string, deny, dirs []string, task string) string {
	var b strings.Builder
	b.WriteString(strings.TrimSpace(prompt))
	b.WriteString("\n\n---\n\n## Forge Rules\n\n")
	b.WriteString("Do not run or use these disallowed tools, commands, or edits:\n")
	if len(deny) == 0 {
		b.WriteString("- none\n")
	} else {
		for _, rule := range deny {
			fmt.Fprintf(&b, "- %s\n", rule)
		}
	}
	b.WriteString("\nAllowed extra directories outside the working directory:\n")
	if len(dirs) == 0 {
		b.WriteString("- none\n")
	} else {
		for _, dir := range dirs {
			fmt.Fprintf(&b, "- %s\n", dir)
		}
	}
	b.WriteString("\n---\n\n")
	b.WriteString(strings.TrimSpace(task))
	b.WriteByte('\n')
	return b.String()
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

// taskText returns the task that the agent gets: the task, a separator, and the forge lines with the output path.
// When the run has references, the forge lines name their index first.
func taskText(sp Spec) string {
	refLine := ""
	if index, ok := refs.IndexPath(sp.Run.Dir); ok {
		refLine = fmt.Sprintf("\nReferences for this run: %s (read it first; open only the references you need).", index)
	}
	return fmt.Sprintf("%s\n\n---\nforge: run %s, round %d, node %s, try %d.%s\nWrite your full output to %s.",
		sp.Task, sp.Run.ID, sp.Round, sp.Node, sp.Try, refLine, sp.Run.OutPath(sp.Round, sp.Node))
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
	Agent    string `json:"agent"`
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

// Patterns of the start dialogs and ready prompts.
var (
	addedDirRe = regexp.MustCompile(`Adding a new directory:\s*\n\s*([^\n]+?)\s*\n`)
	readyRe    = regexp.MustCompile(`(?m)^\s*(?:❯|>)\s*$`)
	dialogRe   = regexp.MustCompile(`(?i)no, exit|yes, add it|do you trust the files in this folder|yes, i trust this folder|trust this directory|is this a project you created or one you trust|yes, i accept|adding a new directory|allow external claude\.md`)
)

// WaitAndSend waits for terminal to be ready (accepting any generic trust dialogs) and sends prompt
// when prompt is non-empty and no dialog remained stuck.
func WaitAndSend(hcClient hc.Client, terminal, prompt string, trustWait time.Duration, sleep func(time.Duration), now func() time.Time) (trusted bool, stuck bool, screen string, err error) {
	trust := waitTrustReady(hcClient, terminal, nil, trustWait, sleep, now)
	if trust.stuck {
		return trust.trusted, true, trust.screen, nil
	}
	if prompt != "" {
		if err := hcClient.Send(terminal, prompt); err != nil {
			return trust.trusted, false, trust.screen, fmt.Errorf("spawn: send brief: %w", err)
		}
	}
	return trust.trusted, false, trust.screen, nil
}

// DeliverBrief waits for terminal to be ready (accepting trust dialogs) and instructs the agent to read briefPath.
func (s Starter) DeliverBrief(terminal, briefPath string) error {
	_, stuck, screen, err := WaitAndSend(s.HC, terminal, "Read "+briefPath+" and follow it.", s.TrustWait, s.Sleep, s.Now)
	if err != nil {
		return err
	}
	if stuck {
		return fmt.Errorf("spawn: dialog not answered: %s", lastChars(screen, stuckTail))
	}
	return nil
}

// waitReadyAndAcceptTrust runs the generic trust/ready loop on terminal.
func (s Starter) waitReadyAndAcceptTrust(terminal string) trustResult {
	return waitTrustReady(s.HC, terminal, nil, s.TrustWait, s.Sleep, s.Now)
}

// AcceptTrust answers the start dialogs of a terminal started with these folders.
// It says yes to the folders in allowed and leaves any other dialog on the screen. It reports whether the folder was trusted.
func (s Starter) AcceptTrust(terminal string, allowed []string) bool {
	return waitTrustReady(s.HC, terminal, allowed, s.TrustWait, s.Sleep, s.Now).trusted
}

// waitTrustReady answers generic start trust dialogs via hc.Keys and returns when the screen shows
// a ready prompt or hc.Get reports status idle or done, or when trustWait runs out.
func waitTrustReady(hcClient hc.Client, terminal string, allowed []string, trustWait time.Duration, sleep func(time.Duration), now func() time.Time) trustResult {
	if sleep == nil {
		sleep = time.Sleep
	}
	if now == nil {
		now = time.Now
	}
	if trustWait <= 0 {
		trustWait = defaultTrustWait
	}
	var allowedSet map[string]bool
	if allowed != nil {
		allowedSet = make(map[string]bool, len(allowed))
		for _, d := range allowed {
			allowedSet[realPath(d)] = true
		}
	}
	until := now().Add(trustWait)
	trusted := false
	screen := ""
	answer := func(keys ...string) {
		_ = hcClient.Keys(terminal, keys...)
		waitChange(hcClient, terminal, screen, sleep, now)
	}
	for now().Before(until) {
		screen = readScreen(hcClient, terminal)
		low := strings.ToLower(screen)
		if strings.Contains(low, "adding a new directory") {
			if allowedSet != nil {
				m := addedDirRe.FindStringSubmatch(screen)
				if m == nil || !allowedSet[realPath(m[1])] {
					return trustResult{trusted: trusted, stuck: true, screen: screen}
				}
			}
			answer("down", "enter")
			continue
		}
		if strings.Contains(low, "yes, i trust") {
			answer(trustKeys(screen)...)
			trusted = true
			continue
		}
		if strings.Contains(low, "yes, i accept") {
			answer("down", "enter")
			continue
		}
		if strings.Contains(low, "allow external claude.md") {
			answer("enter")
			continue
		}
		if strings.Contains(low, "do you trust the files in this folder") ||
			strings.Contains(low, "trust this directory") ||
			strings.Contains(low, "is this a project you created or one you trust") {
			answer("enter")
			trusted = true
			continue
		}
		if isReadyScreen(screen) || isReadyStatus(hcClient, terminal) {
			return trustResult{trusted: trusted, stuck: false, screen: screen}
		}
		sleep(trustPoll)
	}
	return trustResult{trusted: trusted, stuck: dialogRe.MatchString(screen), screen: screen}
}

// trustKeys returns the keys to accept a workspace trust dialog. It sends down+enter only when "no, exit"
// appears before "yes, i trust"; otherwise "yes, i trust" is already selected and enter accepts it.
func trustKeys(screen string) []string {
	low := strings.ToLower(screen)
	noIdx := strings.Index(low, "no, exit")
	yesIdx := strings.Index(low, "yes, i trust")
	if noIdx >= 0 && yesIdx > noIdx {
		return []string{"down", "enter"}
	}
	return []string{"enter"}
}

// isReadyScreen reports whether the terminal screen shows an interactive prompt or active output marker.
func isReadyScreen(screen string) bool {
	if readyRe.MatchString(screen) {
		return true
	}
	low := strings.ToLower(screen)
	return strings.Contains(low, "esc to interrupt") || strings.Contains(screen, "⏺")
}

// isReadyStatus reports whether hc.Get says the terminal is idle or done.
func isReadyStatus(hcClient hc.Client, terminal string) bool {
	info, err := hcClient.Get(terminal)
	if err != nil || info.ExitCode != nil {
		return false
	}
	return info.Status == "idle" || info.Status == "done"
}

// waitChange waits up to 3 seconds for the screen to differ from before, so one dialog never gets two answers.
func waitChange(hcClient hc.Client, terminal, before string, sleep func(time.Duration), now func() time.Time) {
	until := now().Add(trustStepWait)
	for now().Before(until) {
		if readScreen(hcClient, terminal) != before {
			return
		}
		sleep(changePoll)
	}
}

// readScreen returns the whole screen of a terminal. A failed read gives an empty screen, so the wait goes on.
func readScreen(hcClient hc.Client, terminal string) string {
	screen, err := hcClient.Read(terminal, 0)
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
