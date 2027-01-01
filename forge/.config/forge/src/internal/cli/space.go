package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
)

// spaceLabel is the hc label that holds the id of the herdr-app space of a terminal.
const spaceLabel = "herdr.space"

// spaceRe is the form of a space id. Forge uses the id as a folder name.
var spaceRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

// currentSpace returns the id of the herdr-app space of the terminal that runs forge, or "" when it has none.
func (e Env) currentSpace() string {
	own := e.env("HC_TERMINAL_ID")
	if own == "" {
		return ""
	}
	info, err := e.Hc.Get(own)
	if err != nil {
		return ""
	}
	return info.Labels[spaceLabel]
}

// sidebarSpaces returns the space that the sidebar of herdr-app shows each run in, by run folder. The forge-runs mod
// writes the list. It is nil when the list cannot be read: a run then has only its saved space.
func (e Env) sidebarSpaces() map[string]string {
	file := e.env("FORGE_HERDR_SHARED")
	if file == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil
		}
		file = filepath.Join(home, ".config", "herdr-app", "shared.json")
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	var shared struct {
		Runs []struct {
			Dir   string `json:"dir"`
			Space string `json:"space"`
		} `json:"forge.runs"`
	}
	if err := json.Unmarshal(data, &shared); err != nil {
		return nil
	}
	spaces := make(map[string]string, len(shared.Runs))
	for _, r := range shared.Runs {
		spaces[r.Dir] = r.Space
	}
	return spaces
}

// spaceOf returns the space of a run: the one that the sidebar shows it in, else the saved one. The sidebar takes the
// saved space first too. It shows a run in another space only when the run has no saved space, or when that
// space is closed.
func spaceOf(dir, saved string, sidebar map[string]string) string {
	if s := sidebar[dir]; s != "" {
		return s
	}
	return saved
}
