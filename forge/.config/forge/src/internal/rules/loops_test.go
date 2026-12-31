package rules

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeLoopsText writes the loops file of a forge home.
func writeLoopsText(t *testing.T, home, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(home, LoopsFileName), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestReadLoopsFillsTheDefaults checks that a missing file gives the default limits, and that a file with one
// number keeps the default of every other number.
func TestReadLoopsFillsTheDefaults(t *testing.T) {
	home := t.TempDir()
	got, err := ReadLoops(home)
	if err != nil || got != DefaultLoops() {
		t.Fatalf("missing file = %+v, %v, want the defaults", got, err)
	}
	writeLoopsText(t, home, `{"proof":{"timeLimitMinutes":12}}`)
	want := DefaultLoops()
	want.Proof.TimeLimitMinutes = 12
	got, err = ReadLoops(home)
	if err != nil || got != want {
		t.Fatalf("file with one number = %+v, %v, want %+v", got, err, want)
	}
}

// TestReadLoopsRefusesAFileWithAFault checks each fault of the loops file: a number below 1, a number above the
// highest value, an unknown key, and text that is no JSON.
func TestReadLoopsRefusesAFileWithAFault(t *testing.T) {
	for _, c := range []struct{ text, want string }{
		{`{"proof":{"timeLimitMinutes":0}}`, "proof.timeLimitMinutes is 0"},
		{`{"pbt":{"runs":100001}}`, "pbt.runs is 100001"},
		{`{"proof":{"pbtMinRuns":1000}}`, "unknown field"},
		{`{"parallel":1001}`, "parallel is 1001"},
		{`{"proof":{"minutes":8}}`, "unknown field"},
		{`{`, "is not valid"},
	} {
		home := t.TempDir()
		writeLoopsText(t, home, c.text)
		if _, err := ReadLoops(home); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("ReadLoops of %s: error %v, want %q", c.text, err, c.want)
		}
	}
}

// TestSetLoopWritesOneNumber checks that SetLoop writes the number and keeps the others, and that an unknown name
// or a number out of range changes nothing.
func TestSetLoopWritesOneNumber(t *testing.T) {
	home := t.TempDir()
	if _, err := SetLoop(home, "audit.rounds", 3); err != nil {
		t.Fatal(err)
	}
	want := DefaultLoops()
	want.Audit.Rounds = 3
	got, err := ReadLoops(home)
	if err != nil || got != want {
		t.Fatalf("after the set = %+v, %v, want %+v", got, err, want)
	}
	if v, ok := got.Value("audit.rounds"); !ok || v != 3 {
		t.Fatalf("Value(audit.rounds) = %d, %v, want 3", v, ok)
	}
	if _, err := SetLoop(home, "pbt.runs", 2500); err != nil {
		t.Fatalf("SetLoop(pbt.runs, 2500): %v", err)
	}
	want.PBT.Runs = 2500
	got, err = ReadLoops(home)
	if err != nil || got != want {
		t.Fatalf("after pbt.runs set = %+v, %v, want %+v", got, err, want)
	}
	before, _ := os.ReadFile(LoopsPath(home))
	for _, c := range []struct {
		name  string
		value int
		want  string
	}{
		{"audit.round", 3, `"audit.round" is no loop limit`},
		{"parallel", 0, "parallel is 0"},
	} {
		if _, err := SetLoop(home, c.name, c.value); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("SetLoop(%s, %d): error %v, want %q", c.name, c.value, err, c.want)
		}
	}
	if after, _ := os.ReadFile(LoopsPath(home)); string(after) != string(before) {
		t.Fatalf("a refused set changed the file:\n%s", after)
	}
}

// TestReadLoopsRefusesTextAfterTheObject checks that a loops file with text after its JSON object is an error, and
// that white space after the object is not.
func TestReadLoopsRefusesTextAfterTheObject(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, LoopsFileName)
	if err := os.WriteFile(path, []byte("{\"parallel\":2} junk\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadLoops(home); err == nil || !strings.Contains(err.Error(), "it has text after the JSON object") {
		t.Fatalf("ReadLoops error = %v, want the text after the object", err)
	}
	if err := os.WriteFile(path, []byte("{\"parallel\":2}\n\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadLoops(home); err != nil || got.Parallel != 2 {
		t.Fatalf("ReadLoops = %+v, %v with white space after the object, want parallel 2", got, err)
	}
}
