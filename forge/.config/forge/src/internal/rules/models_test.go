package rules

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// modelsHome returns a forge home whose models file has the text.
func modelsHome(t *testing.T, text string) string {
	t.Helper()
	home := t.TempDir()
	writeFile(t, filepath.Join(home, ModelsFileName), text)
	return home
}

// TestModelForTakesTheRoleValueThenTheDefault checks how a role gets its model and its effort: its own value wins,
// field by field, and the default of the file fills the rest. A file with no effort gives none, so forge sends no
// --effort. The chat is no agent: the default never applies to it.
func TestModelForTakesTheRoleValueThenTheDefault(t *testing.T) {
	t.Parallel()
	home := modelsHome(t, `{"default":{"model":"sonnet","effort":"medium"},"roles":{"explore":{"model":"opus"},"proof":{"effort":"low"},"plan":{"model":"haiku","effort":"max"},"chat":{"model":"fable"}}}`)
	for role, want := range map[string]ModelChoice{
		"explore": {Model: "opus", Effort: "medium"},
		"proof":   {Model: "sonnet", Effort: "low"},
		"plan":    {Model: "haiku", Effort: "max"},
		"commit":  {Model: "sonnet", Effort: "medium"},
		"chat":    {Model: "fable"},
	} {
		got, err := ModelFor(home, role)
		if err != nil || got != want {
			t.Errorf("ModelFor(%s) = %+v, %v, want %+v", role, got, err, want)
		}
	}
	bare := modelsHome(t, `{"default":{"model":"sonnet"}}`)
	if got, err := ModelFor(bare, "plan"); err != nil || got != (ModelChoice{Model: "sonnet"}) {
		t.Errorf("ModelFor(plan) with no effort in the file = %+v, %v, want sonnet and no effort", got, err)
	}
	if got, err := ModelFor(bare, ChatRole); err != nil || got != (ModelChoice{}) {
		t.Errorf("ModelFor(chat) with no chat row = %+v, %v, want an empty choice", got, err)
	}
}

// TestModelForAFixNodeTakesTheFixRowThenTheCodeRow checks the row of a fix node. A fix node reads the prompt of the
// code role, so a field that the fix row does not name comes from the code row, and then from the default.
func TestModelForAFixNodeTakesTheFixRowThenTheCodeRow(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		file string
		want ModelChoice
	}{
		{name: "no fix row and no code row gives the default", file: `{"default":{"model":"haiku","effort":"medium"}}`, want: ModelChoice{Model: "haiku", Effort: "medium"}},
		{name: "no fix row gives the code row", file: `{"default":{"model":"haiku","effort":"medium"},"roles":{"code":{"model":"sonnet","effort":"low"}}}`, want: ModelChoice{Model: "sonnet", Effort: "low"}},
		{name: "the fix row wins over the code row", file: `{"default":{"model":"haiku"},"roles":{"code":{"model":"sonnet","effort":"low"},"fix":{"model":"opus","effort":"high"}}}`, want: ModelChoice{Model: "opus", Effort: "high"}},
		{name: "a fix row with only a model takes the effort of the code row", file: `{"default":{"model":"haiku","effort":"medium"},"roles":{"code":{"effort":"low"},"fix":{"model":"opus"}}}`, want: ModelChoice{Model: "opus", Effort: "low"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := ModelFor(modelsHome(t, tt.file), FixRole)
			if err != nil || got != tt.want {
				t.Fatalf("ModelFor(fix) = %+v, %v, want %+v", got, err, tt.want)
			}
		})
	}
}

// TestModelForAProofRetryTakesItsRowThenTheProofRow checks the row of a proof node from its second try on. A field
// that the proof-retry row does not name comes from the proof row, and then from the default.
func TestModelForAProofRetryTakesItsRowThenTheProofRow(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		file string
		want ModelChoice
	}{
		{name: "no row of both gives the default", file: `{"default":{"model":"haiku","effort":"medium"}}`, want: ModelChoice{Model: "haiku", Effort: "medium"}},
		{name: "no proof-retry row gives the proof row", file: `{"default":{"model":"haiku","effort":"medium"},"roles":{"proof":{"model":"sonnet","effort":"low"}}}`, want: ModelChoice{Model: "sonnet", Effort: "low"}},
		{name: "a row with only a model takes the effort of the proof row", file: `{"default":{"model":"haiku","effort":"medium"},"roles":{"proof":{"effort":"high"},"proof-retry":{"model":"opus"}}}`, want: ModelChoice{Model: "opus", Effort: "high"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := ModelFor(modelsHome(t, tt.file), ProofRetryRole)
			if err != nil || got != tt.want {
				t.Fatalf("ModelFor(proof-retry) = %+v, %v, want %+v", got, err, tt.want)
			}
		})
	}
}

// TestModelsListsEveryAgentRole checks that each agent role has a model, and that the chat is no agent role.
func TestModelsListsEveryAgentRole(t *testing.T) {
	t.Parallel()
	got, err := Models(modelsHome(t, `{"default":{"model":"sonnet"},"roles":{"questions":{"model":"opus"},"chat":{"model":"fable"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 16 || got["questions"].Model != "opus" || got["fact"].Model != "sonnet" || got["spec"].Model != "sonnet" || got["audit"].Model != "sonnet" || got["coordinator"].Model != "sonnet" {
		t.Errorf("Models = %+v, want the 16 agent roles, with questions on opus and audit on the default", got)
	}
	if _, ok := got[ChatRole]; ok {
		t.Errorf("Models has the chat, which is no agent role")
	}
}

// TestReadModelsRefusesABadFile checks each fault of a models file. An agent never starts on a file with a fault.
func TestReadModelsRefusesABadFile(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ text, want string }{
		"no JSON":             {`- default: sonnet`, "is not valid"},
		"no default model":    {`{"default":{"effort":"low"}}`, "default has no model"},
		"a bad effort":        {`{"default":{"model":"sonnet","effort":"huge"}}`, `the effort "huge" of default`},
		"a bad role effort":   {`{"default":{"model":"sonnet"},"roles":{"plan":{"effort":"fast"}}}`, `the effort "fast" of plan`},
		"a bad model name":    {`{"default":{"model":"sonnet --dangerously-skip-permissions"}}`, "is not a model name"},
		"a model like a flag": {`{"default":{"model":"sonnet"},"roles":{"plan":{"model":"--help"}}}`, "is not a model name"},
		"an unknown role":     {`{"default":{"model":"sonnet"},"roles":{"plann":{"model":"opus"}}}`, `"plann" is no role`},
		"an unknown field":    {`{"default":{"model":"sonnet"},"role":{}}`, "is not valid"},
	} {
		if _, err := ReadModels(modelsHome(t, c.text)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: ReadModels error = %v, want %q", name, err, c.want)
		}
	}
	if _, err := ReadModels(t.TempDir()); err == nil || !strings.Contains(err.Error(), "is missing") {
		t.Errorf("ReadModels with no file = %v, want the missing file", err)
	}
}

// TestSetModelChangesOneRow checks the write of one row: a new value, an untouched field, the word default that
// removes a value, and a row with no value of its own, which leaves the file. The default row keeps its model.
func TestSetModelChangesOneRow(t *testing.T) {
	t.Parallel()
	home := modelsHome(t, `{"default":{"model":"sonnet","effort":"medium"},"roles":{"plan":{"model":"opus"}}}`)
	set := func(role, model, effort string) ModelsFile {
		t.Helper()
		file, err := SetModel(home, role, model, effort)
		if err != nil {
			t.Fatalf("SetModel(%s, %q, %q): %v", role, model, effort, err)
		}
		again, err := ReadModels(home)
		if err != nil || again.Default != file.Default || len(again.Roles) != len(file.Roles) {
			t.Fatalf("the file on disk = %+v, %v, want what SetModel returned: %+v", again, err, file)
		}
		return again
	}
	if got := set("plan", "", "high").Roles["plan"]; got != (ModelChoice{Model: "opus", Effort: "high"}) {
		t.Errorf("plan after an effort = %+v, want opus and high: the model stays", got)
	}
	if got := set("plan", "default", "").Roles["plan"]; got != (ModelChoice{Effort: "high"}) {
		t.Errorf("plan after model default = %+v, want only the effort", got)
	}
	if file := set("plan", "", "default"); len(file.Roles) != 0 {
		t.Errorf("roles = %+v, want none: a row with no value of its own leaves the file", file.Roles)
	}
	if got := set("chat", "fable", "").Roles["chat"]; got != (ModelChoice{Model: "fable"}) {
		t.Errorf("chat = %+v, want fable", got)
	}
	if got := set("default", "haiku", "default").Default; got != (ModelChoice{Model: "haiku"}) {
		t.Errorf("default = %+v, want haiku and no effort", got)
	}

	before, _ := os.ReadFile(ModelsPath(home))
	for name, c := range map[string]struct{ role, model, effort, want string }{
		"the default row with no model": {"default", "default", "", "the default row must name a model"},
		"an unknown role":               {"plann", "opus", "", `"plann" is no role`},
		"a bad effort":                  {"plan", "", "huge", `the effort "huge" of plan`},
		"a bad model name":              {"plan", "--help", "", "is not a model name"},
	} {
		if _, err := SetModel(home, c.role, c.model, c.effort); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: SetModel error = %v, want %q", name, err, c.want)
		}
	}
	if after, _ := os.ReadFile(ModelsPath(home)); string(after) != string(before) {
		t.Errorf("a refused SetModel changed the file:\n%s", after)
	}
}

// TestTheModelsFileOfTheForgeHomeIsValid checks the real file that forge ships: it must read, and each agent role
// must get a model from it.
func TestTheModelsFileOfTheForgeHomeIsValid(t *testing.T) {
	t.Parallel()
	home, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	models, err := Models(home)
	if err != nil {
		t.Fatalf("the models file of %s: %v", home, err)
	}
	for role, c := range models {
		if c.Model == "" {
			t.Errorf("role %s has no model", role)
		}
	}
}
