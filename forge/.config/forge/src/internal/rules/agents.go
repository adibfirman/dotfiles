package rules

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// AgentsFileName is the file of the forge home that names the agent profiles and per-role agent overrides.
const AgentsFileName = "agents.json"

// DefaultAgentName is the name of the built-in default agent profile.
const DefaultAgentName = "claude"

// AgentProfile describes how forge invokes one agent CLI.
type AgentProfile struct {
	Command    string    `json:"command"`
	Args       []string  `json:"args,omitempty"`
	ChatArgs   *[]string `json:"chatArgs,omitempty"`
	CoordArgs  *[]string `json:"coordArgs,omitempty"`
	ModelFlag  string    `json:"modelFlag,omitempty"`
	EffortFlag string    `json:"effortFlag,omitempty"`
	Models     []string  `json:"models,omitempty"`
}

// AgentsFile is agents.json: the configured agent profiles, the default agent, and any per-role overrides.
type AgentsFile struct {
	Agents  map[string]AgentProfile `json:"agents"`
	Default string                  `json:"default"`
	Roles   map[string]string       `json:"roles,omitempty"`
}

// AgentsPath returns the path of the agents file of a forge home.
func AgentsPath(home string) string { return filepath.Join(home, AgentsFileName) }

// DefaultAgents returns the built-in default agent profiles and configuration.
func DefaultAgents() AgentsFile {
	claudeChatArgs := []string{"--setting-sources", "user"}
	agyChatArgs := []string{}
	return AgentsFile{
		Agents: map[string]AgentProfile{
			"claude": {
				Command:    "claude",
				Args:       []string{"--setting-sources", "user", "--permission-mode", "bypassPermissions"},
				ChatArgs:   &claudeChatArgs,
				ModelFlag:  "--model",
				EffortFlag: "--effort",
				Models:     []string{"fable", "opus", "sonnet", "haiku"},
			},
			"agy": {
				Command:    "agy",
				Args:       []string{"--dangerously-skip-permissions"},
				ChatArgs:   &agyChatArgs,
				ModelFlag:  "--model",
				EffortFlag: "--effort",
				Models: []string{
					"gemini-4-neon-medium",
					"gemini-4-neon-high",
					"gemini-helium-medium",
					"claude-sonnet-5-5-medium",
					"claude-opus-5-5-high",
				},
			},
		},
		Default: DefaultAgentName,
		Roles:   map[string]string{},
	}
}

// ReadAgents reads and validates agents.json in home. If the file does not exist, it returns DefaultAgents().
func ReadAgents(home string) (AgentsFile, error) {
	path := AgentsPath(home)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return DefaultAgents(), nil
	}
	if err != nil {
		return AgentsFile{}, fmt.Errorf("read the agents file: %w", err)
	}
	var file AgentsFile
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&file); err != nil {
		return AgentsFile{}, fmt.Errorf("the agents file %s is not valid: %w", path, err)
	}
	if err := file.check(); err != nil {
		return AgentsFile{}, fmt.Errorf("the agents file %s is not valid: %w", path, err)
	}
	return file, nil
}

// check validates an AgentsFile.
func (f AgentsFile) check() error {
	if f.Default == "" {
		return errors.New("default has no agent")
	}
	if _, ok := f.Agents[f.Default]; !ok {
		return fmt.Errorf("default agent %q is not in agents", f.Default)
	}
	for _, name := range slices.Sorted(maps.Keys(f.Agents)) {
		cmd := f.Agents[name].Command
		if cmd == "" {
			return fmt.Errorf("agent %q has no command", name)
		}
		if strings.HasPrefix(cmd, "-") || strings.Contains(cmd, "=") {
			return fmt.Errorf("agent %q command %q must not start with - or contain =", name, cmd)
		}
	}
	roles := ModelRoles()
	for _, role := range slices.Sorted(maps.Keys(f.Roles)) {
		if !slices.Contains(roles, role) {
			return fmt.Errorf("%q is no role (the roles are %s)", role, strings.Join(roles, ", "))
		}
		agentName := f.Roles[role]
		if _, ok := f.Agents[agentName]; !ok {
			return fmt.Errorf("the agent %q of %s is not in agents", agentName, role)
		}
	}
	return nil
}

// AgentNames returns the sorted agent profile names in f.Agents.
func (f AgentsFile) AgentNames() []string {
	return slices.Sorted(maps.Keys(f.Agents))
}

// AgentModels returns a map of agent profile name to a cloned slice of its configured model names.
func (f AgentsFile) AgentModels() map[string][]string {
	out := make(map[string][]string, len(f.Agents))
	for name, profile := range f.Agents {
		out[name] = slices.Clone(profile.Models)
	}
	return out
}

// For resolves the agent name and profile for role.
// The fix role checks Roles["fix"], then Roles["code"], then Default. The proof-retry role does the same with
// Roles["proof"].
// Other roles (including chat) check Roles[role], then Default.
func (f AgentsFile) For(role string) (string, AgentProfile) {
	name := f.Roles[role]
	if base := baseRole(role); name == "" && base != "" {
		name = f.Roles[base]
	}
	if name == "" {
		name = f.Default
	}
	return name, f.Agents[name]
}

// AgentFor reads agents.json in home and resolves the agent name and profile for role.
func AgentFor(home, role string) (string, AgentProfile, error) {
	file, err := ReadAgents(home)
	if err != nil {
		return "", AgentProfile{}, err
	}
	name, profile := file.For(role)
	return name, profile, nil
}

// WorkerArgs returns the CLI arguments for a worker agent invocation.
func (p AgentProfile) WorkerArgs(model, effort string) []string {
	return p.buildArgs(p.Args, model, effort)
}

// ChatArgsFor returns the CLI arguments for a forge chat invocation.
func (p AgentProfile) ChatArgsFor(model, effort string) []string {
	base := p.Args
	if p.ChatArgs != nil {
		base = *p.ChatArgs
	}
	return p.buildArgs(base, model, effort)
}

// CoordArgsFor returns the CLI arguments for a coordinator invocation.
func (p AgentProfile) CoordArgsFor(model, effort string) []string {
	base := p.Args
	if p.CoordArgs != nil {
		base = *p.CoordArgs
	}
	return p.buildArgs(base, model, effort)
}

func (p AgentProfile) buildArgs(base []string, model, effort string) []string {
	out := make([]string, 0, len(base)+4)
	out = append(out, base...)
	if p.ModelFlag != "" && model != "" {
		out = append(out, p.ModelFlag, model)
	}
	if p.EffortFlag != "" && effort != "" {
		out = append(out, p.EffortFlag, effort)
	}
	return out
}

// CheckAgentSet validates updating the default agent or a role override in agents.json without writing the file.
func CheckAgentSet(home, role, agent string) error {
	file, err := ReadAgents(home)
	if err != nil {
		return err
	}
	return applyAgentSet(&file, role, agent)
}

// SetAgent updates the default agent or a role override in agents.json and writes it atomically.
// Passing agent == DefaultRole ("default") clears a role override, and cannot be used for the default row.
func SetAgent(home, role, agent string) (AgentsFile, error) {
	file, err := ReadAgents(home)
	if err != nil {
		return AgentsFile{}, err
	}
	if err := applyAgentSet(&file, role, agent); err != nil {
		return AgentsFile{}, err
	}
	return file, writeAgents(home, file)
}

func applyAgentSet(file *AgentsFile, role, agent string) error {
	if role != DefaultRole && !slices.Contains(ModelRoles(), role) {
		return fmt.Errorf("%q is no role (the roles are %s, and %s)", role, strings.Join(ModelRoles(), ", "), DefaultRole)
	}
	if agent == DefaultRole {
		if role == DefaultRole {
			return errors.New("the default row must name an agent")
		}
		delete(file.Roles, role)
		return nil
	}
	if _, ok := file.Agents[agent]; !ok {
		return fmt.Errorf("%q is not an agent (the agents are %s)", agent, strings.Join(file.AgentNames(), ", "))
	}
	if role == DefaultRole {
		file.Default = agent
		return nil
	}
	if file.Roles == nil {
		file.Roles = map[string]string{}
	}
	file.Roles[role] = agent
	return nil
}

// writeAgents writes the agents file through a temp file, so a reader never sees half a file.
func writeAgents(home string, file AgentsFile) error {
	if file.Roles == nil {
		file.Roles = map[string]string{}
	}
	data, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return fmt.Errorf("encode the agents file: %w", err)
	}
	path := AgentsPath(home)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return fmt.Errorf("write the agents file: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("write the agents file: %w", err)
	}
	return nil
}

// ActiveCommands reads agents.json and returns the unique sorted Command values
// of Default and every role in Roles.
func ActiveCommands(home string) ([]string, error) {
	file, err := ReadAgents(home)
	if err != nil {
		return nil, err
	}
	seen := map[string]struct{}{}
	if p, ok := file.Agents[file.Default]; ok && p.Command != "" {
		seen[p.Command] = struct{}{}
	}
	for _, agentName := range file.Roles {
		if p, ok := file.Agents[agentName]; ok && p.Command != "" {
			seen[p.Command] = struct{}{}
		}
	}
	return slices.Sorted(maps.Keys(seen)), nil
}
