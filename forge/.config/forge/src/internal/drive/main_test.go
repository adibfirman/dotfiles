package drive

import (
	"os"
	"testing"
)

// TestMain points the slot folder of the queue at a temp folder, so no driver test writes to the real slot log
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
