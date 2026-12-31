package rules

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func agentsHome(t *testing.T, text string) string {
	t.Helper()
	home := t.TempDir()
	writeFile(t, filepath.Join(home, AgentsFileName), text)
	return home
}

func TestReadAgentsMissingReturnsDefault(t *testing.T) {
	t.Parallel()
	got, err := ReadAgents(t.TempDir())
	if err != nil {
		t.Fatalf("ReadAgents(empty): %v", err)
	}
	want := DefaultAgents()
	if got.Default != want.Default || len(got.Agents) != len(want.Agents) {
		t.Fatalf("ReadAgents(empty) = %+v, want %+v", got, want)
	}
	if !slices.Equal(got.AgentNames(), []string{"agy", "claude"}) {
		t.Errorf("AgentNames() = %v, want [agy claude]", got.AgentNames())
	}
	models := got.AgentModels()
	if !slices.Equal(models["claude"], []string{"fable", "opus", "sonnet", "haiku"}) {
		t.Errorf("claude models = %v", models["claude"])
	}
	models["claude"][0] = "mutated"
	if got.Agents["claude"].Models[0] != "fable" {
		t.Errorf("AgentModels did not clone slice: %v", got.Agents["claude"].Models)
	}
}

func TestReadAgentsValidationErrors(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ text, want string }{
		"invalid json":       {`{bad`, "is not valid"},
		"unknown field":      {`{"agents":{"claude":{"command":"claude"}},"default":"claude","extra":1}`, "is not valid"},
		"missing default":    {`{"agents":{"claude":{"command":"claude"}}}`, "default has no agent"},
		"unknown default":    {`{"agents":{"claude":{"command":"claude"}},"default":"agy"}`, `default agent "agy" is not in agents`},
		"empty command":      {`{"agents":{"claude":{"command":""}},"default":"claude"}`, `agent "claude" has no command`},
		"unknown role":       {`{"agents":{"claude":{"command":"claude"}},"default":"claude","roles":{"plann":"claude"}}`, `"plann" is no role`},
		"unknown role agent": {`{"agents":{"claude":{"command":"claude"}},"default":"claude","roles":{"plan":"agy"}}`, `the agent "agy" of plan is not in agents`},
	} {
		if _, err := ReadAgents(agentsHome(t, c.text)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: ReadAgents error = %v, want %q", name, err, c.want)
		}
	}
}

func TestAgentsFileForResolution(t *testing.T) {
	t.Parallel()
	f := DefaultAgents()
	f.Roles = map[string]string{
		"code": "agy",
		"plan": "agy",
	}

	if name, p := f.For("plan"); name != "agy" || p.Command != "agy" {
		t.Errorf("For(plan) = (%q, %+v), want agy", name, p)
	}
	if name, p := f.For("explore"); name != "claude" || p.Command != "claude" {
		t.Errorf("For(explore) = (%q, %+v), want claude (default)", name, p)
	}
	if name, p := f.For(ChatRole); name != "claude" || p.Command != "claude" {
		t.Errorf("For(chat) = (%q, %+v), want claude (default)", name, p)
	}
	if name, p := f.For(FixRole); name != "agy" || p.Command != "agy" {
		t.Errorf("For(fix) with code=agy = (%q, %+v), want agy", name, p)
	}

	f.Roles["fix"] = "claude"
	if name, p := f.For(FixRole); name != "claude" || p.Command != "claude" {
		t.Errorf("For(fix) with explicit fix=claude = (%q, %+v), want claude", name, p)
	}

	f.Roles["proof"] = "agy"
	if name, _ := f.For(ProofRetryRole); name != "agy" {
		t.Errorf("For(proof-retry) with proof=agy = %q, want agy", name)
	}
	f.Roles["proof-retry"] = "claude"
	if name, _ := f.For(ProofRetryRole); name != "claude" {
		t.Errorf("For(proof-retry) with its own row = %q, want claude", name)
	}

	home := t.TempDir()
	if name, p, err := AgentFor(home, ChatRole); err != nil || name != "claude" || p.Command != "claude" {
		t.Errorf("AgentFor(missing, chat) = (%q, %+v, %v), want claude", name, p, err)
	}
}

func TestAgentProfileChatAndCoordArgs(t *testing.T) {
	t.Parallel()
	defaults := DefaultAgents()

	claude := defaults.Agents["claude"]
	wantClaudeWorker := []string{"--setting-sources", "user", "--permission-mode", "bypassPermissions", "--model", "opus", "--effort", "high"}
	if got := claude.WorkerArgs("opus", "high"); !slices.Equal(got, wantClaudeWorker) {
		t.Errorf("claude.WorkerArgs = %v, want %v", got, wantClaudeWorker)
	}
	wantClaudeChat := []string{"--setting-sources", "user", "--model", "opus"}
	if got := claude.ChatArgsFor("opus", ""); !slices.Equal(got, wantClaudeChat) {
		t.Errorf("claude.ChatArgsFor = %v, want %v", got, wantClaudeChat)
	}

	agy := defaults.Agents["agy"]
	wantAgyWorker := []string{"--dangerously-skip-permissions", "--model", "gemini-4-neon-high"}
	if got := agy.WorkerArgs("gemini-4-neon-high", ""); !slices.Equal(got, wantAgyWorker) {
		t.Errorf("agy.WorkerArgs = %v, want %v", got, wantAgyWorker)
	}
	wantAgyChat := []string{"--model", "gemini-4-neon-medium"}
	if got := agy.ChatArgsFor("gemini-4-neon-medium", ""); !slices.Equal(got, wantAgyChat) {
		t.Errorf("agy.ChatArgsFor = %v, want %v (must omit --dangerously-skip-permissions)", got, wantAgyChat)
	}
	if got := agy.ChatArgsFor("", ""); len(got) != 0 {
		t.Errorf("agy.ChatArgsFor(\"\", \"\") = %v, want empty", got)
	}

	// ChatArgs nil inherits Args.
	nilChat := AgentProfile{
		Command:   "custom",
		Args:      []string{"--base"},
		ModelFlag: "--model",
	}
	if got := nilChat.ChatArgsFor("m1", ""); !slices.Equal(got, []string{"--base", "--model", "m1"}) {
		t.Errorf("nilChat.ChatArgsFor = %v, want [--base --model m1]", got)
	}

	// CoordArgs nil inherits Args; non-nil overrides Args.
	if got := claude.CoordArgsFor("sonnet", "medium"); !slices.Equal(got, []string{"--setting-sources", "user", "--permission-mode", "bypassPermissions", "--model", "sonnet", "--effort", "medium"}) {
		t.Errorf("claude.CoordArgsFor (nil) = %v", got)
	}
	override := []string{"--coord-only"}
	coordProfile := AgentProfile{
		Command:    "custom",
		Args:       []string{"--worker-only"},
		CoordArgs:  &override,
		ModelFlag:  "-m",
		EffortFlag: "-e",
	}
	if got := coordProfile.CoordArgsFor("m1", "low"); !slices.Equal(got, []string{"--coord-only", "-m", "m1", "-e", "low"}) {
		t.Errorf("coordProfile.CoordArgsFor = %v, want [--coord-only -m m1 -e low]", got)
	}
	emptyOverride := []string{}
	coordProfile.CoordArgs = &emptyOverride
	if got := coordProfile.CoordArgsFor("", ""); len(got) != 0 {
		t.Errorf("coordProfile.CoordArgsFor with empty override = %v, want empty", got)
	}
}

func TestSetAgent(t *testing.T) {
	t.Parallel()
	home := t.TempDir()

	// Starts from DefaultAgents when agents.json is missing.
	file, err := SetAgent(home, DefaultRole, "agy")
	if err != nil {
		t.Fatalf("SetAgent(default, agy): %v", err)
	}
	if file.Default != "agy" {
		t.Fatalf("file.Default = %q, want agy", file.Default)
	}
	again, err := ReadAgents(home)
	if err != nil || again.Default != "agy" {
		t.Fatalf("ReadAgents after SetAgent(default, agy) = (%+v, %v)", again, err)
	}

	// Set role override.
	file, err = SetAgent(home, "code", "claude")
	if err != nil {
		t.Fatalf("SetAgent(code, claude): %v", err)
	}
	if file.Roles["code"] != "claude" {
		t.Fatalf("file.Roles[code] = %q, want claude", file.Roles["code"])
	}

	// Clear role override with "default".
	file, err = SetAgent(home, "code", DefaultRole)
	if err != nil {
		t.Fatalf("SetAgent(code, default): %v", err)
	}
	if _, ok := file.Roles["code"]; ok {
		t.Fatalf("file.Roles[code] still present after clearing: %+v", file.Roles)
	}

	before, _ := os.ReadFile(AgentsPath(home))
	for name, c := range map[string]struct{ role, agent, want string }{
		"clear default row": {"default", "default", "the default row must name an agent"},
		"unknown role":      {"plann", "claude", `"plann" is no role`},
		"unknown agent":     {"plan", "codex", `"codex" is not an agent`},
	} {
		if _, err := SetAgent(home, c.role, c.agent); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: SetAgent error = %v, want %q", name, err, c.want)
		}
	}
	if after, _ := os.ReadFile(AgentsPath(home)); string(after) != string(before) {
		t.Errorf("refused SetAgent changed the file:\n%s", after)
	}
}

func TestActiveCommands(t *testing.T) {
	t.Parallel()
	// Missing file -> only default ("claude").
	cmds, err := ActiveCommands(t.TempDir())
	if err != nil {
		t.Fatalf("ActiveCommands(empty): %v", err)
	}
	if !slices.Equal(cmds, []string{"claude"}) {
		t.Errorf("ActiveCommands(empty) = %v, want [claude]", cmds)
	}

	// Deduplicated and sorted across default + roles.
	home := agentsHome(t, `{
  "agents": {
    "claude": {"command": "claude"},
    "claude-alt": {"command": "claude"},
    "agy": {"command": "agy"},
    "unused": {"command": "unused-cli"}
  },
  "default": "claude",
  "roles": {
    "code": "agy",
    "review": "claude-alt",
    "plan": "agy"
  }
}`)
	cmds, err = ActiveCommands(home)
	if err != nil {
		t.Fatalf("ActiveCommands: %v", err)
	}
	if !slices.Equal(cmds, []string{"agy", "claude"}) {
		t.Errorf("ActiveCommands = %v, want [agy claude]", cmds)
	}
}
