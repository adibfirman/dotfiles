package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"forge/internal/rules"
	"forge/internal/store"
)

func TestStartWithConfigFlagWritesOverrides(t *testing.T) {
	repo := newRepo(t)
	e, _ := testEnv(t, repo, nil)
	writeFile(t, filepath.Join(e.Home, rules.AgentsFileName), `{
  "agents": {
    "claude": {"command": "claude", "models": ["sonnet", "opus"]},
    "agy": {"command": "agy", "models": ["gemini-4-neon-high"]}
  },
  "default": "claude"
}`)
	cfgPath := filepath.Join(repo, "start-cfg.json")
	writeFile(t, cfgPath, `{
  "default": {"agent": "claude", "model": "opus", "effort": "high"},
  "roles": {"code": {"agent": "agy", "model": "gemini-4-neon-high", "effort": "medium"}}
}`)
	req := filepath.Join(t.TempDir(), "req.md")
	writeFile(t, req, "Run with config\n")

	code, out, errOut := runCmd(e, "start", req, "--here", "--no-drive", "--config", "start-cfg.json")
	if code != 0 {
		t.Fatalf("start --config exit %d: %s", code, errOut)
	}
	runDir := lastLine(out)
	ov, err := rules.ReadOverrides(runDir)
	if err != nil {
		t.Fatalf("ReadOverrides: %v", err)
	}
	if ov.Models == nil || ov.Models.Default != (rules.ModelChoice{Model: "opus", Effort: "high"}) {
		t.Fatalf("models default = %+v", ov.Models)
	}
	if ov.Models.Roles["code"] != (rules.ModelChoice{Model: "gemini-4-neon-high", Effort: "medium"}) {
		t.Fatalf("models code = %+v", ov.Models.Roles)
	}
	if ov.Agents == nil || ov.Agents.Default != "claude" || ov.Agents.Roles["code"] != "agy" {
		t.Fatalf("agents = %+v", ov.Agents)
	}
}

func TestStartFrontMatterConfigAndFlagPrecedence(t *testing.T) {
	repo := newRepo(t)
	e, _ := testEnv(t, repo, nil)
	writeFile(t, filepath.Join(e.Home, rules.AgentsFileName), `{
  "agents": {
    "claude": {"command": "claude", "models": ["sonnet", "opus"]},
    "agy": {"command": "agy", "models": ["gemini-4-neon-high"]}
  },
  "default": "claude"
}`)
	reqDir := t.TempDir()
	writeFile(t, filepath.Join(reqDir, "fm.json"), `{"default": {"model": "sonnet"}}`)
	writeFile(t, filepath.Join(reqDir, "flag.json"), `{"default": {"model": "opus"}}`)
	req := filepath.Join(reqDir, "req.md")
	writeFile(t, req, "---\nconfig: fm.json\n---\nFront matter config\n")

	code, out, errOut := runCmd(e, "start", req, "--here", "--no-drive")
	if code != 0 {
		t.Fatalf("start with front matter config exit %d: %s", code, errOut)
	}
	ov, err := rules.ReadOverrides(lastLine(out))
	if err != nil {
		t.Fatal(err)
	}
	if ov.Models == nil || ov.Models.Default.Model != "sonnet" {
		t.Fatalf("front matter config not applied: %+v", ov)
	}

	req2 := filepath.Join(reqDir, "req2.md")
	writeFile(t, req2, "---\nconfig: fm.json\ntitle: Second run\n---\nFlag overrides\n")
	code, out, errOut = runCmd(e, "start", req2, "--here", "--no-drive", "--config", filepath.Join(reqDir, "flag.json"))
	if code != 0 {
		t.Fatalf("start with --config overriding front matter exit %d: %s", code, errOut)
	}
	ov2, err := rules.ReadOverrides(lastLine(out))
	if err != nil {
		t.Fatal(err)
	}
	if ov2.Models == nil || ov2.Models.Default.Model != "opus" {
		t.Fatalf("--config did not win over front matter: %+v", ov2)
	}
}

func TestStartInvalidConfigCreatesNoRun(t *testing.T) {
	repo := newRepo(t)
	e, _ := testEnv(t, repo, nil)
	badCfg := filepath.Join(t.TempDir(), "bad.json")
	writeFile(t, badCfg, `{"roles": {"unknown": {"model": "opus"}}}`)
	req := filepath.Join(t.TempDir(), "req.md")
	writeFile(t, req, "Bad config run\n")

	code, _, errOut := runCmd(e, "start", req, "--here", "--no-drive", "--config", badCfg)
	if code == 0 || !strings.Contains(errOut, "is no role") {
		t.Fatalf("expected refusal for bad config: exit %d, stderr %q", code, errOut)
	}
	entries, err := os.ReadDir(store.RunsDir(repo))
	if err == nil && len(entries) > 0 {
		t.Fatalf("bad config created run entries: %+v", entries)
	}
}
