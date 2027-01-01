package vault

import (
	"fmt"
	"slices"
	"strings"
)

const (
	// agentsDir is the folder of the vault with the files for the agents: the skills of other repos, the lessons of
	// each workspace, and the proposals. It holds no notes.
	agentsDir = "agents"
	// skillsList is the file that the sync writes next to the skills. A vault without it has no skills.
	skillsList = "skills/upstream.json"
)

// Lessons returns the lessons of a workspace, by the name of its folder. The text is empty when the workspace has
// none, and when the vault is off. It also proves that the agents can read their skills: a machine that does not
// answer, and a vault with no skills, are an error.
func Lessons(home string, remote Remote, workspace string) (string, error) {
	cfg, on, err := ReadConfig(home)
	if err != nil || !on || remote == nil {
		return "", err
	}
	root := agentsRoot(cfg)
	out, err := remote.Exec(cfg.Machine, "find", root, "-maxdepth", "2", "-type", "f")
	if err != nil {
		return "", err
	}
	files := strings.Split(strings.TrimSpace(out), "\n")
	if !slices.Contains(files, root+"/"+skillsList) {
		return "", fmt.Errorf("the vault has no skills: %s/%s is missing", root, skillsList)
	}
	file := root + "/lessons/" + workspace + ".md"
	if !slices.Contains(files, file) {
		return "", nil
	}
	return remote.Exec(cfg.Machine, "cat", file)
}

// Skill returns the text of SKILL.md of a skill in the vault. It is empty when the vault is off.
func Skill(home string, remote Remote, name string) (string, error) {
	cfg, on, err := ReadConfig(home)
	if err != nil || !on || remote == nil {
		return "", err
	}
	return remote.Exec(cfg.Machine, "cat", agentsRoot(cfg)+"/skills/"+name+"/SKILL.md")
}

// agentsRoot returns the folder for the agents on the machine of the vault.
func agentsRoot(cfg Config) string {
	return strings.TrimRight(cfg.Dir, "/") + "/" + agentsDir
}
