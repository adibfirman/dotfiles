package rules

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// LoopsFileName is the file of the forge home that holds the limits of the loops. It holds for every run on the
// machine.
const LoopsFileName = "loops.json"

// maxLoopValue is the highest value that one number of the loops file can have.
const maxLoopValue = 1000

// LoopsFile is loops.json: how many times each loop of a round can repeat, how long one proof try can run, and
// how many parallel agents run at once.
type LoopsFile struct {
	Explore     ExploreLoops     `json:"explore"`
	Audit       AuditLoops       `json:"audit"`
	PBT         PBTLoops         `json:"pbt"`
	Proof       ProofLoops       `json:"proof"`
	Plan        PlanLoops        `json:"plan"`
	Conformance ConformanceLoops `json:"conformance"`
	Fix         FixLoops         `json:"fix"`
	Review      ReviewLoops      `json:"review"`
	Coordinator CoordinatorLoops `json:"coordinator"`
	// Parallel is how many parallel agent nodes (random tests, proofs, fact searches, code tasks) run at once.
	Parallel int `json:"parallel"`
}

// ExploreLoops holds the limits of the explore step.
type ExploreLoops struct {
	// FactRounds is how many fact rounds one round can have.
	FactRounds int `json:"factRounds"`
}

// AuditLoops holds the limits of the audit of the model.
type AuditLoops struct {
	// Rounds is how many times the audit can send the model back in one round.
	Rounds int `json:"rounds"`
}

// PBTLoops holds the limits of the property-based test (PBT) of one law.
type PBTLoops struct {
	// Runs is how many random inputs a test must try.
	Runs int `json:"runs"`
	// MinHits is how many of these inputs must reach the condition of the law.
	MinHits int `json:"minHits"`
	// Repairs is how many times the agent of a weak test can repair it. After that the user decides.
	Repairs int `json:"repairs"`
}

// ProofLoops holds the limits of one proof node.
type ProofLoops struct {
	// UnverifiedTries is how many UNVERIFIED results a proof can have. The result that reaches it makes a proof gap.
	UnverifiedTries int `json:"unverifiedTries"`
	// TimeLimitMinutes is how long one try of a proof agent can run.
	TimeLimitMinutes int `json:"timeLimitMinutes"`
}

// PlanLoops holds the limits of the plan node.
type PlanLoops struct {
	// ProveReturns is how many times the plan node of a round that started at plan can send the round back to the
	// model and the laws. The next ask stops the round for the user.
	ProveReturns int `json:"proveReturns"`
}

// ReviewLoops holds the limits of the review node.
type ReviewLoops struct {
	// ProveReturns is how many times a mismatch of the review can run the model and the laws again in one round.
	// The next mismatch goes to the coordinator, and can stop the round.
	ProveReturns int `json:"proveReturns"`
}

// ConformanceLoops holds the limits of the repair of a conformance test.
type ConformanceLoops struct {
	// Repairs is how many times one round can repair the code of a conformance test that a fix for failing tests
	// names as wrong. The next such result stops the round for the user.
	Repairs int `json:"repairs"`
}

// FixLoops holds the limits of the fix of a failure that the program found.
type FixLoops struct {
	// Tries is how many times a fix agent can work on failing tests, and on failing checks, in one round. After that the
	// coordinator decides.
	Tries int `json:"tries"`
}

// CoordinatorLoops holds the limits of the coordinator.
type CoordinatorLoops struct {
	// SendBacks is how many times the coordinator can send one cause of a stop back in a round.
	SendBacks int `json:"sendBacks"`
}

// maxPBTRuns is the highest value allowed for pbt.runs and pbt.minHits.
const maxPBTRuns = 100000

// loopKey is one number of the loops file: its name for `forge loops set`, its upper bound (0 uses maxLoopValue),
// and its place in the file.
type loopKey struct {
	name string
	max  int
	at   func(*LoopsFile) *int
}

// loopKeys lists the numbers of the loops file, in the order to show them.
var loopKeys = []loopKey{
	{"explore.factRounds", 0, func(f *LoopsFile) *int { return &f.Explore.FactRounds }},
	{"audit.rounds", 0, func(f *LoopsFile) *int { return &f.Audit.Rounds }},
	{"pbt.runs", maxPBTRuns, func(f *LoopsFile) *int { return &f.PBT.Runs }},
	{"pbt.minHits", maxPBTRuns, func(f *LoopsFile) *int { return &f.PBT.MinHits }},
	{"pbt.repairs", 0, func(f *LoopsFile) *int { return &f.PBT.Repairs }},
	{"proof.unverifiedTries", 0, func(f *LoopsFile) *int { return &f.Proof.UnverifiedTries }},
	{"proof.timeLimitMinutes", 0, func(f *LoopsFile) *int { return &f.Proof.TimeLimitMinutes }},
	{"plan.proveReturns", 0, func(f *LoopsFile) *int { return &f.Plan.ProveReturns }},
	{"conformance.repairs", 0, func(f *LoopsFile) *int { return &f.Conformance.Repairs }},
	{"fix.tries", 0, func(f *LoopsFile) *int { return &f.Fix.Tries }},
	{"review.proveReturns", 0, func(f *LoopsFile) *int { return &f.Review.ProveReturns }},
	{"coordinator.sendBacks", 0, func(f *LoopsFile) *int { return &f.Coordinator.SendBacks }},
	{"parallel", 0, func(f *LoopsFile) *int { return &f.Parallel }},
}

// DefaultLoops returns the limits that hold when the loops file is missing, or when it does not name a number.
func DefaultLoops() LoopsFile {
	return LoopsFile{
		Explore:     ExploreLoops{FactRounds: 2},
		Audit:       AuditLoops{Rounds: 2},
		PBT:         PBTLoops{Runs: 20000, MinHits: 100, Repairs: 2},
		Proof:       ProofLoops{UnverifiedTries: 2, TimeLimitMinutes: 8},
		Plan:        PlanLoops{ProveReturns: 1},
		Conformance: ConformanceLoops{Repairs: 2},
		Fix:         FixLoops{Tries: 2},
		Review:      ReviewLoops{ProveReturns: 1},
		Coordinator: CoordinatorLoops{SendBacks: 2},
		Parallel:    4,
	}
}

// LoopKeys returns the names of the numbers of the loops file, in the order to show them.
func LoopKeys() []string {
	out := make([]string, 0, len(loopKeys))
	for _, k := range loopKeys {
		out = append(out, k.name)
	}
	return out
}

// LoopsPath returns the path of the loops file of a forge home.
func LoopsPath(home string) string { return filepath.Join(home, LoopsFileName) }

// ReadLoops reads and checks the loops file of a forge home. A missing file gives the default limits, and a number
// that the file does not name keeps its default. A file that is no JSON, that has an unknown key, or that has a
// number out of range is an error.
func ReadLoops(home string) (LoopsFile, error) {
	path := LoopsPath(home)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return DefaultLoops(), nil
	}
	if err != nil {
		return LoopsFile{}, fmt.Errorf("read the loops file: %w", err)
	}
	file := DefaultLoops()
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&file); err != nil {
		return LoopsFile{}, fmt.Errorf("the loops file %s is not valid: %w", path, err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return LoopsFile{}, fmt.Errorf("the loops file %s is not valid: it has text after the JSON object", path)
	}
	if err := file.check(); err != nil {
		return LoopsFile{}, fmt.Errorf("the loops file %s is not valid: %w", path, err)
	}
	return file, nil
}

// check reports the first number of a loops file that is out of range.
func (f LoopsFile) check() error {
	for _, k := range loopKeys {
		limit := maxLoopValue
		if k.max > 0 {
			limit = k.max
		}
		if v := *k.at(&f); v < 1 || v > limit {
			return fmt.Errorf("%s is %d, and it must be from 1 to %d", k.name, v, limit)
		}
	}
	return nil
}

// Value returns one number of the loops file by its name. The bool is false for a name that the file does not have.
func (f LoopsFile) Value(name string) (int, bool) {
	for _, k := range loopKeys {
		if k.name == name {
			return *k.at(&f), true
		}
	}
	return 0, false
}

// Values returns every number of the loops file by its name.
func (f LoopsFile) Values() map[string]int {
	out := make(map[string]int, len(loopKeys))
	for _, k := range loopKeys {
		out[k.name] = *k.at(&f)
	}
	return out
}

// SetLoop changes one number of the loops file and writes the file. A missing file is written with the default of
// every other number.
func SetLoop(home, name string, value int) (LoopsFile, error) {
	file, err := ReadLoops(home)
	if err != nil {
		return LoopsFile{}, err
	}
	found := false
	for _, k := range loopKeys {
		if k.name == name {
			*k.at(&file) = value
			found = true
		}
	}
	if !found {
		return LoopsFile{}, fmt.Errorf("%q is no loop limit (the limits are %s)", name, strings.Join(LoopKeys(), ", "))
	}
	if err := file.check(); err != nil {
		return LoopsFile{}, err
	}
	return file, writeLoops(home, file)
}

// writeLoops writes the loops file through a temp file, so a reader never sees half a file.
func writeLoops(home string, file LoopsFile) error {
	data, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return fmt.Errorf("encode the loops file: %w", err)
	}
	path := LoopsPath(home)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return fmt.Errorf("write the loops file: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("write the loops file: %w", err)
	}
	return nil
}
