package slot

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// GaveUpCode is the exit code when a job waits longer than its limit. It is EX_TEMPFAIL: try again later.
const GaveUpCode = 75

// pollEvery is how often a waiting job checks for room.
const pollEvery = 2 * time.Second

// sampleEvery is how often a running job measures the memory of its process tree.
const sampleEvery = 2 * time.Second

// staleWait is the age after which a waiter that did not touch its file counts as stopped.
const staleWait = 30 * time.Second

// admitWait is the longest wait for the admit lock. After it, the job runs with no slot.
const admitWait = 10 * time.Second

// touch sets the modification time of a file to now. An error is ignored: a waiter that cannot touch
// its file only loses its place in the line after staleWait.
func touch(path string) {
	now := time.Now()
	_ = os.Chtimes(path, now, now)
}

// RunInput is one command to run with a slot.
type RunInput struct {
	// Dir is the slot folder.
	Dir string
	// Class is the weight of the command.
	Class Class
	// Label names the command in the log and in the wait message.
	Label string
	// Argv is the command: the real tool path and its arguments.
	Argv []string
	// MaxWait is the longest wait. 0 means no limit.
	MaxWait time.Duration
	// Env is the environment of the command. Nil uses the environment of this process. FORGE_SLOT_HELD=1 is added.
	Env []string
	// Stdin, Stdout, and Stderr are passed to the command. Nil uses the ones of this process. Wait messages go to Stderr.
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
	// Limits are the admission rules. A zero MaxJobs uses DefaultLimits.
	Limits Limits
	// Probe reads the machine. Nil uses the real Probe.
	Probe func() (Machine, error)
	// Now and Sleep are the clock. Nil uses the real clock.
	Now   func() time.Time
	Sleep func(time.Duration)
}

// withDefaults fills the nil fields with the real values.
func (in RunInput) withDefaults() RunInput {
	if in.Limits.MaxJobs == 0 {
		in.Limits = DefaultLimits
	}
	if in.Probe == nil {
		in.Probe = Probe
	}
	if in.Now == nil {
		in.Now = time.Now
	}
	if in.Sleep == nil {
		in.Sleep = time.Sleep
	}
	if in.Env == nil {
		in.Env = os.Environ()
	}
	if in.Stdin == nil {
		in.Stdin = os.Stdin
	}
	if in.Stdout == nil {
		in.Stdout = os.Stdout
	}
	if in.Stderr == nil {
		in.Stderr = os.Stderr
	}
	return in
}

// Run waits for a slot, runs the command, and returns its exit code.
// It returns GaveUpCode when the wait passes MaxWait. An error means the slot folder failed before the command ran.
// The caller then runs the command with no slot.
func Run(in RunInput) (int, error) {
	in = in.withDefaults()
	if len(in.Argv) == 0 {
		return 0, errors.New("slot: no command to run")
	}
	w, err := acquire(in)
	if err != nil {
		return 0, err
	}
	if w.run == nil {
		fmt.Fprintf(in.Stderr, "heavy-lock: queued behind '%s' %ds (%s)\n", w.behind, w.waited, w.reason)
		fmt.Fprintln(in.Stderr, "heavy-lock: run the command again later, or in the background. Do not write a retry loop.")
		return GaveUpCode, nil
	}
	defer w.run.release()
	start := in.Now()
	code, peakMB := runCommand(in)
	in.log(Event{Kind: EventDone, WaitSec: w.waited, RunSec: int(in.Now().Sub(start).Seconds()), PeakMB: peakMB, Exit: code})
	return code, nil
}

// Acquire waits for a slot and holds it, for a caller that runs the command itself.
// It returns the function that frees the slot, or ok false when the wait passed MaxWait.
// Argv is not used. The caller sets FORGE_SLOT_HELD=1 on its command, so a shim inside does not wait again.
func Acquire(in RunInput) (release func(), ok bool, err error) {
	in = in.withDefaults()
	w, err := acquire(in)
	if err != nil || w.run == nil {
		return nil, false, err
	}
	start := in.Now()
	return func() {
		in.log(Event{Kind: EventDone, WaitSec: w.waited, RunSec: int(in.Now().Sub(start).Seconds())})
		w.run.release()
	}, true, nil
}

// acquire makes the slot folder, waits for room, and logs the admit or the give-up.
func acquire(in RunInput) (waitResult, error) {
	if err := os.MkdirAll(in.Dir, 0o755); err != nil {
		return waitResult{}, fmt.Errorf("slot: make the slot folder: %w", err)
	}
	me := Job{Class: in.Class, Label: in.Label, Since: in.Now()}
	waitFile, err := holdFile(in.Dir, "wait", me)
	if err != nil {
		return waitResult{}, err
	}
	w, err := waitForRoom(in, me, waitFile.path)
	waitFile.release()
	if err != nil {
		return waitResult{}, err
	}
	if w.run == nil {
		in.log(Event{Kind: EventGaveUp, Reason: w.reason, WaitSec: w.waited})
		return w, nil
	}
	in.log(Event{Kind: EventAdmit, WaitSec: w.waited})
	return w, nil
}

// waitResult is the end of a wait: the held run file, or nil when the wait passed MaxWait.
type waitResult struct {
	run    *heldFile
	waited int
	reason string
	behind string
}

// waitForRoom checks for room every pollEvery until Decide admits me or the wait passes MaxWait.
// The check and the new run file happen under the admit lock, so two jobs never take the same room.
func waitForRoom(in RunInput, me Job, myWait string) (waitResult, error) {
	lastReason := ""
	for {
		unlock, err := lockAdmit(in.Dir)
		if err != nil {
			return waitResult{}, err
		}
		// A live waiter touches its file on every check. A waiter that stops (Ctrl-Z) goes stale and is left out.
		touch(myWait)
		running := readJobs(in.Dir, "run", "", 0)
		var older []Job
		for _, w := range readJobs(in.Dir, "wait", myWait, staleWait) {
			if w.Since.Before(me.Since) {
				older = append(older, w)
			}
		}
		m := OpenMachine
		if len(running) > 0 {
			if probed, err := in.Probe(); err == nil {
				m = probed
			}
		}
		now := in.Now()
		waited := int(now.Sub(me.Since).Seconds())
		d := Decide(me, running, older, m, in.Limits, now)
		if d.Admit {
			run, err := holdFile(in.Dir, "run", Job{Class: me.Class, Label: me.Label, Since: now})
			unlock()
			return waitResult{run: run, waited: waited}, err
		}
		unlock()
		if d.Reason != lastReason {
			if lastReason == "" {
				fmt.Fprintf(in.Stderr, "forge slot: '%s' waits: %s\n", me.Label, d.Reason)
			}
			in.log(Event{Kind: EventWait, Reason: d.Reason, WaitSec: waited})
			lastReason = d.Reason
		}
		if in.MaxWait > 0 && now.Sub(me.Since) >= in.MaxWait {
			return waitResult{waited: waited, reason: d.Reason, behind: behind(running)}, nil
		}
		in.Sleep(pollEvery)
	}
}

// behind returns the label of the first running job, for the wait message.
func behind(running []Job) string {
	if len(running) == 0 {
		return "an older job"
	}
	return running[0].Label
}

// heldFile is a slot file that this process holds with an flock. The kernel drops the flock when the process dies,
// so a file with no flock belongs to a dead process.
type heldFile struct {
	f    *os.File
	path string
}

// holdFile writes job into a new file <kind>-<pid>-<nanos>.json in dir and holds an flock on it.
// It writes and locks a temp file first, then renames it, so a reader never sees an unlocked new file.
func holdFile(dir, kind string, job Job) (*heldFile, error) {
	name := fmt.Sprintf("%s-%d-%d.json", kind, os.Getpid(), time.Now().UnixNano())
	tmp := filepath.Join(dir, ".tmp-"+name)
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o644)
	if err != nil {
		return nil, fmt.Errorf("slot: create %s: %w", tmp, err)
	}
	fail := func(err error) (*heldFile, error) {
		_ = f.Close()
		_ = os.Remove(tmp)
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return fail(fmt.Errorf("slot: lock %s: %w", tmp, err))
	}
	data, err := json.Marshal(job)
	if err != nil {
		return fail(fmt.Errorf("slot: write %s: %w", tmp, err))
	}
	if _, err := f.Write(data); err != nil {
		return fail(fmt.Errorf("slot: write %s: %w", tmp, err))
	}
	path := filepath.Join(dir, name)
	if err := os.Rename(tmp, path); err != nil {
		return fail(fmt.Errorf("slot: rename %s: %w", tmp, err))
	}
	return &heldFile{f: f, path: path}, nil
}

// release removes the file, then drops the flock.
func (h *heldFile) release() {
	_ = os.Remove(h.path)
	_ = syscall.Flock(int(h.f.Fd()), syscall.LOCK_UN)
	_ = h.f.Close()
}

// readJobs returns the jobs of the live <kind>-*.json files in dir, except the file skip.
// A file with no flock belongs to a dead process, so readJobs removes it. With maxAge above 0, a live file
// that was not touched for maxAge is left out, because its process is stopped.
func readJobs(dir, kind, skip string, maxAge time.Duration) []Job {
	paths, _ := filepath.Glob(filepath.Join(dir, kind+"-*.json"))
	var jobs []Job
	for _, path := range paths {
		if path == skip {
			continue
		}
		job, alive := readLiveFile(path)
		if !alive {
			_ = os.Remove(path)
			continue
		}
		if maxAge > 0 {
			if info, err := os.Stat(path); err == nil && time.Since(info.ModTime()) > maxAge {
				continue
			}
		}
		jobs = append(jobs, job)
	}
	return jobs
}

// readLiveFile reads a slot file and reports if its process still holds the flock.
// A live file that cannot be read gives a zero job, which reserves nothing.
func readLiveFile(path string) (Job, bool) {
	f, err := os.Open(path)
	if err != nil {
		return Job{}, false
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB); err == nil {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		return Job{}, false
	}
	var job Job
	data, err := io.ReadAll(f)
	if err != nil || json.Unmarshal(data, &job) != nil {
		return Job{}, true
	}
	return job, true
}

// lockAdmit takes the admit lock of dir. It waits at most admitWait, so a stopped holder never blocks
// every job. It returns the function that drops it.
func lockAdmit(dir string) (func(), error) {
	f, err := os.OpenFile(filepath.Join(dir, "admit.lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, fmt.Errorf("slot: open the admit lock: %w", err)
	}
	deadline := time.Now().Add(admitWait)
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			break
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) || time.Now().After(deadline) {
			_ = f.Close()
			return nil, fmt.Errorf("slot: take the admit lock: %w", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}, nil
}

// log adds one event to the slot log. A failed write is ignored, because the log is only for tuning.
func (in RunInput) log(e Event) {
	e.At = in.Now()
	e.Class = in.Class
	e.Label = in.Label
	data, err := json.Marshal(e)
	if err != nil {
		return
	}
	f, err := os.OpenFile(LogPath(in.Dir), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(data, '\n'))
}

// runCommand runs the command with FORGE_SLOT_HELD=1. It returns the exit code and the peak memory of the process tree in MB.
// SIGTERM and SIGHUP go on to the command. SIGINT from a terminal already reaches the command, so this process only ignores it.
func runCommand(in RunInput) (int, int) {
	cmd := exec.Command(in.Argv[0], in.Argv[1:]...)
	cmd.Env = append(append([]string{}, in.Env...), "FORGE_SLOT_HELD=1")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = in.Stdin, in.Stdout, in.Stderr
	signals := make(chan os.Signal, 4)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(signals)
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(in.Stderr, "forge slot: start %s: %v\n", in.Argv[0], err)
		return 127, 0
	}
	stop := make(chan struct{})
	peak := make(chan int, 1)
	go func() {
		top := 0
		ticker := time.NewTicker(sampleEvery)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				peak <- top
				return
			case <-ticker.C:
				if mb := treeMB(cmd.Process.Pid); mb > top {
					top = mb
				}
			case sig := <-signals:
				if sig != syscall.SIGINT {
					_ = cmd.Process.Signal(sig)
				}
			}
		}
	}()
	err := cmd.Wait()
	close(stop)
	return exitCode(err), <-peak
}

// exitCode returns the exit code of a finished command. A command killed by a signal gets 128 plus the signal number.
func exitCode(err error) int {
	if err == nil {
		return 0
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			return 128 + int(ws.Signal())
		}
		return ee.ExitCode()
	}
	return 1
}

// treeMB returns the resident memory of a process and all its children, in MB. It returns 0 when ps fails.
func treeMB(root int) int {
	out, err := exec.Command("/bin/ps", "-A", "-o", "pid=,ppid=,rss=").Output()
	if err != nil {
		return 0
	}
	return parsePS(string(out), root)
}

// parsePS sums the rss column (in KB) of root and all its children, from ps output with the columns pid, ppid, and rss.
func parsePS(out string, root int) int {
	children := map[int][]int{}
	rss := map[int]int{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) != 3 {
			continue
		}
		pid, err1 := strconv.Atoi(f[0])
		ppid, err2 := strconv.Atoi(f[1])
		kb, err3 := strconv.Atoi(f[2])
		if err1 != nil || err2 != nil || err3 != nil {
			continue
		}
		children[ppid] = append(children[ppid], pid)
		rss[pid] = kb
	}
	total := 0
	queue := []int{root}
	seen := map[int]bool{}
	for len(queue) > 0 {
		pid := queue[0]
		queue = queue[1:]
		if seen[pid] {
			continue
		}
		seen[pid] = true
		total += rss[pid]
		queue = append(queue, children[pid]...)
	}
	return total / 1024
}
