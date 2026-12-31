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

// OverridesFileName is the per-run sparse override file for models and agents.
const OverridesFileName = "overrides.json"

// RunModelOverrides holds sparse per-run model and effort overrides.
type RunModelOverrides struct {
	Default ModelChoice            `json:"default,omitempty"`
	Roles   map[string]ModelChoice `json:"roles,omitempty"`
}

// RunAgentOverrides holds sparse per-run agent profile overrides.
type RunAgentOverrides struct {
	Default string            `json:"default,omitempty"`
	Roles   map[string]string `json:"roles,omitempty"`
}

// RunOverrides holds sparse per-run overrides layered over global models.json and agents.json.
type RunOverrides struct {
	Models *RunModelOverrides `json:"models,omitempty"`
	Agents *RunAgentOverrides `json:"agents,omitempty"`
}

// OverridesPath returns the path of the per-run overrides file, or "" when runDir is empty.
func OverridesPath(runDir string) string {
	if runDir == "" {
		return ""
	}
	return filepath.Join(runDir, OverridesFileName)
}

// IsEmpty reports whether o has no non-empty Default or Roles entry in either Models or Agents.
func (o RunOverrides) IsEmpty() bool {
	return o.Models.isEmpty() && o.Agents.isEmpty()
}

func (m *RunModelOverrides) isEmpty() bool {
	if m == nil {
		return true
	}
	if m.Default != (ModelChoice{}) {
		return false
	}
	for _, c := range m.Roles {
		if c != (ModelChoice{}) {
			return false
		}
	}
	return true
}

func (a *RunAgentOverrides) isEmpty() bool {
	if a == nil {
		return true
	}
	if a.Default != "" {
		return false
	}
	for _, name := range a.Roles {
		if name != "" {
			return false
		}
	}
	return true
}

// ReadOverrides reads and validates overrides.json in runDir.
// If runDir is empty or the file does not exist, it returns an empty RunOverrides and nil error.
func ReadOverrides(runDir string) (RunOverrides, error) {
	path := OverridesPath(runDir)
	if path == "" {
		return RunOverrides{}, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return RunOverrides{}, nil
	}
	if err != nil {
		return RunOverrides{}, fmt.Errorf("read the overrides file: %w", err)
	}
	var ov RunOverrides
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&ov); err != nil {
		return RunOverrides{}, fmt.Errorf("the overrides file %s is not valid: %w", path, err)
	}
	if err := ov.check(); err != nil {
		return RunOverrides{}, fmt.Errorf("the overrides file %s is not valid: %w", path, err)
	}
	return ov, nil
}

func (o RunOverrides) check() error {
	roles := ModelRoles()
	if o.Models != nil {
		if err := checkChoice(DefaultRole, o.Models.Default); err != nil {
			return err
		}
		for _, role := range slices.Sorted(maps.Keys(o.Models.Roles)) {
			if !slices.Contains(roles, role) {
				return fmt.Errorf("%q is no role (the roles are %s)", role, strings.Join(roles, ", "))
			}
			if err := checkChoice(role, o.Models.Roles[role]); err != nil {
				return err
			}
		}
	}
	if o.Agents != nil {
		for _, role := range slices.Sorted(maps.Keys(o.Agents.Roles)) {
			if !slices.Contains(roles, role) {
				return fmt.Errorf("%q is no role (the roles are %s)", role, strings.Join(roles, ", "))
			}
		}
	}
	return nil
}

// WriteOverrides prunes empty entries and sections and writes overrides.json atomically.
// If ov is empty after pruning, it removes overrides.json (ignoring fs.ErrNotExist).
func WriteOverrides(runDir string, ov RunOverrides) error {
	path := OverridesPath(runDir)
	if path == "" {
		return errors.New("run directory is empty")
	}
	ov = pruneOverrides(ov)
	if ov.IsEmpty() {
		err := os.Remove(path)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("remove the overrides file: %w", err)
		}
		return nil
	}
	data, err := json.MarshalIndent(ov, "", "  ")
	if err != nil {
		return fmt.Errorf("encode the overrides file: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return fmt.Errorf("write the overrides file: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("write the overrides file: %w", err)
	}
	return nil
}

func pruneOverrides(ov RunOverrides) RunOverrides {
	var out RunOverrides
	if ov.Models != nil {
		var roles map[string]ModelChoice
		for role, c := range ov.Models.Roles {
			if c == (ModelChoice{}) {
				continue
			}
			if roles == nil {
				roles = map[string]ModelChoice{}
			}
			roles[role] = c
		}
		if ov.Models.Default != (ModelChoice{}) || len(roles) > 0 {
			out.Models = &RunModelOverrides{
				Default: ov.Models.Default,
				Roles:   roles,
			}
		}
	}
	if ov.Agents != nil {
		var roles map[string]string
		for role, name := range ov.Agents.Roles {
			if name == "" {
				continue
			}
			if roles == nil {
				roles = map[string]string{}
			}
			roles[role] = name
		}
		if ov.Agents.Default != "" || len(roles) > 0 {
			out.Agents = &RunAgentOverrides{
				Default: ov.Agents.Default,
				Roles:   roles,
			}
		}
	}
	return out
}

func fillChoice(dst, src ModelChoice) ModelChoice {
	if dst.Model == "" {
		dst.Model = src.Model
	}
	if dst.Effort == "" {
		dst.Effort = src.Effort
	}
	return dst
}

func resolveModelChoice(global ModelsFile, ov RunOverrides, role string) ModelChoice {
	var choice ModelChoice
	if ov.Models != nil {
		choice = ov.Models.Roles[role]
	}
	if role == ChatRole {
		return fillChoice(choice, global.For(ChatRole))
	}
	if ov.Models != nil {
		if base := baseRole(role); base != "" {
			choice = fillChoice(choice, ov.Models.Roles[base])
		}
		choice = fillChoice(choice, ov.Models.Default)
	}
	return fillChoice(choice, global.For(role))
}

// ResolveModel resolves the effective model and effort for role by layering per-run overrides over global models.json.
func ResolveModel(home, runDir, role string) (ModelChoice, error) {
	global, err := ReadModels(home)
	if err != nil {
		return ModelChoice{}, err
	}
	ov, err := ReadOverrides(runDir)
	if err != nil {
		return ModelChoice{}, err
	}
	return resolveModelChoice(global, ov, role), nil
}

// ResolveModels resolves the effective model and effort for every agent role.
func ResolveModels(home, runDir string) (map[string]ModelChoice, error) {
	global, err := ReadModels(home)
	if err != nil {
		return nil, err
	}
	ov, err := ReadOverrides(runDir)
	if err != nil {
		return nil, err
	}
	roles := agentRoles()
	out := make(map[string]ModelChoice, len(roles))
	for _, role := range roles {
		out[role] = resolveModelChoice(global, ov, role)
	}
	return out, nil
}

// ResolveAgent resolves the effective agent name and profile for role by layering per-run overrides over global agents.json.
func ResolveAgent(home, runDir, role string) (string, AgentProfile, error) {
	agents, err := ReadAgents(home)
	if err != nil {
		return "", AgentProfile{}, err
	}
	ov, err := ReadOverrides(runDir)
	if err != nil {
		return "", AgentProfile{}, err
	}
	var name string
	if ov.Agents != nil {
		name = ov.Agents.Roles[role]
		if base := baseRole(role); name == "" && base != "" {
			name = ov.Agents.Roles[base]
		}
		if name == "" {
			name = ov.Agents.Default
		}
	}
	if name == "" {
		name, _ = agents.For(role)
	}
	profile, ok := agents.Agents[name]
	if !ok {
		return "", AgentProfile{}, fmt.Errorf("%q is not an agent (the agents are %s)", name, strings.Join(agents.AgentNames(), ", "))
	}
	return name, profile, nil
}

func validateRunRole(role string) error {
	if role != DefaultRole && !slices.Contains(ModelRoles(), role) {
		return fmt.Errorf("%q is no role (the roles are %s, and %s)", role, strings.Join(ModelRoles(), ", "), DefaultRole)
	}
	return nil
}

// CheckRunAgentSet validates a role and agent value for per-run agent overrides without writing disk.
func CheckRunAgentSet(home, role, agent string) error {
	if err := validateRunRole(role); err != nil {
		return err
	}
	if agent == DefaultRole || agent == "global" {
		return nil
	}
	agents, err := ReadAgents(home)
	if err != nil {
		return err
	}
	if _, ok := agents.Agents[agent]; !ok {
		return fmt.Errorf("%q is not an agent (the agents are %s)", agent, strings.Join(agents.AgentNames(), ", "))
	}
	return nil
}

// SetRunModel updates a per-run model/effort override and persists overrides.json.
func SetRunModel(home, runDir, role, model, effort string) (RunOverrides, error) {
	if err := validateRunRole(role); err != nil {
		return RunOverrides{}, err
	}
	ov, err := ReadOverrides(runDir)
	if err != nil {
		return RunOverrides{}, err
	}
	var row ModelChoice
	if ov.Models != nil {
		if role == DefaultRole {
			row = ov.Models.Default
		} else {
			row = ov.Models.Roles[role]
		}
	}
	switch {
	case model == "":
	case model == DefaultRole || model == "global":
		row.Model = ""
	default:
		row.Model = model
	}
	switch {
	case effort == "":
	case effort == DefaultRole || effort == "global":
		row.Effort = ""
	default:
		row.Effort = effort
	}
	if err := checkChoice(role, row); err != nil {
		return RunOverrides{}, err
	}
	if ov.Models == nil {
		ov.Models = &RunModelOverrides{}
	}
	if role == DefaultRole {
		ov.Models.Default = row
	} else {
		if ov.Models.Roles == nil {
			ov.Models.Roles = map[string]ModelChoice{}
		}
		if row == (ModelChoice{}) {
			delete(ov.Models.Roles, role)
		} else {
			ov.Models.Roles[role] = row
		}
	}
	ov = pruneOverrides(ov)
	if err := WriteOverrides(runDir, ov); err != nil {
		return RunOverrides{}, err
	}
	return ov, nil
}

// SetRunAgent updates a per-run agent override and persists overrides.json.
func SetRunAgent(home, runDir, role, agent string) (RunOverrides, error) {
	if err := CheckRunAgentSet(home, role, agent); err != nil {
		return RunOverrides{}, err
	}
	ov, err := ReadOverrides(runDir)
	if err != nil {
		return RunOverrides{}, err
	}
	clear := agent == DefaultRole || agent == "global"
	if clear {
		if ov.Agents != nil {
			if role == DefaultRole {
				ov.Agents.Default = ""
			} else {
				delete(ov.Agents.Roles, role)
			}
		}
	} else {
		if ov.Agents == nil {
			ov.Agents = &RunAgentOverrides{}
		}
		if role == DefaultRole {
			ov.Agents.Default = agent
		} else {
			if ov.Agents.Roles == nil {
				ov.Agents.Roles = map[string]string{}
			}
			ov.Agents.Roles[role] = agent
		}
	}
	ov = pruneOverrides(ov)
	if err := WriteOverrides(runDir, ov); err != nil {
		return RunOverrides{}, err
	}
	return ov, nil
}

// ResetRunOverrides clears all per-run overrides (role == ""), the default overrides (role == "default"),
// or a single role's overrides from overrides.json.
func ResetRunOverrides(runDir, role string) (RunOverrides, error) {
	if role == "" {
		if err := WriteOverrides(runDir, RunOverrides{}); err != nil {
			return RunOverrides{}, err
		}
		return RunOverrides{}, nil
	}
	if err := validateRunRole(role); err != nil {
		return RunOverrides{}, err
	}
	ov, err := ReadOverrides(runDir)
	if err != nil {
		return RunOverrides{}, err
	}
	if role == DefaultRole {
		if ov.Models != nil {
			ov.Models.Default = ModelChoice{}
		}
		if ov.Agents != nil {
			ov.Agents.Default = ""
		}
	} else {
		if ov.Models != nil {
			delete(ov.Models.Roles, role)
		}
		if ov.Agents != nil {
			delete(ov.Agents.Roles, role)
		}
	}
	ov = pruneOverrides(ov)
	if err := WriteOverrides(runDir, ov); err != nil {
		return RunOverrides{}, err
	}
	return ov, nil
}
