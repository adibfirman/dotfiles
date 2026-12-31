package rules

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOverridesPathAndIsEmpty(t *testing.T) {
	t.Parallel()
	if got := OverridesPath(""); got != "" {
		t.Errorf("OverridesPath(\"\") = %q, want empty", got)
	}
	if got := OverridesPath("/tmp/run"); got != filepath.Join("/tmp/run", OverridesFileName) {
		t.Errorf("OverridesPath(/tmp/run) = %q", got)
	}

	emptyCases := []RunOverrides{
		{},
		{Models: &RunModelOverrides{}},
		{Models: &RunModelOverrides{Roles: map[string]ModelChoice{"plan": {}}}},
		{Agents: &RunAgentOverrides{}},
		{Agents: &RunAgentOverrides{Roles: map[string]string{"plan": ""}}},
	}
	for i, ov := range emptyCases {
		if !ov.IsEmpty() {
			t.Errorf("emptyCases[%d].IsEmpty() = false, want true: %+v", i, ov)
		}
	}

	nonEmptyCases := []RunOverrides{
		{Models: &RunModelOverrides{Default: ModelChoice{Model: "opus"}}},
		{Models: &RunModelOverrides{Roles: map[string]ModelChoice{"plan": {Effort: "high"}}}},
		{Agents: &RunAgentOverrides{Default: "agy"}},
		{Agents: &RunAgentOverrides{Roles: map[string]string{"code": "claude"}}},
	}
	for i, ov := range nonEmptyCases {
		if ov.IsEmpty() {
			t.Errorf("nonEmptyCases[%d].IsEmpty() = true, want false: %+v", i, ov)
		}
	}
}

func TestResolveMissingOverridesFallsBackToGlobal(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	writeFile(t, filepath.Join(home, ModelsFileName), `{
  "default": {"model": "sonnet", "effort": "medium"},
  "roles": {"plan": {"model": "opus"}, "chat": {"model": "fable"}}
}`)
	writeFile(t, filepath.Join(home, AgentsFileName), `{
  "agents": {
    "claude": {"command": "claude", "models": ["sonnet", "opus"]},
    "agy": {"command": "agy", "models": ["gemini-4-neon-high"]}
  },
  "default": "claude",
  "roles": {"code": "agy"}
}`)
	runDir := t.TempDir()

	// Empty runDir and missing overrides.json both return empty RunOverrides.
	if ov, err := ReadOverrides(""); err != nil || !ov.IsEmpty() {
		t.Fatalf("ReadOverrides(\"\") = (%+v, %v), want empty nil", ov, err)
	}
	if ov, err := ReadOverrides(runDir); err != nil || !ov.IsEmpty() {
		t.Fatalf("ReadOverrides(missing) = (%+v, %v), want empty nil", ov, err)
	}

	if got, err := ResolveModel(home, runDir, "plan"); err != nil || got != (ModelChoice{Model: "opus", Effort: "medium"}) {
		t.Errorf("ResolveModel(plan) = (%+v, %v), want opus/medium", got, err)
	}
	if got, err := ResolveModel(home, runDir, ChatRole); err != nil || got != (ModelChoice{Model: "fable"}) {
		t.Errorf("ResolveModel(chat) = (%+v, %v), want fable", got, err)
	}

	all, err := ResolveModels(home, runDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != len(agentRoles()) {
		t.Errorf("len(ResolveModels) = %d, want %d", len(all), len(agentRoles()))
	}
	if _, hasChat := all[ChatRole]; hasChat {
		t.Errorf("ResolveModels should not include chat")
	}
	if all["code"] != (ModelChoice{Model: "sonnet", Effort: "medium"}) {
		t.Errorf("ResolveModels[code] = %+v, want sonnet/medium", all["code"])
	}

	if name, p, err := ResolveAgent(home, runDir, "code"); err != nil || name != "agy" || p.Command != "agy" {
		t.Errorf("ResolveAgent(code) = (%q, %+v, %v), want agy", name, p, err)
	}
	if name, p, err := ResolveAgent(home, runDir, "plan"); err != nil || name != "claude" || p.Command != "claude" {
		t.Errorf("ResolveAgent(plan) = (%q, %+v, %v), want claude", name, p, err)
	}
}

func TestResolveSparseModelMergingAndFixAndChat(t *testing.T) {
	t.Parallel()
	home := modelsHome(t, `{
  "default": {"model": "haiku", "effort": "low"},
  "roles": {
    "plan": {"model": "sonnet", "effort": "medium"},
    "code": {"model": "sonnet", "effort": "high"},
    "fix": {"effort": "max"}
  }
}`)
	runDir := t.TempDir()
	writeFile(t, OverridesPath(runDir), `{
  "models": {
    "default": {"model": "opus"},
    "roles": {
      "plan": {"effort": "high"},
      "proof": {"effort": "medium"},
      "code": {"model": "fable"},
      "fix": {"effort": "low"}
    }
  }
}`)

	// Sparse role override merges field-by-field:
	// plan has run role effort=high, no run role model, no run default effort, run default model=opus -> opus/high.
	if got, err := ResolveModel(home, runDir, "plan"); err != nil || got != (ModelChoice{Model: "opus", Effort: "high"}) {
		t.Errorf("ResolveModel(plan) = (%+v, %v), want opus/high", got, err)
	}
	// proof has run role effort=medium, run default model=opus -> opus/medium.
	if got, err := ResolveModel(home, runDir, "proof"); err != nil || got != (ModelChoice{Model: "opus", Effort: "medium"}) {
		t.Errorf("ResolveModel(proof) = (%+v, %v), want opus/medium", got, err)
	}
	// review has no run role, gets run default model=opus and global default effort=low.
	if got, err := ResolveModel(home, runDir, "review"); err != nil || got != (ModelChoice{Model: "opus", Effort: "low"}) {
		t.Errorf("ResolveModel(review) = (%+v, %v), want opus/low", got, err)
	}
	// fix takes run fix effort=low, then run code model=fable (before run default opus and global).
	if got, err := ResolveModel(home, runDir, FixRole); err != nil || got != (ModelChoice{Model: "fable", Effort: "low"}) {
		t.Errorf("ResolveModel(fix) = (%+v, %v), want fable/low", got, err)
	}
	// chat never inherits run default or global default.
	if got, err := ResolveModel(home, runDir, ChatRole); err != nil || got != (ModelChoice{}) {
		t.Errorf("ResolveModel(chat) = (%+v, %v), want empty choice", got, err)
	}

	// chat with run override only sets what is specified and falls back only to global chat.
	homeChat := modelsHome(t, `{"default":{"model":"sonnet","effort":"medium"},"roles":{"chat":{"model":"fable","effort":"low"}}}`)
	runChat := t.TempDir()
	writeFile(t, OverridesPath(runChat), `{"models":{"default":{"model":"opus","effort":"max"},"roles":{"chat":{"effort":"high"}}}}`)
	if got, err := ResolveModel(homeChat, runChat, ChatRole); err != nil || got != (ModelChoice{Model: "fable", Effort: "high"}) {
		t.Errorf("ResolveModel(chat with sparse override) = (%+v, %v), want fable/high", got, err)
	}
}

func TestResolveFixFallsBackToRunCodeBeforeRunDefaultAndGlobal(t *testing.T) {
	t.Parallel()
	home := modelsHome(t, `{
  "default": {"model": "haiku", "effort": "low"},
  "roles": {
    "code": {"model": "sonnet", "effort": "medium"},
    "fix": {"model": "haiku", "effort": "high"}
  }
}`)
	runDir := t.TempDir()
	writeFile(t, OverridesPath(runDir), `{
  "models": {
    "default": {"model": "opus", "effort": "max"},
    "roles": {
      "code": {"model": "fable"}
    }
  }
}`)
	// fix has no run fix entry -> takes run code model=fable, then run default effort=max.
	if got, err := ResolveModel(home, runDir, FixRole); err != nil || got != (ModelChoice{Model: "fable", Effort: "max"}) {
		t.Errorf("ResolveModel(fix) = (%+v, %v), want fable/max", got, err)
	}

	// Agent resolution: fix checks run fix -> run code -> run default -> global.
	runAgentDir := t.TempDir()
	writeFile(t, filepath.Join(home, AgentsFileName), `{
  "agents": {
    "claude": {"command": "claude"},
    "agy": {"command": "agy"}
  },
  "default": "claude",
  "roles": {"fix": "claude"}
}`)
	writeFile(t, OverridesPath(runAgentDir), `{
  "agents": {
    "default": "claude",
    "roles": {"code": "agy"}
  }
}`)
	if name, _, err := ResolveAgent(home, runAgentDir, FixRole); err != nil || name != "agy" {
		t.Errorf("ResolveAgent(fix) = (%q, %v), want agy from run code", name, err)
	}
	if name, _, err := ResolveAgent(home, runAgentDir, "plan"); err != nil || name != "claude" {
		t.Errorf("ResolveAgent(plan) = (%q, %v), want claude from run default", name, err)
	}

	// Unknown agent in overrides.json returns error.
	badAgentRun := t.TempDir()
	writeFile(t, OverridesPath(badAgentRun), `{"agents":{"roles":{"plan":"ghost"}}}`)
	if _, _, err := ResolveAgent(home, badAgentRun, "plan"); err == nil || !strings.Contains(err.Error(), "not an agent") {
		t.Errorf("ResolveAgent(ghost) error = %v, want not an agent", err)
	}
}

// TestResolveProofRetryFallsBackToRunProofBeforeRunDefaultAndGlobal checks that the retry of a proof takes the proof
// row of the run before the default of the run and before the global files, as a fix node does with the code row.
func TestResolveProofRetryFallsBackToRunProofBeforeRunDefaultAndGlobal(t *testing.T) {
	t.Parallel()
	home := modelsHome(t, `{"default":{"model":"haiku","effort":"low"},"roles":{"proof-retry":{"model":"haiku","effort":"high"}}}`)
	runDir := t.TempDir()
	writeFile(t, OverridesPath(runDir), `{
  "models": {"default": {"model": "opus", "effort": "max"}, "roles": {"proof": {"model": "sonnet"}}},
  "agents": {"default": "claude", "roles": {"proof": "agy"}}
}`)
	if got, err := ResolveModel(home, runDir, ProofRetryRole); err != nil || got != (ModelChoice{Model: "sonnet", Effort: "max"}) {
		t.Errorf("ResolveModel(proof-retry) = (%+v, %v), want sonnet/max", got, err)
	}
	if name, _, err := ResolveAgent(home, runDir, ProofRetryRole); err != nil || name != "agy" {
		t.Errorf("ResolveAgent(proof-retry) = (%q, %v), want agy from run proof", name, err)
	}
}

func TestSetAndResetRunOverridesAndPruneDeletesFile(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	runDir := t.TempDir()

	// Set default model and role effort.
	ov, err := SetRunModel(home, runDir, DefaultRole, "opus", "high")
	if err != nil {
		t.Fatalf("SetRunModel(default): %v", err)
	}
	if ov.Models == nil || ov.Models.Default != (ModelChoice{Model: "opus", Effort: "high"}) {
		t.Fatalf("unexpected ov after SetRunModel(default): %+v", ov)
	}

	// Leave model unchanged when model=="", update effort only.
	ov, err = SetRunModel(home, runDir, "plan", "sonnet", "medium")
	if err != nil {
		t.Fatalf("SetRunModel(plan): %v", err)
	}
	ov, err = SetRunModel(home, runDir, "plan", "", "low")
	if err != nil {
		t.Fatalf("SetRunModel(plan, effort only): %v", err)
	}
	if got := ov.Models.Roles["plan"]; got != (ModelChoice{Model: "sonnet", Effort: "low"}) {
		t.Fatalf("plan after partial update = %+v, want sonnet/low", got)
	}

	// Set agents (default + role).
	ov, err = SetRunAgent(home, runDir, DefaultRole, "agy")
	if err != nil {
		t.Fatalf("SetRunAgent(default, agy): %v", err)
	}
	ov, err = SetRunAgent(home, runDir, "code", "claude")
	if err != nil {
		t.Fatalf("SetRunAgent(code, claude): %v", err)
	}
	if ov.Agents == nil || ov.Agents.Default != "agy" || ov.Agents.Roles["code"] != "claude" {
		t.Fatalf("unexpected agents after SetRunAgent: %+v", ov.Agents)
	}

	// Verify file on disk exists and ends with newline.
	raw, err := os.ReadFile(OverridesPath(runDir))
	if err != nil {
		t.Fatalf("ReadFile(overrides.json): %v", err)
	}
	if len(raw) == 0 || raw[len(raw)-1] != '\n' {
		t.Errorf("overrides.json should end with newline: %q", raw)
	}

	// Clear plan model with "default", plan effort with "global".
	ov, err = SetRunModel(home, runDir, "plan", "default", "global")
	if err != nil {
		t.Fatalf("SetRunModel(plan clear): %v", err)
	}
	if _, ok := ov.Models.Roles["plan"]; ok {
		t.Errorf("plan should be pruned from Roles: %+v", ov.Models.Roles)
	}

	// Clear code agent with "global" and default agent with "default".
	ov, err = SetRunAgent(home, runDir, "code", "global")
	if err != nil {
		t.Fatalf("SetRunAgent(code global): %v", err)
	}
	ov, err = SetRunAgent(home, runDir, DefaultRole, "default")
	if err != nil {
		t.Fatalf("SetRunAgent(default clear): %v", err)
	}
	if ov.Agents != nil {
		t.Errorf("Agents section should be nil after clearing all agents: %+v", ov.Agents)
	}

	// ResetRunOverrides("default") clears remaining default model -> overrides.json deleted.
	ov, err = ResetRunOverrides(runDir, DefaultRole)
	if err != nil {
		t.Fatalf("ResetRunOverrides(default): %v", err)
	}
	if !ov.IsEmpty() {
		t.Errorf("expected empty overrides after reset default, got %+v", ov)
	}
	if _, err := os.Stat(OverridesPath(runDir)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("expected overrides.json to be deleted when empty, stat err = %v", err)
	}

	// ResetRunOverrides single role removes both model and agent for that role, keeping others.
	if _, err := SetRunModel(home, runDir, "plan", "opus", "high"); err != nil {
		t.Fatal(err)
	}
	if _, err := SetRunAgent(home, runDir, "plan", "agy"); err != nil {
		t.Fatal(err)
	}
	if _, err := SetRunModel(home, runDir, "code", "sonnet", ""); err != nil {
		t.Fatal(err)
	}
	ov, err = ResetRunOverrides(runDir, "plan")
	if err != nil {
		t.Fatalf("ResetRunOverrides(plan): %v", err)
	}
	if ov.Agents != nil || len(ov.Models.Roles) != 1 || ov.Models.Roles["code"].Model != "sonnet" {
		t.Errorf("unexpected overrides after ResetRunOverrides(plan): %+v", ov)
	}

	// ResetRunOverrides("") removes all and deletes overrides.json.
	ov, err = ResetRunOverrides(runDir, "")
	if err != nil {
		t.Fatalf("ResetRunOverrides(\"\"): %v", err)
	}
	if !ov.IsEmpty() {
		t.Errorf("expected empty overrides after ResetRunOverrides(\"\"), got %+v", ov)
	}
	if _, err := os.Stat(OverridesPath(runDir)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("expected overrides.json to be deleted after reset all, stat err = %v", err)
	}
}

func TestOverridesValidationRejectsBadInputsWithoutMutatingDisk(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	runDir := t.TempDir()

	if _, err := SetRunModel(home, runDir, "plan", "opus", "high"); err != nil {
		t.Fatal(err)
	}
	if _, err := SetRunAgent(home, runDir, "plan", "agy"); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(OverridesPath(runDir))
	if err != nil {
		t.Fatal(err)
	}

	badModelCases := []struct {
		name   string
		role   string
		model  string
		effort string
		want   string
	}{
		{"invalid role", "plann", "opus", "", `"plann" is no role`},
		{"invalid model", "plan", "--bad", "", "is not a model name"},
		{"invalid effort", "plan", "", "turbo", `the effort "turbo" of plan`},
	}
	for _, tc := range badModelCases {
		if _, err := SetRunModel(home, runDir, tc.role, tc.model, tc.effort); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: SetRunModel err = %v, want %q", tc.name, err, tc.want)
		}
	}

	badAgentCases := []struct {
		name  string
		role  string
		agent string
		want  string
	}{
		{"invalid role", "plann", "claude", `"plann" is no role`},
		{"unknown agent", "plan", "codex", `"codex" is not an agent`},
	}
	for _, tc := range badAgentCases {
		if err := CheckRunAgentSet(home, tc.role, tc.agent); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: CheckRunAgentSet err = %v, want %q", tc.name, err, tc.want)
		}
		if _, err := SetRunAgent(home, runDir, tc.role, tc.agent); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: SetRunAgent err = %v, want %q", tc.name, err, tc.want)
		}
	}

	if _, err := ResetRunOverrides(runDir, "plann"); err == nil || !strings.Contains(err.Error(), `"plann" is no role`) {
		t.Errorf("ResetRunOverrides(plann) err = %v, want unknown role", err)
	}

	after, err := os.ReadFile(OverridesPath(runDir))
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Errorf("disk mutated on invalid calls:\nbefore:\n%s\nafter:\n%s", before, after)
	}

	// ReadOverrides validation checks.
	for name, tc := range map[string]struct{ text, want string }{
		"bad json":       {`{bad`, "is not valid"},
		"unknown field":  {`{"extra":1}`, "is not valid"},
		"unknown role m": {`{"models":{"roles":{"plann":{"model":"opus"}}}}`, `"plann" is no role`},
		"unknown role a": {`{"agents":{"roles":{"plann":"claude"}}}`, `"plann" is no role`},
		"bad model":      {`{"models":{"default":{"model":"--help"}}}`, "is not a model name"},
		"bad effort":     {`{"models":{"roles":{"plan":{"effort":"fast"}}}}`, `the effort "fast" of plan`},
	} {
		badDir := t.TempDir()
		writeFile(t, OverridesPath(badDir), tc.text)
		if _, err := ReadOverrides(badDir); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: ReadOverrides err = %v, want %q", name, err, tc.want)
		}
	}
}
