package rules

import (
	"path/filepath"
	"strings"
	"testing"
)

const startConfigAgents = `{
  "agents": {
    "claude": {"command": "claude", "models": ["sonnet", "opus"]},
    "agy": {"command": "agy", "models": ["gemini-4-neon-high"]}
  },
  "default": "claude"
}`

func startConfigHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	writeFile(t, filepath.Join(home, AgentsFileName), startConfigAgents)
	return home
}

func TestReadStartConfigConverts(t *testing.T) {
	t.Parallel()
	home := startConfigHome(t)
	path := filepath.Join(t.TempDir(), "start.json")
	writeFile(t, path, `{
  "default": {"agent": "claude", "model": "opus", "effort": "high"},
  "roles": {"code": {"agent": "agy", "model": "gemini-4-neon-high", "effort": "medium"}, "plan": {}}
}`)
	ov, err := ReadStartConfig(home, path)
	if err != nil {
		t.Fatalf("ReadStartConfig: %v", err)
	}
	if ov.Models == nil || ov.Models.Default != (ModelChoice{Model: "opus", Effort: "high"}) {
		t.Errorf("models default = %+v", ov.Models)
	}
	if got := ov.Models.Roles["code"]; got != (ModelChoice{Model: "gemini-4-neon-high", Effort: "medium"}) {
		t.Errorf("models code = %+v", got)
	}
	if _, ok := ov.Models.Roles["plan"]; ok {
		t.Errorf("an empty row must give no override: %+v", ov.Models.Roles)
	}
	if ov.Agents == nil || ov.Agents.Default != "claude" || ov.Agents.Roles["code"] != "agy" {
		t.Errorf("agents = %+v", ov.Agents)
	}
	if err := ov.check(); err != nil {
		t.Errorf("the overrides do not pass check: %v", err)
	}
}

func TestReadStartConfigEmptyFileGivesEmptyOverrides(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "start.json")
	writeFile(t, path, `{}`)
	ov, err := ReadStartConfig(startConfigHome(t), path)
	if err != nil || !ov.IsEmpty() {
		t.Errorf("ReadStartConfig = %+v, %v, want empty and no error", ov, err)
	}
}

func TestReadStartConfigRefuses(t *testing.T) {
	t.Parallel()
	home := startConfigHome(t)
	cases := []struct{ name, text, want string }{
		{"unknown field", `{"default": {"modle": "opus"}}`, "unknown field"},
		{"unknown top field", `{"extra": 1}`, "unknown field"},
		{"not json", `{`, "not valid"},
		{"bad role", `{"roles": {"nope": {"model": "opus"}}}`, `"nope" is no role`},
		{"bad agent", `{"roles": {"code": {"agent": "ghost"}}}`, `"ghost"`},
		{"bad default agent", `{"default": {"agent": "ghost"}}`, `"ghost"`},
		{"bad model", `{"default": {"model": "not a model"}}`, "not a model name"},
		{"bad effort", `{"roles": {"plan": {"effort": "extreme"}}}`, "effort"},
		{"two values", `{} {}`, "more than one"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "start.json")
			writeFile(t, path, c.text)
			_, err := ReadStartConfig(home, path)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("ReadStartConfig error = %v, want it to contain %q", err, c.want)
			}
		})
	}
}

func TestReadStartConfigMissingFile(t *testing.T) {
	t.Parallel()
	if _, err := ReadStartConfig(startConfigHome(t), filepath.Join(t.TempDir(), "none.json")); err == nil {
		t.Error("a missing file must be an error")
	}
}
