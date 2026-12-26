package rules

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
)

// StartRoleConfig is the agent, the model, and the effort of one role (or of the default) in a start config file.
// An empty field means that the setting is not overridden.
type StartRoleConfig struct {
	Agent  string `json:"agent,omitempty"`
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
}

// StartConfig is the file that `forge start --config <file.json>` reads: the default row and the rows of single roles.
type StartConfig struct {
	Default StartRoleConfig            `json:"default,omitempty"`
	Roles   map[string]StartRoleConfig `json:"roles,omitempty"`
}

// ReadStartConfig reads and checks the start config file at path, and converts it to per-run overrides.
// Unknown fields are an error. Every role must be a model role, every agent must be in agents.json of home,
// every model must be a model name, and every effort must be a valid effort.
func ReadStartConfig(home, path string) (RunOverrides, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return RunOverrides{}, fmt.Errorf("read the start config %s: %w", path, err)
	}
	var cfg StartConfig
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return RunOverrides{}, fmt.Errorf("the start config %s is not valid: %w", path, err)
	}
	if dec.More() {
		return RunOverrides{}, fmt.Errorf("the start config %s is not valid: more than one JSON value", path)
	}
	ov, err := cfg.overrides(home)
	if err != nil {
		return RunOverrides{}, fmt.Errorf("the start config %s is not valid: %w", path, err)
	}
	return ov, nil
}

// overrides checks the config and converts it to RunOverrides. Empty rows give no override.
func (c StartConfig) overrides(home string) (RunOverrides, error) {
	roles := ModelRoles()
	rows := map[string]StartRoleConfig{DefaultRole: c.Default}
	for _, role := range slices.Sorted(maps.Keys(c.Roles)) {
		if !slices.Contains(roles, role) {
			return RunOverrides{}, fmt.Errorf("%q is no role (the roles are %s)", role, strings.Join(roles, ", "))
		}
		rows[role] = c.Roles[role]
	}
	var agents AgentsFile
	agentsRead := false
	var ov RunOverrides
	for _, role := range slices.Sorted(maps.Keys(rows)) {
		row := rows[role]
		if row.Agent != "" {
			if !agentsRead {
				var err error
				if agents, err = ReadAgents(home); err != nil {
					return RunOverrides{}, err
				}
				agentsRead = true
			}
			if _, ok := agents.Agents[row.Agent]; !ok {
				return RunOverrides{}, fmt.Errorf("the agent %q of %s is not an agent (the agents are %s)", row.Agent, role, strings.Join(agents.AgentNames(), ", "))
			}
		}
		choice := ModelChoice{Model: row.Model, Effort: row.Effort}
		if err := checkChoice(role, choice); err != nil {
			return RunOverrides{}, err
		}
		if choice != (ModelChoice{}) {
			if ov.Models == nil {
				ov.Models = &RunModelOverrides{}
			}
			if role == DefaultRole {
				ov.Models.Default = choice
			} else {
				if ov.Models.Roles == nil {
					ov.Models.Roles = map[string]ModelChoice{}
				}
				ov.Models.Roles[role] = choice
			}
		}
		if row.Agent != "" {
			if ov.Agents == nil {
				ov.Agents = &RunAgentOverrides{}
			}
			if role == DefaultRole {
				ov.Agents.Default = row.Agent
			} else {
				if ov.Agents.Roles == nil {
					ov.Agents.Roles = map[string]string{}
				}
				ov.Agents.Roles[role] = row.Agent
			}
		}
	}
	return ov, nil
}
