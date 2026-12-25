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
	for _, want := range []string{"default: sonnet, effort medium\n", "plan: opus, effort medium\n", "proof: sonnet, effort low\n", "commit: sonnet, effort medium\n", "chat: not set\n"} {
		if !strings.Contains(out, want) {
			t.Fatalf("stdout lacks %q:\n%s", want, out)
		}
	}
	if got := strings.Count(out, "\n"); got != 15 {
		t.Fatalf("stdout has %d lines, want 15: the default, 13 agent roles, and the chat:\n%s", got, out)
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
		{"forge models set <role | default>", 2, []string{"plan"}},
		{"forge models set <role | default>", 2, []string{"--model", "opus"}},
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
	if len(v.ModelRoles) != 14 || v.ModelRoles[13] != "chat" || strings.Join(v.Efforts, ",") != "low,medium,high,xhigh,max" {
		t.Fatalf("modelRoles = %v, efforts = %v, want the 13 agent roles and the chat, and the 5 levels", v.ModelRoles, v.Efforts)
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
