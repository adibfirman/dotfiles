package gitx

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"forge/internal/slot"
)

// TestMain points the slot folder of the queue at a temp folder, so no gitx test writes to the real slot log
// or waits behind a real job. A test can still set its own folder with t.Setenv.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "forge-slots-")
	if err != nil {
		panic(err)
	}
	_ = os.Setenv("FORGE_SLOT_DIR", dir)
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// TestRunCommandHoldsTheGivenClass checks that RunCommand takes a slot of the class it gets.
func TestRunCommandHoldsTheGivenClass(t *testing.T) {
	slots := filepath.Join(t.TempDir(), "slots")
	t.Setenv("FORGE_SLOT_DIR", slots)
	t.Setenv("FORGE_SLOT_HELD", "")
	t.Setenv("FORGE_SLOT", "")
	out := filepath.Join(t.TempDir(), "out.txt")
	cmd := `grep -q '"class":"heavy"' "$FORGE_SLOT_DIR"/run-*.json`
	ok, err := RunCommand(t.TempDir(), cmd, os.Getenv("PATH"), out, time.Minute, slot.ClassHeavy, "forge setup: test")
	if err != nil || !ok {
		data, _ := os.ReadFile(out)
		t.Fatalf("RunCommand = %v, %v, want ok; output:\n%s", ok, err, data)
	}
}
