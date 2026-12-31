package drive

import (
	"path/filepath"
	"strings"
	"testing"

	"forge/internal/bendx"
	"forge/internal/store"
)

// bigModel has the def of the law and 3 defs that no law uses: a reader of the code, its helper, and an operation that
// gets a conformance table.
const bigModel = testModel + `
def badge(s) -> Bool:
  badge_text(s)

def badge_text(s) -> Bool:
  Nat.is_ge(s.row, 2n)

def flip(b: Bool) -> Bool:
  Bool.not(b)
`

const bigModelMap = "## Defs\n- draft_keeps | model\n- badge | README.md:1\n- badge_text | model\n- flip | README.md:1\n\n## States\n\n## Left out\n"

// toCheckedLaws brings a run to the point where the laws check runs on this model, with one law.
func (e *env) toCheckedLaws(model, mapText string) {
	e.t.Helper()
	e.toExplore()
	e.writeSpec(specText)
	e.writeModel(model, mapText)
	if problem := checkModelNow(e); problem != "" {
		e.t.Fatalf("model check: %q", problem)
	}
	e.noApprove = true
	e.writeLaws(oneLawText, "draft-keeps-row")
}

// modelAndMap returns the model and its map.
func (e *env) modelAndMap() (string, string) {
	e.t.Helper()
	return readFile(e.t, filepath.Join(e.run.LawsDir(), "MODEL.bend")), readFile(e.t, modelMapPath(e.run))
}

// TestTheProgramTakesUnusedDefsOutOfTheModel checks a first laws run: the defs that no law uses leave the model and get
// a line in the map, the def with a table stays, and neither the audit nor the check of the model runs again for it.
func TestTheProgramTakesUnusedDefsOutOfTheModel(t *testing.T) {
	e := newEnv(t, "auto")
	e.toCheckedLaws(bigModel, bigModelMap)
	r := e.latest()
	hash, err := modelHash(e.run, r)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(auditRecordPath(e.run), auditRecord{Model: hash}); err != nil {
		t.Fatal(err)
	}
	if problem := checkLawsNow(e); problem != "" {
		t.Fatalf("laws check: %q", problem)
	}
	model, mapText := e.modelAndMap()
	if want := testModel + "\ndef flip(b: Bool) -> Bool:\n  Bool.not(b)\n"; model != want {
		t.Errorf("model:\n%s\nwant:\n%s", model, want)
	}
	if want := "## Left out\n- badge | README.md:1 | unused: no law uses it"; !strings.Contains(mapText, want) || strings.Contains(mapText, "badge_text") {
		t.Errorf("the map must name badge as unused and not its helper:\n%s", mapText)
	}
	if ok, err := auditUpToDate(e.run, r); err != nil || !ok {
		t.Errorf("the audit is not up to date after the change of the program: %v", err)
	}
	// The next check of the same laws must not take the change of the program for a change of the laws agent.
	if problem := checkLawsNow(e); problem != "" {
		t.Errorf("a second laws check: %q", problem)
	}
}

// TestTheModelStaysWhenAnotherModelCostsProofs checks a model that the user approved a law with, or that a law is proved
// with: it stays as it is, because the hash of the model is in both records.
func TestTheModelStaysWhenAnotherModelCostsProofs(t *testing.T) {
	records := map[string]func(e *env, h bendx.Hash) error{
		"approved": func(e *env, h bendx.Hash) error {
			return store.SaveApproved(e.run, map[string]store.Approved{"draft-keeps-row": {Model: h.Model, Laws: h.Laws}})
		},
		"proved": func(e *env, h bendx.Hash) error {
			return store.SaveProved(e.run, map[string]store.Proved{"draft-keeps-row": {Model: h.Model, Laws: h.Laws}})
		},
	}
	for name, record := range records {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, "auto")
			e.toCheckedLaws(bigModel, bigModelMap)
			h, err := bendx.Hashes(e.run.LawsDir(), "draft-keeps-row")
			if err != nil {
				t.Fatal(err)
			}
			if err := record(e, h); err != nil {
				t.Fatal(err)
			}
			if problem := checkLawsNow(e); problem != "" {
				t.Fatalf("laws check: %q", problem)
			}
			if model, mapText := e.modelAndMap(); model != bigModel || mapText != bigModelMap {
				t.Errorf("the model or its map changed:\n%s\n%s", model, mapText)
			}
		})
	}
}

// TestTheModelStaysWhenBendRefusesTheSmallerOne checks that a def which only Bend knows to be needed comes back, with
// the whole map, and that the laws try does not fail for it.
func TestTheModelStaysWhenBendRefusesTheSmallerOne(t *testing.T) {
	e := newEnv(t, "auto")
	e.toCheckedLaws(bigModel, bigModelMap)
	e.d.Bend.Exec = func(dir string, args ...string) (int, string) {
		if text, _ := readOptional(filepath.Join(e.run.LawsDir(), "MODEL.bend")); !strings.Contains(text, "def badge(") {
			return 1, "Error: badge is not defined"
		}
		return fakeBend(dir, args...)
	}
	if problem := checkLawsNow(e); problem != "" {
		t.Fatalf("laws check: %q", problem)
	}
	if model, mapText := e.modelAndMap(); model != bigModel || mapText != bigModelMap {
		t.Errorf("the model or its map did not come back:\n%s\n%s", model, mapText)
	}
}

// TestAModelWithNoLawStays checks a spec whose rules all have tests: with no law, no def of the model is called unused.
func TestAModelWithNoLawStays(t *testing.T) {
	e := newEnv(t, "auto")
	e.toCheckedLaws(bigModel, bigModelMap)
	e.writeLaws(noLawsText)
	if problem := checkLawsNow(e); problem != "" {
		t.Fatalf("laws check: %q", problem)
	}
	if model, mapText := e.modelAndMap(); model != bigModel || mapText != bigModelMap {
		t.Errorf("the model or its map changed:\n%s\n%s", model, mapText)
	}
}
