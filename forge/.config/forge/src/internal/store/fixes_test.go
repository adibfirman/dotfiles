package store

import (
	"fmt"
	"os"
	"os/exec"
	"sync"
	"testing"
)

// deadPID returns the pid of a process that has exited, so no live process has it.
func deadPID(t *testing.T) int {
	t.Helper()
	cmd := exec.Command("/usr/bin/true")
	if err := cmd.Run(); err != nil {
		t.Fatalf("run /usr/bin/true: %v", err)
	}
	return cmd.Process.Pid
}

// raceLock calls Lock from n goroutines at the same time. The winners keep their lock.
// It returns how many calls got the lock.
func raceLock(run Run, n int) int {
	var wg sync.WaitGroup
	var mu sync.Mutex
	start := make(chan struct{})
	wins := 0
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if _, err := Lock(run); err == nil {
				mu.Lock()
				wins++
				mu.Unlock()
			}
		}()
	}
	close(start)
	wg.Wait()
	return wins
}

func TestLockFreeLockOneWinner(t *testing.T) {
	for round := 0; round < 5; round++ {
		run := Run{Dir: t.TempDir()}
		if wins := raceLock(run, 20); wins != 1 {
			t.Fatalf("round %d: %d drivers got the free lock; want exactly 1", round, wins)
		}
	}
}

func TestLockDeadProcessFileOneWinner(t *testing.T) {
	for round := 0; round < 5; round++ {
		run := Run{Dir: t.TempDir()}
		if err := os.WriteFile(run.LockPath(), []byte(fmt.Sprintf("%d\n", deadPID(t))), 0o644); err != nil {
			t.Fatal(err)
		}
		if wins := raceLock(run, 20); wins != 1 {
			t.Fatalf("round %d: %d drivers got the lock left by a dead process; want exactly 1", round, wins)
		}
	}
}

func TestLockDeadProcessAnyContentTakenAtOnce(t *testing.T) {
	contents := map[string][]byte{
		"dead pid": []byte(fmt.Sprintf("%d\n", deadPID(t))),
		"garbage":  []byte("not a pid"),
		"empty":    nil,
	}
	for name, content := range contents {
		run := Run{Dir: t.TempDir()}
		if err := os.WriteFile(run.LockPath(), content, 0o644); err != nil {
			t.Fatal(err)
		}
		release, err := Lock(run)
		if err != nil {
			t.Fatalf("%s: Lock: %v; want the lock taken at once", name, err)
		}
		release()
	}
}

func TestLockAfterUnlockNewLockWins(t *testing.T) {
	run := Run{Dir: t.TempDir()}
	release, err := Lock(run)
	if err != nil {
		t.Fatalf("first Lock: %v", err)
	}
	if _, err := Lock(run); err == nil {
		t.Fatal("second Lock got the lock while the first one is held")
	}
	release()
	if _, err := os.Stat(run.LockPath()); err != nil {
		t.Fatalf("lock file was removed by unlock: %v", err)
	}
	if _, err := Lock(run); err != nil {
		t.Fatalf("Lock after unlock: %v; want it taken", err)
	}
}

func TestDriverPIDHeldAndFree(t *testing.T) {
	run := Run{Dir: t.TempDir()}
	if pid, alive := DriverPID(run); alive {
		t.Fatalf("DriverPID with no lock file = %d, true; want false", pid)
	}
	release, err := Lock(run)
	if err != nil {
		t.Fatalf("Lock: %v", err)
	}
	pid, alive := DriverPID(run)
	if !alive || pid != os.Getpid() {
		t.Fatalf("DriverPID while held = %d, %v; want %d, true", pid, alive, os.Getpid())
	}
	release()
	if pid, alive := DriverPID(run); alive {
		t.Fatalf("DriverPID after unlock = %d, true; want false", pid)
	}
}

func TestAppendFollowupUniqueIDs(t *testing.T) {
	run := Run{Dir: t.TempDir()}
	const n = 20
	var wg sync.WaitGroup
	ids := make(chan int, n)
	errs := make(chan error, n)
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			f, err := AppendFollowup(run, Followup{Text: "check it", Source: "user"})
			if err != nil {
				errs <- err
				return
			}
			ids <- f.ID
		}()
	}
	close(start)
	wg.Wait()
	close(ids)
	close(errs)
	for err := range errs {
		t.Fatalf("AppendFollowup: %v", err)
	}
	seen := map[int]bool{}
	for id := range ids {
		if seen[id] {
			t.Fatalf("follow-up id %d given twice", id)
		}
		seen[id] = true
	}
	if len(seen) != n {
		t.Fatalf("got %d distinct ids; want %d", len(seen), n)
	}
}
