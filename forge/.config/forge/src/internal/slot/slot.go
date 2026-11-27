// Package slot is the machine-wide queue for heavy commands, such as installs, builds, and test runs.
// A job waits until the machine has room for it, so parallel agents do not run out of memory together.
package slot

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Class is the weight of a heavy command. ClassNone runs with no slot.
type Class string

// The classes, from light to heavy.
const (
	ClassNone   Class = ""
	ClassLight  Class = "light"
	ClassMedium Class = "medium"
	ClassHeavy  Class = "heavy"
	ClassCI     Class = "ci"
)

// Cost is the memory and the disk that a job reserves while it runs, in MB.
type Cost struct {
	MemMB  int
	DiskMB int
}

// Costs holds the cost of each class. The first values come from the article and are tuned from the log.
var Costs = map[Class]Cost{
	ClassLight:  {MemMB: 1500},
	ClassMedium: {MemMB: 2500, DiskMB: 300},
	ClassHeavy:  {MemMB: 4000, DiskMB: 1500},
	ClassCI:     {MemMB: 4000, DiskMB: 2000},
}

// ParseClass returns the class of a name, and false for an unknown name.
func ParseClass(name string) (Class, bool) {
	switch c := Class(name); c {
	case ClassLight, ClassMedium, ClassHeavy, ClassCI:
		return c, true
	}
	return ClassNone, false
}

// Limits are the rules of admission.
type Limits struct {
	// MaxJobs is how many jobs may run at once.
	MaxJobs int
	// BudgetMB is the memory that the running jobs may reserve in total.
	BudgetMB int
	// MinFreeMemMB is the free memory that must stay after a new job takes its cost.
	MinFreeMemMB int
	// MinFreeDiskMB is the free disk that must stay after the reserved disk and the disk of the new job.
	MinFreeDiskMB int
	// OldWaiter is the wait time after which a waiter goes before every newer one.
	OldWaiter time.Duration
	// Expire is the age after which a running job no longer reserves anything.
	Expire time.Duration
}

// DefaultLimits are the limits for a machine with 16 GB of memory.
var DefaultLimits = Limits{
	MaxJobs:       3,
	BudgetMB:      7000,
	MinFreeMemMB:  2048,
	MinFreeDiskMB: 10240,
	OldWaiter:     120 * time.Second,
	Expire:        45 * time.Minute,
}

// Pressure is the memory pressure level of macOS: 1 normal, 2 warn, 4 critical.
type Pressure int

// The pressure levels.
const (
	PressureNormal   Pressure = 1
	PressureWarn     Pressure = 2
	PressureCritical Pressure = 4
)

// Machine is the state of the machine at one moment.
type Machine struct {
	FreeMemMB  int
	FreeDiskMB int
	Pressure   Pressure
}

// OpenMachine is the machine state to use when Probe fails. Only the job count and the budget then apply.
var OpenMachine = Machine{FreeMemMB: 1 << 30, FreeDiskMB: 1 << 30, Pressure: PressureNormal}

// Job is a running job or a waiting job.
type Job struct {
	Class Class     `json:"class"`
	Label string    `json:"label"`
	Since time.Time `json:"since"`
}

// Decision tells if a job may start. Reason says why not, in plain words.
type Decision struct {
	Admit  bool
	Reason string
}

// Decide returns whether job may start now.
// running are the jobs that hold a slot. older are the waiters that started to wait before job.
// A waiter that waited OldWaiter or longer goes first. The machine state matters only when another job runs.
func Decide(job Job, running, older []Job, m Machine, lim Limits, now time.Time) Decision {
	for _, w := range older {
		if waited := now.Sub(w.Since); waited >= lim.OldWaiter {
			return Decision{Reason: fmt.Sprintf("an older job goes first: '%s' waits %ds", w.Label, int(waited.Seconds()))}
		}
	}
	live := liveJobs(running, lim, now)
	if len(live) == 0 {
		return Decision{Admit: true}
	}
	cost := Costs[job.Class]
	if len(live) >= lim.MaxJobs {
		return Decision{Reason: fmt.Sprintf("%d jobs run, and the limit is %d", len(live), lim.MaxJobs)}
	}
	memMB, diskMB := reserved(live)
	if memMB+cost.MemMB > lim.BudgetMB {
		return Decision{Reason: fmt.Sprintf("a %s job needs %d MB, %d of %d MB is reserved", job.Class, cost.MemMB, memMB, lim.BudgetMB)}
	}
	if m.Pressure != PressureNormal {
		return Decision{Reason: "the computer is low on memory: the memory pressure is not normal"}
	}
	if m.FreeMemMB-cost.MemMB < lim.MinFreeMemMB {
		return Decision{Reason: fmt.Sprintf("the computer is low on memory: %d MB free, a %s job needs %d MB", m.FreeMemMB, job.Class, cost.MemMB)}
	}
	if m.FreeDiskMB-diskMB-cost.DiskMB < lim.MinFreeDiskMB {
		return Decision{Reason: fmt.Sprintf("the disk is almost full: %d MB free, %d MB is reserved", m.FreeDiskMB, diskMB)}
	}
	return Decision{Admit: true}
}

// liveJobs returns the running jobs that are younger than the expire age.
func liveJobs(running []Job, lim Limits, now time.Time) []Job {
	var out []Job
	for _, j := range running {
		if now.Sub(j.Since) < lim.Expire {
			out = append(out, j)
		}
	}
	return out
}

// reserved returns the memory and the disk that the jobs reserve, in MB.
func reserved(jobs []Job) (memMB, diskMB int) {
	for _, j := range jobs {
		c := Costs[j.Class]
		memMB += c.MemMB
		diskMB += c.DiskMB
	}
	return memMB, diskMB
}

// Event is one line of the slot log.
type Event struct {
	At      time.Time `json:"at"`
	Kind    string    `json:"kind"`
	Class   Class     `json:"class"`
	Label   string    `json:"label"`
	Reason  string    `json:"reason,omitempty"`
	WaitSec int       `json:"wait_sec,omitempty"`
	RunSec  int       `json:"run_sec,omitempty"`
	PeakMB  int       `json:"peak_mb,omitempty"`
	Exit    int       `json:"exit,omitempty"`
}

// The kinds of an event.
const (
	EventWait   = "wait"
	EventAdmit  = "admit"
	EventDone   = "done"
	EventGaveUp = "gaveup"
)

// Dir returns the slot folder: $FORGE_SLOT_DIR, else ~/.local/state/forge/slots.
func Dir(getenv func(string) string) string {
	if d := getenv("FORGE_SLOT_DIR"); d != "" {
		return d
	}
	home, err := os.UserHomeDir()
	if err != nil {
		home = "."
	}
	return filepath.Join(home, ".local", "state", "forge", "slots")
}

// LogPath returns the log file of a slot folder. The file sits next to the folder.
func LogPath(dir string) string {
	return filepath.Clean(dir) + ".jsonl"
}
