package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"forge/internal/rules"
)

// modelsEnv returns an Env whose forge home has a models file: the default is sonnet with the effort medium, plan
// is on opus, and proof has the effort low.
func modelsEnv(t *testing.T) Env {
	t.Helper()
	e, _ := testEnv(t, newRepo(t), nil)
	writeFile(t, filepath.Join(e.Home, "models.json"), `{"default":{"model":"sonnet","effort":"medium"},"roles":{"plan":{"model":"opus"},"proof":{"effort":"low"}}}`)
	return e
}

// TestModelsPrintsEachRoleWithItsModelAndEffort checks forge models: the default row, each agent role with the
// default filled in, and the chat, which has no value until the user gives it one.
func TestModelsPrintsEachRoleWithItsModelAndEffort(t *testing.T) {
	e := modelsEnv(t)
	code, out, errOut := runCmd(e, "models")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	for _, want := range []string{"default: sonnet, effort medium\n", "plan: opus, effort medium\n", "proof: sonnet, effort low\n", "proof-retry: sonnet, effort low\n", "commit: sonnet, effort medium\n", "chat: not set\n"} {
		if !strings.Contains(out, want) {
			t.Fatalf("stdout lacks %q:\n%s", want, out)
		}
	}
	if got := strings.Count(out, "\n"); got != 17 {
		t.Fatalf("stdout has %d lines, want 17: the default, 15 agent roles, and the chat:\n%s", got, out)
	}
}

// TestModelsSetWritesOneRowOfTheModelsFile checks forge models set: it changes the row in the file, the word
// default takes the value of a row away, a bad value changes nothing, and an agent is refused.
func TestModelsSetWritesOneRowOfTheModelsFile(t *testing.T) {
	e := modelsEnv(t)
	code, out, errOut := runCmd(e, "models", "set", "review", "--model", "fable", "--effort", "high")
	if code != 0 || out != "review: fable, effort high\n" {
		t.Fatalf("models set: exit %d, %q, %q", code, out, errOut)
	}
	if got, err := rules.ModelFor(e.Home, "review"); err != nil || got != (rules.ModelChoice{Model: "fable", Effort: "high"}) {
		t.Fatalf("review in the file = %+v, %v", got, err)
	}
	code, out, _ = runCmd(e, "models", "set", "review", "--model", "default", "--effort", "default")
	if code != 0 || out != "review: the default of the file\n" {
		t.Fatalf("models set to default: exit %d, %q", code, out)
	}
	code, out, _ = runCmd(e, "models", "set", "default", "--effort", "default")
	if code != 0 || out != "default: sonnet\n" {
		t.Fatalf("models set of the default row: exit %d, %q", code, out)
	}

	before, _ := os.ReadFile(filepath.Join(e.Home, "models.json"))
	for _, c := range []struct {
		want string
		code int
		args []string
	}{
		{`the effort "huge" of plan`, 1, []string{"plan", "--effort", "huge"}},
		{`"plann" is no role`, 1, []string{"plann", "--model", "opus"}},
		{"forge models set [--run <dir>] <role | default>", 2, []string{"plan"}},
		{"forge models set [--run <dir>] <role | default>", 2, []string{"--model", "opus"}},
	} {
		code, _, errOut := runCmd(e, append([]string{"models", "set"}, c.args...)...)
		if code != c.code || !strings.Contains(errOut, c.want) {
			t.Fatalf("models set %v: exit %d, stderr %q, want exit %d with %q", c.args, code, errOut, c.code, c.want)
		}
	}
	e.Getenv = func(k string) string { return map[string]string{"FORGE_NODE": "code-t1"}[k] }
	if code, _, errOut := runCmd(e, "models", "set", "plan", "--model", "haiku"); code != 1 || !strings.Contains(errOut, "this command is for the user, not for an agent") {
		t.Fatalf("models set by an agent: exit %d, stderr %q, want a refusal", code, errOut)
	}
	if code, _, errOut := runCmd(e, "models"); code != 0 {
		t.Fatalf("models by an agent: exit %d, %q, want the list: it changes nothing", code, errOut)
	}
	if after, _ := os.ReadFile(filepath.Join(e.Home, "models.json")); string(after) != string(before) {
		t.Fatalf("a refused models set changed the file:\n%s", after)
	}
}

// TestSettingsGivesTheModelsFileToTheDialogs checks the JSON that the start dialog and the models dialog read: the
// model and the effort of each agent role, the file as it is written, the rows in order, the effort levels, and the
// path of the models file in the forge home.
func TestSettingsGivesTheModelsFileToTheDialogs(t *testing.T) {
	e := modelsEnv(t)
	code, out, errOut := runCmd(e, "settings", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	var v settingsView
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Fatalf("settings is not JSON: %v\n%s", err, out)
	}
	if got := v.Models["plan"]; got != (roleSetting{Agent: "claude", Model: "opus", Effort: "medium"}) {
		t.Fatalf("models.plan = %+v, want claude opus with the effort of the default", got)
	}
	if len(v.Agents) < 2 || v.Files.Agents != filepath.Join(e.Home, "agents.json") || len(v.AgentModels["agy"]) == 0 {
		t.Fatalf("agents settings = %v, %q, %v", v.Agents, v.Files.Agents, v.AgentModels)
	}
	if got := v.ModelsFile.Roles["plan"]; got != (rules.ModelChoice{Model: "opus"}) || v.ModelsFile.Default.Effort != "medium" {
		t.Fatalf("modelsFile = %+v, want the file as it is written", v.ModelsFile)
	}
	if len(v.ModelRoles) != 16 || v.ModelRoles[15] != "chat" || strings.Join(v.Efforts, ",") != "low,medium,high,xhigh,max" {
		t.Fatalf("modelRoles = %v, efforts = %v, want the 15 agent roles and the chat, and the 5 levels", v.ModelRoles, v.Efforts)
	}
	if v.Files.Models != filepath.Join(e.Home, "models.json") {
		t.Fatalf("files.models = %q, want the models file of the forge home", v.Files.Models)
	}
	// A file with a fault stops the command with the fault, so the dialog can show it.
	writeFile(t, filepath.Join(e.Home, "models.json"), `{"default":{}}`)
	if code, _, errOut := runCmd(e, "settings", "--json"); code != 1 || !strings.Contains(errOut, "default has no model") {
		t.Fatalf("settings with a bad file: exit %d, stderr %q", code, errOut)
	}
}

// TestTheCoordinatorOfForgeAskTakesItsModelAndEffortFromTheModelsFile checks the coordinator that forge ask starts.
func TestTheCoordinatorOfForgeAskTakesItsModelAndEffortFromTheModelsFile(t *testing.T) {
	e := modelsEnv(t)
	if code, _, errOut := runCmd(e, "models", "set", "coordinator", "--model", "haiku", "--effort", "low"); code != 0 {
		t.Fatalf("models set exit %d: %s", code, errOut)
	}
	if c := newCoordinator(e.Home); c.Model != "haiku" || c.Effort != "low" {
		t.Fatalf("coordinator = %+v, want the model haiku and the effort low", c)
	}
}

// TestModelsSetAgentAndSettingsJSON checks setting and clearing a role's agent via forge models set --agent.
func TestModelsSetAgentAndSettingsJSON(t *testing.T) {
	e := modelsEnv(t)
	code, out, errOut := runCmd(e, "models", "set", "code", "--agent", "agy", "--model", "gemini-4-neon-medium")
	if code != 0 || !strings.Contains(out, "agy") || !strings.Contains(out, "gemini-4-neon-medium") {
		t.Fatalf("models set --agent: exit %d, %q, %q", code, out, errOut)
	}
	if name, _, err := rules.AgentFor(e.Home, "code"); err != nil || name != "agy" {
		t.Fatalf("AgentFor(code) = %q, %v, want agy", name, err)
	}
	code, _, errOut = runCmd(e, "models", "set", "code", "--agent", "default")
	if code != 0 {
		t.Fatalf("models set --agent default: exit %d, %q", code, errOut)
	}
	if name, _, err := rules.AgentFor(e.Home, "code"); err != nil || name != "claude" {
		t.Fatalf("AgentFor(code) after reset = %q, %v, want claude", name, err)
	}
}

// TestModelsSetInvalidEffortLeavesAgentsUntouched verifies that a bad --effort leaves agents.json untouched when --agent is also given.
func TestModelsSetInvalidEffortLeavesAgentsUntouched(t *testing.T) {
	e := modelsEnv(t)
	code, _, errOut := runCmd(e, "models", "set", "plan", "--agent", "agy", "--effort", "huge")
	if code != 1 || !strings.Contains(errOut, `the effort "huge" of plan`) {
		t.Fatalf("models set with bad effort: exit %d, stderr %q, want exit 1", code, errOut)
	}
	if _, err := os.Stat(rules.AgentsPath(e.Home)); !os.IsNotExist(err) {
		t.Fatalf("agents.json was created on failed models set: stat err = %v", err)
	}

	// Also verify when agents.json already exists on disk.
	if code, _, errOut := runCmd(e, "models", "set", "code", "--agent", "agy"); code != 0 {
		t.Fatalf("create agents.json: exit %d, %s", code, errOut)
	}
	beforeAgents, err := os.ReadFile(rules.AgentsPath(e.Home))
	if err != nil {
		t.Fatalf("read agents.json: %v", err)
	}
	beforeModels, err := os.ReadFile(rules.ModelsPath(e.Home))
	if err != nil {
		t.Fatalf("read models.json: %v", err)
	}
	code, _, errOut = runCmd(e, "models", "set", "plan", "--agent", "agy", "--effort", "huge")
	if code != 1 || !strings.Contains(errOut, `the effort "huge" of plan`) {
		t.Fatalf("models set with bad effort (existing agents.json): exit %d, stderr %q, want exit 1", code, errOut)
	}
	if afterAgents, _ := os.ReadFile(rules.AgentsPath(e.Home)); string(afterAgents) != string(beforeAgents) {
		t.Fatalf("failed models set changed agents.json:\n%s", afterAgents)
	}
	if afterModels, _ := os.ReadFile(rules.ModelsPath(e.Home)); string(afterModels) != string(beforeModels) {
		t.Fatalf("failed models set changed models.json:\n%s", afterModels)
	}
}

// TestModelsRunListAndSet checks forge models --run and forge models set --run: per-run overrides layer over
// global models.json and agents.json, global files remain untouched, bad inputs don't half-write, and agents are refused.
func TestModelsRunListAndSet(t *testing.T) {
	e := modelsEnv(t)
	runDir := startNoDrive(t, e, "# Per-run models test\n")

	globalModelsBefore, err := os.ReadFile(rules.ModelsPath(e.Home))
	if err != nil {
		t.Fatalf("read global models.json: %v", err)
	}

	// Set per-run overrides on code (model + agent) and default (effort).
	code, out, errOut := runCmd(e, "models", "set", "--run", runDir, "code", "--agent", "agy", "--model", "gemini-4-neon-medium", "--effort", "high")
	if code != 0 || out != "code: agy, gemini-4-neon-medium, effort high\n" {
		t.Fatalf("models set --run code: exit %d, %q, %q", code, out, errOut)
	}
	code, out, errOut = runCmd(e, "models", "set", "--run", runDir, "default", "--effort", "low")
	if code != 0 || out != "default: effort low\n" {
		t.Fatalf("models set --run default: exit %d, %q, %q", code, out, errOut)
	}

	// Global files must remain untouched.
	if after, _ := os.ReadFile(rules.ModelsPath(e.Home)); string(after) != string(globalModelsBefore) {
		t.Fatalf("models set --run changed global models.json:\n%s", after)
	}
	if _, err := os.Stat(rules.AgentsPath(e.Home)); !os.IsNotExist(err) {
		t.Fatalf("models set --run created global agents.json: stat err = %v", err)
	}

	// Check forge models --run resolves layered values: fix inherits code's override, plan keeps global opus with run default effort low.
	code, out, errOut = runCmd(e, "models", "--run", runDir)
	if code != 0 {
		t.Fatalf("models --run: exit %d: %s", code, errOut)
	}
	for _, want := range []string{
		"default: claude, sonnet, effort low\n",
		"plan: claude, opus, effort low\n",
		"code: agy, gemini-4-neon-medium, effort high\n",
		"fix: agy, gemini-4-neon-medium, effort high\n",
		"chat: not set\n",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("models --run stdout lacks %q:\n%s", want, out)
		}
	}

	// Clearing a single field with "global" keeps other fields; clearing all removes the role override.
	code, out, errOut = runCmd(e, "models", "set", "--run", runDir, "code", "--agent", "global", "--model", "global", "--effort", "global")
	if code != 0 || out != "code: the global default\n" {
		t.Fatalf("models set --run global reset: exit %d, %q, %q", code, out, errOut)
	}

	// Bad effort with valid --agent must not half-write overrides.json.
	beforeOv, _ := os.ReadFile(rules.OverridesPath(runDir))
	code, _, errOut = runCmd(e, "models", "set", "--run", runDir, "plan", "--agent", "agy", "--effort", "huge")
	if code != 1 || !strings.Contains(errOut, `the effort "huge" of plan`) {
		t.Fatalf("models set --run bad effort: exit %d, stderr %q", code, errOut)
	}
	if afterOv, _ := os.ReadFile(rules.OverridesPath(runDir)); string(afterOv) != string(beforeOv) {
		t.Fatalf("failed models set --run changed overrides.json:\n%s", afterOv)
	}

	// Agent refusal (FORGE_NODE != "" && != "drive").
	agentEnv := e
	agentEnv.Getenv = func(k string) string { return map[string]string{"FORGE_NODE": "code-t1"}[k] }
	if code, _, errOut := runCmd(agentEnv, "models", "set", "--run", runDir, "plan", "--model", "haiku"); code != 1 || !strings.Contains(errOut, "this command is for the user, not for an agent") {
		t.Fatalf("models set --run by agent: exit %d, stderr %q", code, errOut)
	}
	// Read-only models --run is allowed for agents.
	if code, _, errOut := runCmd(agentEnv, "models", "--run", runDir); code != 0 {
		t.Fatalf("models --run by agent: exit %d, %q", code, errOut)
	}

	// Old run refusal.
	oldDir := filepath.Join(t.TempDir(), "old-run")
	writeFile(t, filepath.Join(oldDir, "run.json"), `{"ticket":"old","branch":"old","main":"`+e.Cwd+`"}`)
	if err := os.MkdirAll(filepath.Join(oldDir, "cycles"), 0o755); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := runCmd(e, "models", "--run", oldDir); code != 1 || !strings.Contains(errOut, "old run") {
		t.Fatalf("models --run on old run: exit %d, stderr %q", code, errOut)
	}
	if code, _, errOut := runCmd(e, "models", "set", "--run", oldDir, "plan", "--model", "haiku"); code != 1 || !strings.Contains(errOut, "old run") {
		t.Fatalf("models set --run on old run: exit %d, stderr %q", code, errOut)
	}
	if code, _, errOut := runCmd(e, "models", "reset", "--run", oldDir); code != 1 || !strings.Contains(errOut, "old run") {
		t.Fatalf("models reset --run on old run: exit %d, stderr %q", code, errOut)
	}
	if code, _, errOut := runCmd(e, "settings", "--run", oldDir, "--json"); code != 1 || !strings.Contains(errOut, "old run") {
		t.Fatalf("settings --run on old run: exit %d, stderr %q", code, errOut)
	}
}

// TestModelsResetRun checks forge models reset --run for a single role, default, and all overrides, plus agent and old-run refusals.
func TestModelsResetRun(t *testing.T) {
	e := modelsEnv(t)
	runDir := startNoDrive(t, e, "# Per-run reset test\n")

	if code, _, errOut := runCmd(e, "models", "set", "--run", runDir, "default", "--model", "haiku"); code != 0 {
		t.Fatalf("set default: exit %d: %s", code, errOut)
	}
	if code, _, errOut := runCmd(e, "models", "set", "--run", runDir, "plan", "--agent", "agy", "--effort", "high"); code != 0 {
		t.Fatalf("set plan: exit %d: %s", code, errOut)
	}
	if code, _, errOut := runCmd(e, "models", "set", "--run", runDir, "review", "--model", "fable"); code != 0 {
		t.Fatalf("set review: exit %d: %s", code, errOut)
	}

	// Missing --run is a usage error.
	if code, _, errOut := runCmd(e, "models", "reset"); code != 2 || !strings.Contains(errOut, "forge models reset --run <dir>") {
		t.Fatalf("models reset without --run: exit %d, stderr %q", code, errOut)
	}

	// Agent refusal.
	agentEnv := e
	agentEnv.Getenv = func(k string) string { return map[string]string{"FORGE_NODE": "code-t1"}[k] }
	if code, _, errOut := runCmd(agentEnv, "models", "reset", "--run", runDir); code != 1 || !strings.Contains(errOut, "this command is for the user, not for an agent") {
		t.Fatalf("models reset by agent: exit %d, stderr %q", code, errOut)
	}

	// Single role reset keeps other overrides intact.
	code, out, errOut := runCmd(e, "models", "reset", "--run", runDir, "plan")
	if code != 0 || out != "reset: plan\n" {
		t.Fatalf("models reset plan: exit %d, %q, %q", code, out, errOut)
	}
	ov, err := rules.ReadOverrides(runDir)
	if err != nil {
		t.Fatalf("ReadOverrides: %v", err)
	}
	if ov.Agents != nil && ov.Agents.Roles["plan"] != "" {
		t.Fatalf("plan agent override still present: %+v", ov)
	}
	if ov.Models == nil || ov.Models.Default.Model != "haiku" || ov.Models.Roles["review"].Model != "fable" {
		t.Fatalf("other overrides should remain after resetting plan: %+v", ov)
	}

	// Reset all removes overrides.json.
	code, out, errOut = runCmd(e, "models", "reset", "--run", runDir)
	if code != 0 || out != "reset: all\n" {
		t.Fatalf("models reset all: exit %d, %q, %q", code, out, errOut)
	}
	if _, err := os.Stat(rules.OverridesPath(runDir)); !os.IsNotExist(err) {
		t.Fatalf("overrides.json still exists after reset all: %v", err)
	}
}

// TestSettingsRunJSON checks forge settings --run --json returns sparse runOverrides, files.overrides,
// resolved layered models, project config from run.Main, and leaves global files unchanged.
func TestSettingsRunJSON(t *testing.T) {
	e := modelsEnv(t)
	writeFile(t, filepath.Join(e.Cwd, ".forge", "config.json"), `{"explore":"skip","test":"go test ./..."}`)
	runDir := startNoDrive(t, e, "# Settings run json test\n")

	if code, _, errOut := runCmd(e, "models", "set", "--run", runDir, "code", "--agent", "agy", "--model", "gemini-4-neon-high", "--effort", "xhigh"); code != 0 {
		t.Fatalf("set code: exit %d: %s", code, errOut)
	}

	// Run from a different Cwd to verify --main defaults to run.Main when --main is omitted.
	other := e
	other.Cwd = t.TempDir()
	code, out, errOut := runCmd(other, "settings", "--run", runDir, "--json")
	if code != 0 {
		t.Fatalf("settings --run --json: exit %d: %s", code, errOut)
	}
	var v settingsView
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Fatalf("settings --run --json parse: %v\n%s", err, out)
	}
	if v.Explore != "skip" || v.Test != "go test ./..." {
		t.Fatalf("project config from run.Main = explore:%q test:%q", v.Explore, v.Test)
	}
	if v.Files.Overrides != rules.OverridesPath(runDir) {
		t.Fatalf("files.overrides = %q, want %q", v.Files.Overrides, rules.OverridesPath(runDir))
	}
	if v.RunOverrides == nil || v.RunOverrides.Agents == nil || v.RunOverrides.Agents.Roles["code"] != "agy" {
		t.Fatalf("runOverrides.agents = %+v, want code=agy", v.RunOverrides)
	}
	if v.RunOverrides.Models == nil || v.RunOverrides.Models.Roles["code"] != (rules.ModelChoice{Model: "gemini-4-neon-high", Effort: "xhigh"}) {
		t.Fatalf("runOverrides.models = %+v", v.RunOverrides.Models)
	}
	if got := v.Models["code"]; got != (roleSetting{Agent: "agy", Model: "gemini-4-neon-high", Effort: "xhigh"}) {
		t.Fatalf("resolved models.code = %+v", got)
	}
	if got := v.Models["fix"]; got != (roleSetting{Agent: "agy", Model: "gemini-4-neon-high", Effort: "xhigh"}) {
		t.Fatalf("resolved models.fix = %+v, want inherited from code override", got)
	}
	if got := v.Models["plan"]; got != (roleSetting{Agent: "claude", Model: "opus", Effort: "medium"}) {
		t.Fatalf("resolved models.plan = %+v, want global opus/medium", got)
	}
	if _, hasChat := v.Models[rules.ChatRole]; hasChat {
		t.Fatalf("resolved models unexpectedly contains chat: %+v", v.Models[rules.ChatRole])
	}
	if v.ModelsFile.Roles["code"] != (rules.ModelChoice{}) {
		t.Fatalf("global modelsFile should remain untouched: %+v", v.ModelsFile)
	}
}
