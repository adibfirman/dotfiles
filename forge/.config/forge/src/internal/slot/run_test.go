package slot

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeClock is a clock that moves only when the code sleeps.
type fakeClock struct{ now time.Time }

// Now returns the time of the fake clock.
func (c *fakeClock) Now() time.Time { return c.now }

// Sleep moves the fake clock forward.
func (c *fakeClock) Sleep(d time.Duration) { c.now = c.now.Add(d) }

// goodMachine is a probe result with plenty of room.
func goodMachine() (Machine, error) {
	return Machine{FreeMemMB: 12000, FreeDiskMB: 90000, Pressure: PressureNormal}, nil
}

// readEvents returns the events in the slot log of dir.
func readEvents(t *testing.T, dir string) []Event {
	t.Helper()
	data, err := os.ReadFile(LogPath(dir))
	if err != nil {
		t.Fatalf("read the log: %v", err)
	}
	var events []Event
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var e Event
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("log line %q: %v", line, err)
		}
		events = append(events, e)
	}
	return events
}

// TestRunRunsTheCommand checks that a job with room runs at once, gets FORGE_SLOT_HELD=1,
// returns the exit code of the command, and leaves no slot file.
func TestRunRunsTheCommand(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "slots")
	clock := &fakeClock{now: time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)}
	code, err := Run(RunInput{
		Dir: dir, Class: ClassMedium, Label: "pnpm test",
		Argv:  []string{"/bin/sh", "-c", `test "$FORGE_SLOT_HELD" = 1 && exit 3`},
		Env:   os.Environ(),
		Stdin: strings.NewReader(""), Stdout: &bytes.Buffer{}, Stderr: &bytes.Buffer{},
		Probe: goodMachine, Now: clock.Now, Sleep: clock.Sleep,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if code != 3 {
		t.Errorf("exit code = %d, want 3 (a missing FORGE_SLOT_HELD gives 1)", code)
	}
	events := readEvents(t, dir)
	if len(events) != 2 || events[0].Kind != EventAdmit || events[1].Kind != EventDone || events[1].Exit != 3 {
		t.Errorf("events = %+v, want admit, then done with exit 3", events)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*-*.json")); len(left) != 0 {
		t.Errorf("slot files left: %q", left)
	}
}

// TestRunGivesUpAfterMaxWait checks that a job with no room waits, gives up at MaxWait with exit 75,
// names the job it waits behind, and never runs the command.
func TestRunGivesUpAfterMaxWait(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "slots")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	clock := &fakeClock{now: time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)}
	holder, err := holdFile(dir, "run", Job{Class: ClassHeavy, Label: "pnpm install", Since: clock.now})
	if err != nil {
		t.Fatalf("holdFile: %v", err)
	}
	defer holder.release()
	marker := filepath.Join(t.TempDir(), "ran")
	var stderr bytes.Buffer
	code, err := Run(RunInput{
		Dir: dir, Class: ClassHeavy, Label: "pnpm build",
		Argv:    []string{"/usr/bin/touch", marker},
		MaxWait: 90 * time.Second,
		Stdin:   strings.NewReader(""), Stdout: &bytes.Buffer{}, Stderr: &stderr,
		Probe: goodMachine, Now: clock.Now, Sleep: clock.Sleep,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if code != GaveUpCode {
		t.Errorf("exit code = %d, want %d", code, GaveUpCode)
	}
	if want := "heavy-lock: queued behind 'pnpm install' 90s (a heavy job needs 4000 MB, 4000 of 7000 MB is reserved)"; !strings.Contains(stderr.String(), want) {
		t.Errorf("stderr = %q, want it to contain %q", stderr.String(), want)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("the command ran, want it not to run")
	}
	events := readEvents(t, dir)
	if last := events[len(events)-1]; last.Kind != EventGaveUp || last.WaitSec != 90 {
		t.Errorf("last event = %+v, want gaveup after 90s", last)
	}
}

// TestRunDropsADeadJob checks that a slot file with no flock counts as a dead job: Run removes it and does not wait.
func TestRunDropsADeadJob(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "slots")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	clock := &fakeClock{now: time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)}
	dead := filepath.Join(dir, "run-1-1.json")
	data, err := json.Marshal(Job{Class: ClassHeavy, Label: "dead job", Since: clock.now})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dead, data, 0o644); err != nil {
		t.Fatal(err)
	}
	one := DefaultLimits
	one.MaxJobs = 1
	code, err := Run(RunInput{
		Dir: dir, Class: ClassHeavy, Label: "pnpm build",
		Argv:    []string{"/usr/bin/true"},
		MaxWait: 10 * time.Second,
		Limits:  one,
		Stdin:   strings.NewReader(""), Stdout: &bytes.Buffer{}, Stderr: &bytes.Buffer{},
		Probe: goodMachine, Now: clock.Now, Sleep: clock.Sleep,
	})
	if err != nil || code != 0 {
		t.Fatalf("Run = %d, %v, want 0, nil", code, err)
	}
	if _, err := os.Stat(dead); !os.IsNotExist(err) {
		t.Errorf("the dead job file is still there: %v", err)
	}
}

// TestParsePS checks that the memory of a process tree adds the root and all its children, and nothing else.
func TestParsePS(t *testing.T) {
	out := "    1     0  1000\n   10     1  2048\n   11    10  1024\n   12    11  1024\n   20     1  4096\nbad line\n"
	if got := parsePS(out, 10); got != 4 {
		t.Errorf("parsePS = %d MB, want 4 MB (2048 + 1024 + 1024 KB)", got)
	}
}

// TestAcquireHoldsASlotUntilRelease checks that a held slot blocks a second job, and that release frees it.
func TestAcquireHoldsASlotUntilRelease(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "slots")
	clock := &fakeClock{now: time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)}
	in := RunInput{
		Dir: dir, Class: ClassCI, Label: "forge tests", MaxWait: 10 * time.Second,
		Stderr: &bytes.Buffer{}, Probe: goodMachine, Now: clock.Now, Sleep: clock.Sleep,
	}
	release, ok, err := Acquire(in)
	if err != nil || !ok {
		t.Fatalf("first Acquire = %v, %v, want ok", ok, err)
	}
	if _, ok, err := Acquire(in); err != nil || ok {
		t.Fatalf("second Acquire while held = %v, %v, want not ok", ok, err)
	}
	release()
	second, ok, err := Acquire(in)
	if err != nil || !ok {
		t.Fatalf("Acquire after release = %v, %v, want ok", ok, err)
	}
	second()
	if left, _ := filepath.Glob(filepath.Join(dir, "*-*.json")); len(left) != 0 {
		t.Errorf("slot files left: %q", left)
	}
}

// TestRunIgnoresAStoppedWaiter checks that a waiter that holds its flock but no longer touches its file
// (a process stopped with Ctrl-Z) does not block newer jobs.
func TestRunIgnoresAStoppedWaiter(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "slots")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	clock := &fakeClock{now: time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)}
	stopped, err := holdFile(dir, "wait", Job{Class: ClassHeavy, Label: "paused install", Since: clock.now.Add(-5 * time.Minute)})
	if err != nil {
		t.Fatalf("holdFile: %v", err)
	}
	defer stopped.release()
	old := time.Now().Add(-time.Minute)
	if err := os.Chtimes(stopped.path, old, old); err != nil {
		t.Fatal(err)
	}
	code, err := Run(RunInput{
		Dir: dir, Class: ClassLight, Label: "go test",
		Argv:    []string{"/usr/bin/true"},
		MaxWait: 10 * time.Second,
		Stdin:   strings.NewReader(""), Stdout: &bytes.Buffer{}, Stderr: &bytes.Buffer{},
		Probe: goodMachine, Now: clock.Now, Sleep: clock.Sleep,
	})
	if err != nil || code != 0 {
		t.Fatalf("Run = %d, %v, want 0, nil (the stopped waiter must not block)", code, err)
	}
}
