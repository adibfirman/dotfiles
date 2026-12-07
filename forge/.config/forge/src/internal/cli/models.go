package cli

import (
	"fmt"
	"io"
	"path/filepath"

	"forge/internal/rules"
)

// modelsUse is the usage line of forge models.
const modelsUse = "forge models | forge models set <role | default> [--model <name | default>] [--effort <level | default>]"

// cmdModels prints the model and the effort of each role, or changes one row of the models file. The file is
// <home>/models.json, and it holds for every run: a change applies from the next agent that starts.
func cmdModels(e Env, args []string, out io.Writer) error {
	if len(args) > 0 && args[0] == "set" {
		return e.modelsSet(args[1:], out)
	}
	f, err := parseArgs(args, nil, nil)
	if err != nil {
		return err
	}
	if len(f.pos) > 0 {
		return usagef("%s", modelsUse)
	}
	file, err := rules.ReadModels(e.Home)
	if err != nil {
		return refusef("%v", err)
	}
	fmt.Fprintf(out, "%s: %s\n", rules.DefaultRole, choiceText(file.Default))
	for _, role := range rules.ModelRoles() {
		fmt.Fprintf(out, "%s: %s\n", role, choiceText(file.For(role)))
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

// modelsSet changes the model, the effort, or both of one row. The word default as a value removes the value of
// the row. Only the user runs it: the file holds for every run, so an agent gets a refusal.
func (e Env) modelsSet(args []string, out io.Writer) error {
	f, err := parseArgs(args, []string{"model", "effort"}, nil)
	if err != nil {
		return err
	}
	model, effort := f.get("model"), f.get("effort")
	if len(f.pos) != 1 || (model == "" && effort == "") {
		return usagef("%s", modelsUse)
	}
	if node := e.env("FORGE_NODE"); node != "" && node != "drive" {
		return refusef("this command is for the user, not for an agent")
	}
	role := f.pos[0]
	file, err := rules.SetModel(e.Home, role, model, effort)
	if err != nil {
		return refusef("%v", err)
	}
	row := file.Default
	if role != rules.DefaultRole {
		row = file.Roles[role]
	}
	text := choiceText(row)
	if role != rules.DefaultRole && row == (rules.ModelChoice{}) {
		text = "the default of the file"
	}
	fmt.Fprintf(out, "%s: %s\n", role, text)
	return nil
}

// settingsView is the JSON of `forge settings --json`. The start dialog and the models dialog read these names.
type settingsView struct {
	Explore string `json:"explore"`
	// Models is the model and the effort of each agent role, with the default of the file filled in.
	Models map[string]rules.ModelChoice `json:"models"`
	// ModelsFile is the models file as it is written: the default row, and each row with a value of its own.
	ModelsFile rules.ModelsFile `json:"modelsFile"`
	// ModelRoles lists the rows of the models file in the order to show them: the agent roles, then the chat.
	ModelRoles []string `json:"modelRoles"`
	// Loops is every number of the loops file, by its name, with the default filled in.
	Loops map[string]int `json:"loops"`
	// LoopKeys lists the numbers of the loops file in the order to show them.
	LoopKeys []string `json:"loopKeys"`
	// Efforts lists the effort levels that a row can have.
	Efforts []string      `json:"efforts"`
	Test    string        `json:"test"`
	Files   settingsFiles `json:"files"`
}

// settingsFiles are the paths of the config files: the config of the project, and the models file and the loops file
// of the forge home.
type settingsFiles struct {
	Config string `json:"config"`
	Models string `json:"models"`
	Loops  string `json:"loops"`
}

// cmdSettings prints the explore default and the test command of a project, and the models and the loop limits of
// every run.
func cmdSettings(e Env, args []string, out io.Writer) error {
	f, err := parseArgs(args, []string{"main"}, []string{"json"})
	if err != nil {
		return err
	}
	main := e.mainOf(f.get("main"))
	cfg, err := readProjectConfig(main)
	if err != nil {
		return err
	}
	file, err := rules.ReadModels(e.Home)
	if err != nil {
		return refusef("%v", err)
	}
	models, err := rules.Models(e.Home)
	if err != nil {
		return refusef("%v", err)
	}
	if file.Roles == nil {
		file.Roles = map[string]rules.ModelChoice{}
	}
	loops, err := rules.ReadLoops(e.Home)
	if err != nil {
		return refusef("%v", err)
	}
	v := settingsView{
		Explore:    firstOf(cfg.Explore, "auto"),
		Models:     models,
		ModelsFile: file,
		ModelRoles: rules.ModelRoles(),
		Loops:      loops.Values(),
		LoopKeys:   rules.LoopKeys(),
		Efforts:    rules.Efforts(),
		Test:       cfg.Test,
		Files: settingsFiles{
			Config: filepath.Join(main, ".forge", "config.json"),
			Models: rules.ModelsPath(e.Home),
			Loops:  rules.LoopsPath(e.Home),
		},
	}
	if f.flag("json") {
		return writeJSON(out, v)
	}
	fmt.Fprintf(out, "explore: %s\n", v.Explore)
	fmt.Fprintf(out, "test: %s\n", firstOf(v.Test, "none"))
	fmt.Fprintf(out, "config: %s\n", v.Files.Config)
	fmt.Fprintf(out, "models file: %s\n", v.Files.Models)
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
