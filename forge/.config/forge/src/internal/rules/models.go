package rules

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// ModelsFileName is the file of the forge home that names the model and the effort of each role. It holds for
// every run on the machine.
const ModelsFileName = "models.json"

// ChatRole is the role name of `forge chat` in the models file. It is no agent role: it has a value only when the
// user wrote one, and the default of the file never applies to it.
const ChatRole = "chat"

// DefaultRole is the name of the default row for `forge models set`.
const DefaultRole = "default"

// efforts are the effort levels that the claude CLI takes with --effort.
var efforts = []string{"low", "medium", "high", "xhigh", "max"}

// modelName matches a model alias or a full model name, as forge passes it to claude --model.
var modelName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.\-]*$`)

// ModelChoice is the model and the effort of one role. An empty field means that the role takes the default of
// the file. An empty effort in the result of ModelsFile.For means that forge sends no --effort.
type ModelChoice struct {
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
}

// ModelsFile is models.json: the default choice, and the choice of each role that has its own.
type ModelsFile struct {
	Default ModelChoice            `json:"default"`
	Roles   map[string]ModelChoice `json:"roles"`
}

// Efforts returns the effort levels that the models file can name.
func Efforts() []string { return slices.Clone(efforts) }

// ValidEffort reports whether the text is an effort level of the claude CLI.
func ValidEffort(effort string) bool { return slices.Contains(efforts, effort) }

// ValidModelName reports whether the text can be a model name: letters, digits, dots, and dashes.
func ValidModelName(name string) bool { return modelName.MatchString(name) }

// agentRoles returns the roles of the forge agents. Each one has a model in the models file, its own or the default.
func agentRoles() []string {
	return []string{"questions", "fact", "explore", "spec", "model", "audit", "laws", "pbt", "proof", "proof-retry", "plan", "code", "fix", "review", "commit", "coordinator"}
}

// ModelRoles returns the role names that the models file can have: the agent roles, then the chat.
func ModelRoles() []string {
	return append(agentRoles(), ChatRole)
}

// ModelsPath returns the path of the models file of a forge home.
func ModelsPath(home string) string { return filepath.Join(home, ModelsFileName) }

// ReadModels reads and checks the models file of a forge home. A file that is missing, that is no JSON, that has
// no default model, or that has an unknown role, a bad model name, or a bad effort is an error: an agent must
// never start on a model that the user did not choose.
func ReadModels(home string) (ModelsFile, error) {
	path := ModelsPath(home)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return ModelsFile{}, fmt.Errorf("the models file %s is missing", path)
	}
	if err != nil {
		return ModelsFile{}, fmt.Errorf("read the models file: %w", err)
	}
	var file ModelsFile
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&file); err != nil {
		return ModelsFile{}, fmt.Errorf("the models file %s is not valid: %w", path, err)
	}
	if err := file.check(); err != nil {
		return ModelsFile{}, fmt.Errorf("the models file %s is not valid: %w", path, err)
	}
	return file, nil
}

// check reports the first fault of a models file.
func (f ModelsFile) check() error {
	if f.Default.Model == "" {
		return errors.New("default has no model")
	}
	if err := checkChoice(DefaultRole, f.Default); err != nil {
		return err
	}
	roles := ModelRoles()
	for _, role := range slices.Sorted(maps.Keys(f.Roles)) {
		if !slices.Contains(roles, role) {
			return fmt.Errorf("%q is no role (the roles are %s)", role, strings.Join(roles, ", "))
		}
		if err := checkChoice(role, f.Roles[role]); err != nil {
			return err
		}
	}
	return nil
}

// checkChoice checks the model name and the effort of one row.
func checkChoice(role string, c ModelChoice) error {
	if c.Model != "" && !ValidModelName(c.Model) {
		return fmt.Errorf("the model %q of %s is not a model name", c.Model, role)
	}
	if c.Effort != "" && !ValidEffort(c.Effort) {
		return fmt.Errorf("the effort %q of %s is not one of %s", c.Effort, role, strings.Join(efforts, ", "))
	}
	return nil
}

// FixRole is the role name of a fix node in the models file. A fix node reads the prompt of the code role, so a
// field that the fix row does not name comes from the code row.
const FixRole = "fix"

// ProofRetryRole is the role name in the models file of a proof node from its second try on. Such a node reads the
// prompt of the proof role, so a field that the proof-retry row does not name comes from the proof row.
const ProofRetryRole = "proof-retry"

// baseRole returns the role whose row fills the fields that the row of role does not name, before the default does.
// It returns "" for a role that takes such a field from the default at once.
func baseRole(role string) string {
	switch role {
	case FixRole:
		return "code"
	case ProofRetryRole:
		return "proof"
	}
	return ""
}

// For returns the model and the effort of an agent role: its own value, else the default of the file. A field
// that the row of a fix node or of a proof retry does not name comes from the row of its base role first. The chat
// is no agent: it gets only its own value, and an empty choice when the file has none.
func (f ModelsFile) For(role string) ModelChoice {
	own := f.Roles[role]
	if role == ChatRole {
		return own
	}
	if base := baseRole(role); base != "" {
		own = fillChoice(own, f.Roles[base])
	}
	return fillChoice(own, f.Default)
}

// ModelFor returns the model and the effort of one role from the models file of a forge home.
func ModelFor(home, role string) (ModelChoice, error) {
	file, err := ReadModels(home)
	if err != nil {
		return ModelChoice{}, err
	}
	return file.For(role), nil
}

// Models returns the model and the effort of every agent role, from the models file of a forge home.
func Models(home string) (map[string]ModelChoice, error) {
	file, err := ReadModels(home)
	if err != nil {
		return nil, err
	}
	out := make(map[string]ModelChoice)
	for _, role := range agentRoles() {
		out[role] = file.For(role)
	}
	return out, nil
}

// SetModel changes one row of the models file and writes the file. role is an agent role, the chat, or "default".
// model and effort are the new values. An empty value leaves the field as it is. The word "default" removes the
// field: the role then takes the default of the file, and the default row then names no effort, so forge sends
// none. The default row always keeps a model.
func SetModel(home, role, model, effort string) (ModelsFile, error) {
	file, err := ReadModels(home)
	if err != nil {
		return ModelsFile{}, err
	}
	if role != DefaultRole && !slices.Contains(ModelRoles(), role) {
		return ModelsFile{}, fmt.Errorf("%q is no role (the roles are %s, and %s)", role, strings.Join(ModelRoles(), ", "), DefaultRole)
	}
	row := file.Default
	if role != DefaultRole {
		row = file.Roles[role]
	}
	switch {
	case model == "":
	case model == DefaultRole && role == DefaultRole:
		return ModelsFile{}, errors.New("the default row must name a model")
	case model == DefaultRole:
		row.Model = ""
	default:
		row.Model = model
	}
	switch effort {
	case "":
	case DefaultRole:
		row.Effort = ""
	default:
		row.Effort = effort
	}
	if err := checkChoice(role, row); err != nil {
		return ModelsFile{}, err
	}
	if role == DefaultRole {
		file.Default = row
	} else {
		if file.Roles == nil {
			file.Roles = map[string]ModelChoice{}
		}
		// A row with no value of its own is not written: the role takes the default.
		if row == (ModelChoice{}) {
			delete(file.Roles, role)
		} else {
			file.Roles[role] = row
		}
	}
	return file, writeModels(home, file)
}

// writeModels writes the models file through a temp file, so a reader never sees half a file.
func writeModels(home string, file ModelsFile) error {
	if file.Roles == nil {
		file.Roles = map[string]ModelChoice{}
	}
	data, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return fmt.Errorf("encode the models file: %w", err)
	}
	path := ModelsPath(home)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return fmt.Errorf("write the models file: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("write the models file: %w", err)
	}
	return nil
}
