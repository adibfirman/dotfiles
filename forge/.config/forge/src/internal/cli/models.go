package cli

import (
	"fmt"
	"io"
	"path/filepath"

	"forge/internal/rules"
)

// modelsUse is the usage line of forge models.
const modelsUse = "forge models [--run <dir>] | forge models set [--run <dir>] <role | default> [--agent <name | default | global>] [--model <name | default | global>] [--effort <level | default | global>] | forge models reset --run <dir> [role | default]"

// cmdModels prints the model and the effort of each role, or changes one row of the models file. The file is
// <home>/models.json, and it holds for every run: a change applies from the next agent that starts.
// When --run is given, it resolves or changes per-run overrides in <run>/overrides.json.
func cmdModels(e Env, args []string, out io.Writer) error {
	if len(args) > 0 && args[0] == "set" {
		return e.modelsSet(args[1:], out)
	}
	if len(args) > 0 && args[0] == "reset" {
		return e.modelsReset(args[1:], out)
	}
	f, err := parseArgs(args, []string{"run"}, nil)
	if err != nil {
		return err
	}
	if len(f.pos) > 0 {
		return usagef("%s", modelsUse)
	}
	if runArg := f.get("run"); runArg != "" {
		run, old, err := e.findRun(runArg)
		if err != nil {
			return err
		}
		if old {
			return refusef("an old run has no per-run overrides")
		}
		agents, err := rules.ReadAgents(e.Home)
		if err != nil {
			return refusef("%v", err)
		}
		ov, err := rules.ReadOverrides(run.Dir)
		if err != nil {
			return refusef("%v", err)
		}
		showAgent := exists(rules.AgentsPath(e.Home)) || ov.Agents != nil
		defChoice, err := rules.ResolveModel(e.Home, run.Dir, rules.DefaultRole)
		if err != nil {
			return refusef("%v", err)
		}
		defAgent, _, err := rules.ResolveAgent(e.Home, run.Dir, rules.DefaultRole)
		if err != nil {
			return refusef("%v", err)
		}
		fmt.Fprintf(out, "%s: %s\n", rules.DefaultRole, choiceTextWithAgent(defAgent, defChoice, showAgent))
		for _, role := range rules.ModelRoles() {
			mc, err := rules.ResolveModel(e.Home, run.Dir, role)
			if err != nil {
				return refusef("%v", err)
			}
			agentName, _, err := rules.ResolveAgent(e.Home, run.Dir, role)
			if err != nil {
				return refusef("%v", err)
			}
			hasChatAgent := agents.Roles[role] != "" || (ov.Agents != nil && (ov.Agents.Roles[role] != "" || ov.Agents.Default != ""))
			fmt.Fprintf(out, "%s: %s\n", role, choiceTextWithAgent(agentName, mc, showAgent && (role != rules.ChatRole || hasChatAgent)))
		}
		return nil
	}
	file, err := rules.ReadModels(e.Home)
	if err != nil {
		return refusef("%v", err)
	}
	agents, err := rules.ReadAgents(e.Home)
	if err != nil {
		return refusef("%v", err)
	}
	showAgent := exists(rules.AgentsPath(e.Home))
	fmt.Fprintf(out, "%s: %s\n", rules.DefaultRole, choiceTextWithAgent(agents.Default, file.Default, showAgent))
	for _, role := range rules.ModelRoles() {
		agentName, _ := agents.For(role)
		fmt.Fprintf(out, "%s: %s\n", role, choiceTextWithAgent(agentName, file.For(role), showAgent && (role != rules.ChatRole || agents.Roles[role] != "")))
	}
	return nil
}

// choiceText is one row for a person: the model, and the effort when the row has one.
func choiceText(c rules.ModelChoice) string {
	switch {
	case c.Model == "" && c.Effort == "":
		return "not set"
	case c.Effort == "":
		return c.Model
	case c.Model == "":
		return "effort " + c.Effort
	}
	return c.Model + ", effort " + c.Effort
}

// choiceTextWithAgent formats one row with its agent prefix when showAgent is true and agent is non-empty.
func choiceTextWithAgent(agent string, c rules.ModelChoice, showAgent bool) string {
	base := choiceText(c)
	if !showAgent || agent == "" {
		return base
	}
	if base == "not set" {
		return agent
	}
	return agent + ", " + base
}

// modelsSet changes the model, the effort, or both of one row. The word default as a value removes the value of
// the row. When --run is given, it writes sparse per-run overrides in <run>/overrides.json instead of the global files.
// Only the user runs it: an agent gets a refusal.
func (e Env) modelsSet(args []string, out io.Writer) error {
	f, err := parseArgs(args, []string{"run", "agent", "model", "effort"}, nil)
	if err != nil {
		return err
	}
	runArg, agentName, model, effort := f.get("run"), f.get("agent"), f.get("model"), f.get("effort")
	if len(f.pos) != 1 || (agentName == "" && model == "" && effort == "") {
		return usagef("%s", modelsUse)
	}
	if node := e.env("FORGE_NODE"); node != "" && node != "drive" {
		return refusef("this command is for the user, not for an agent")
	}
	role := f.pos[0]
	if runArg != "" {
		run, old, err := e.findRun(runArg)
		if err != nil {
			return err
		}
		if old {
			return refusef("an old run has no per-run overrides")
		}
		if agentName != "" {
			if err := rules.CheckRunAgentSet(e.Home, role, agentName); err != nil {
				return refusef("%v", err)
			}
		}
		var ov rules.RunOverrides
		if model != "" || effort != "" {
			ov, err = rules.SetRunModel(e.Home, run.Dir, role, model, effort)
			if err != nil {
				return refusef("%v", err)
			}
		} else {
			ov, err = rules.ReadOverrides(run.Dir)
			if err != nil {
				return refusef("%v", err)
			}
		}
		if agentName != "" {
			ov, err = rules.SetRunAgent(e.Home, run.Dir, role, agentName)
			if err != nil {
				return refusef("%v", err)
			}
		}
		var row rules.ModelChoice
		if ov.Models != nil {
			if role == rules.DefaultRole {
				row = ov.Models.Default
			} else {
				row = ov.Models.Roles[role]
			}
		}
		var ownAgent string
		if ov.Agents != nil {
			if role == rules.DefaultRole {
				ownAgent = ov.Agents.Default
			} else {
				ownAgent = ov.Agents.Roles[role]
			}
		}
		text := choiceTextWithAgent(ownAgent, row, ownAgent != "")
		if row == (rules.ModelChoice{}) && ownAgent == "" {
			text = "the global default"
		}
		fmt.Fprintf(out, "%s: %s\n", role, text)
		return nil
	}
	if agentName != "" {
		if err := rules.CheckAgentSet(e.Home, role, agentName); err != nil {
			return refusef("%v", err)
		}
	}
	var file rules.ModelsFile
	if model != "" || effort != "" {
		file, err = rules.SetModel(e.Home, role, model, effort)
		if err != nil {
			return refusef("%v", err)
		}
	} else {
		file, err = rules.ReadModels(e.Home)
		if err != nil {
			return refusef("%v", err)
		}
	}
	var agentsFile rules.AgentsFile
	if agentName != "" {
		agentsFile, err = rules.SetAgent(e.Home, role, agentName)
		if err != nil {
			return refusef("%v", err)
		}
	}
	row := file.Default
	if role != rules.DefaultRole {
		row = file.Roles[role]
	}
	var ownAgent string
	if agentName != "" {
		if role == rules.DefaultRole {
			ownAgent = agentsFile.Default
		} else {
			ownAgent = agentsFile.Roles[role]
		}
	}
	text := choiceTextWithAgent(ownAgent, row, ownAgent != "")
	if role != rules.DefaultRole && row == (rules.ModelChoice{}) && ownAgent == "" {
		text = "the default of the file"
	}
	fmt.Fprintf(out, "%s: %s\n", role, text)
	return nil
}

// modelsReset clears all per-run overrides or a single role's overrides from <run>/overrides.json.
func (e Env) modelsReset(args []string, out io.Writer) error {
	f, err := parseArgs(args, []string{"run"}, nil)
	if err != nil {
		return err
	}
	runArg := f.get("run")
	if runArg == "" || len(f.pos) > 1 {
		return usagef("%s", modelsUse)
	}
	if node := e.env("FORGE_NODE"); node != "" && node != "drive" {
		return refusef("this command is for the user, not for an agent")
	}
	run, old, err := e.findRun(runArg)
	if err != nil {
		return err
	}
	if old {
		return refusef("an old run has no per-run overrides")
	}
	var role string
	if len(f.pos) == 1 {
		role = f.pos[0]
	}
	if _, err := rules.ResetRunOverrides(run.Dir, role); err != nil {
		return refusef("%v", err)
	}
	if role == "" {
		fmt.Fprintln(out, "reset: all")
	} else {
		fmt.Fprintf(out, "reset: %s\n", role)
	}
	return nil
}

// roleSetting is the resolved agent, model, and effort of one agent role in `forge settings --json`.
type roleSetting struct {
	Agent  string `json:"agent,omitempty"`
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
}

// settingsView is the JSON of `forge settings --json`. The start dialog and the models dialog read these names.
type settingsView struct {
	Explore string `json:"explore"`
	// Models is the agent, model, and effort of each agent role, with defaults filled in.
	Models map[string]roleSetting `json:"models"`
	// ModelsFile is the models file as it is written: the default row, and each row with a value of its own.
	ModelsFile rules.ModelsFile `json:"modelsFile"`
	// ModelRoles lists the rows of the models file in the order to show them: the agent roles, then the chat.
	ModelRoles []string `json:"modelRoles"`
	// Agents lists the configured agent profile names in sorted order.
	Agents []string `json:"agents"`
	// AgentModels maps each agent name to its configured model choices.
	AgentModels map[string][]string `json:"agentModels"`
	// AgentsFile is the agents file as it is written: the profiles, default agent, and role overrides.
	AgentsFile rules.AgentsFile `json:"agentsFile"`
	// RunOverrides holds sparse per-run overrides when --run is passed.
	RunOverrides *rules.RunOverrides `json:"runOverrides,omitempty"`
	// Loops is every number of the loops file, by its name, with the default filled in.
	Loops map[string]int `json:"loops"`
	// LoopKeys lists the numbers of the loops file in the order to show them.
	LoopKeys []string `json:"loopKeys"`
	// Efforts lists the effort levels that a row can have.
	Efforts []string      `json:"efforts"`
	Test    string        `json:"test"`
	Files   settingsFiles `json:"files"`
}

// settingsFiles are the paths of the config files: the config of the project, and the models, agents, and loops files
// of the forge home.
type settingsFiles struct {
	Config    string `json:"config"`
	Models    string `json:"models"`
	Agents    string `json:"agents"`
	Loops     string `json:"loops"`
	Overrides string `json:"overrides,omitempty"`
}

// cmdSettings prints the explore default and the test command of a project, and the models, agents, and loop limits of
// every run. When --run is given, it also includes the run's sparse overrides and resolved per-run models.
func cmdSettings(e Env, args []string, out io.Writer) error {
	f, err := parseArgs(args, []string{"main", "run"}, []string{"json"})
	if err != nil {
		return err
	}
	var runDir, runMain string
	if runArg := f.get("run"); runArg != "" {
		run, old, err := e.findRun(runArg)
		if err != nil {
			return err
		}
		if old {
			return refusef("an old run has no per-run overrides")
		}
		runDir = run.Dir
		runMain = run.Main
	}
	mainFlag := f.get("main")
	if mainFlag == "" && runMain != "" {
		mainFlag = runMain
	}
	main := e.mainOf(mainFlag)
	cfg, err := readProjectConfig(main)
	if err != nil {
		return err
	}
	file, err := rules.ReadModels(e.Home)
	if err != nil {
		return refusef("%v", err)
	}
	if file.Roles == nil {
		file.Roles = map[string]rules.ModelChoice{}
	}
	agentsFile, err := rules.ReadAgents(e.Home)
	if err != nil {
		return refusef("%v", err)
	}
	if agentsFile.Roles == nil {
		agentsFile.Roles = map[string]string{}
	}
	var resolved map[string]roleSetting
	var runOverrides *rules.RunOverrides
	var overridesPath string
	if runDir != "" {
		ov, err := rules.ReadOverrides(runDir)
		if err != nil {
			return refusef("%v", err)
		}
		runOverrides = &ov
		overridesPath = rules.OverridesPath(runDir)
		models, err := rules.ResolveModels(e.Home, runDir)
		if err != nil {
			return refusef("%v", err)
		}
		resolved = make(map[string]roleSetting, len(models))
		for role := range models {
			mc, err := rules.ResolveModel(e.Home, runDir, role)
			if err != nil {
				return refusef("%v", err)
			}
			agentName, _, err := rules.ResolveAgent(e.Home, runDir, role)
			if err != nil {
				return refusef("%v", err)
			}
			resolved[role] = roleSetting{Agent: agentName, Model: mc.Model, Effort: mc.Effort}
		}
	} else {
		models, err := rules.Models(e.Home)
		if err != nil {
			return refusef("%v", err)
		}
		resolved = make(map[string]roleSetting, len(models))
		for role, mc := range models {
			agentName, _ := agentsFile.For(role)
			resolved[role] = roleSetting{Agent: agentName, Model: mc.Model, Effort: mc.Effort}
		}
	}
	loops, err := rules.ReadLoops(e.Home)
	if err != nil {
		return refusef("%v", err)
	}
	v := settingsView{
		Explore:      firstOf(cfg.Explore, "auto"),
		Models:       resolved,
		ModelsFile:   file,
		ModelRoles:   rules.ModelRoles(),
		Agents:       agentsFile.AgentNames(),
		AgentModels:  agentsFile.AgentModels(),
		AgentsFile:   agentsFile,
		RunOverrides: runOverrides,
		Loops:        loops.Values(),
		LoopKeys:     rules.LoopKeys(),
		Efforts:      rules.Efforts(),
		Test:         cfg.Test,
		Files: settingsFiles{
			Config:    filepath.Join(main, ".forge", "config.json"),
			Models:    rules.ModelsPath(e.Home),
			Agents:    rules.AgentsPath(e.Home),
			Loops:     rules.LoopsPath(e.Home),
			Overrides: overridesPath,
		},
	}
	if f.flag("json") {
		return writeJSON(out, v)
	}
	fmt.Fprintf(out, "explore: %s\n", v.Explore)
	fmt.Fprintf(out, "test: %s\n", firstOf(v.Test, "none"))
	fmt.Fprintf(out, "config: %s\n", v.Files.Config)
	fmt.Fprintf(out, "models file: %s\n", v.Files.Models)
	fmt.Fprintf(out, "agents file: %s\n", v.Files.Agents)
	fmt.Fprintf(out, "vault: %s\n", vaultSetting(e.Home))
	fmt.Fprintf(out, "%s: %s\n", rules.DefaultRole, choiceText(file.Default))
	for _, role := range v.ModelRoles {
		fmt.Fprintf(out, "%s: %s\n", role, choiceText(file.For(role)))
	}
	fmt.Fprintf(out, "loops file: %s\n", v.Files.Loops)
	for _, key := range v.LoopKeys {
		fmt.Fprintf(out, "%s: %d\n", key, v.Loops[key])
	}
	return nil
}
