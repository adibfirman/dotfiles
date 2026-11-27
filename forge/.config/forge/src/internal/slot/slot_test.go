package slot

import (
	"strings"
	"testing"
	"time"
)

// TestDecide checks each admission rule with one case each.
func TestDecide(t *testing.T) {
	now := time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)
	good := Machine{FreeMemMB: 12000, FreeDiskMB: 90000, Pressure: PressureNormal}
	job := func(c Class, age time.Duration) Job {
		return Job{Class: c, Label: string(c) + " job", Since: now.Add(-age)}
	}
	tests := []struct {
		name       string
		job        Job
		running    []Job
		older      []Job
		machine    Machine
		wantAdmit  bool
		wantReason string
	}{
		{name: "nothing runs", job: job(ClassHeavy, 0), machine: Machine{Pressure: PressureCritical}, wantAdmit: true},
		{name: "job limit", job: job(ClassLight, 0), running: []Job{job(ClassLight, time.Minute), job(ClassLight, time.Minute), job(ClassLight, time.Minute)}, machine: good, wantReason: "3 jobs run, and the limit is 3"},
		{name: "budget", job: job(ClassHeavy, 0), running: []Job{job(ClassHeavy, time.Minute)}, machine: good, wantReason: "a heavy job needs 4000 MB, 4000 of 7000 MB is reserved"},
		{name: "fits the budget", job: job(ClassLight, 0), running: []Job{job(ClassMedium, time.Minute)}, machine: good, wantAdmit: true},
		{name: "pressure", job: job(ClassLight, 0), running: []Job{job(ClassLight, time.Minute)}, machine: Machine{FreeMemMB: 12000, FreeDiskMB: 90000, Pressure: PressureWarn}, wantReason: "memory pressure is not normal"},
		{name: "low free memory", job: job(ClassMedium, 0), running: []Job{job(ClassLight, time.Minute)}, machine: Machine{FreeMemMB: 3000, FreeDiskMB: 90000, Pressure: PressureNormal}, wantReason: "3000 MB free"},
		{name: "disk almost full", job: job(ClassHeavy, 0), running: []Job{job(ClassMedium, time.Minute)}, machine: Machine{FreeMemMB: 12000, FreeDiskMB: 11000, Pressure: PressureNormal}, wantReason: "the disk is almost full"},
		{name: "old waiter goes first", job: job(ClassLight, 0), older: []Job{job(ClassHeavy, 130*time.Second)}, machine: good, wantReason: "an older job goes first: 'heavy job' waits 130s"},
		{name: "young waiter does not block", job: job(ClassLight, 0), older: []Job{job(ClassHeavy, 10*time.Second)}, machine: good, wantAdmit: true},
		{name: "expired job reserves nothing", job: job(ClassHeavy, 0), running: []Job{job(ClassHeavy, 50*time.Minute)}, machine: Machine{Pressure: PressureCritical}, wantAdmit: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Decide(tt.job, tt.running, tt.older, tt.machine, DefaultLimits, now)
			if got.Admit != tt.wantAdmit {
				t.Fatalf("Admit = %v (reason %q), want %v", got.Admit, got.Reason, tt.wantAdmit)
			}
			if !strings.Contains(got.Reason, tt.wantReason) {
				t.Errorf("Reason = %q, want it to contain %q", got.Reason, tt.wantReason)
			}
		})
	}
}

// TestParseClass checks the class names of the command line.
func TestParseClass(t *testing.T) {
	if c, ok := ParseClass("heavy"); !ok || c != ClassHeavy {
		t.Errorf("ParseClass(heavy) = %q, %v, want heavy, true", c, ok)
	}
	if _, ok := ParseClass("huge"); ok {
		t.Error("ParseClass(huge) is ok, want false")
	}
}

// TestLogPath checks that the log file sits next to the slot folder.
func TestLogPath(t *testing.T) {
	if got := LogPath("/a/slots/"); got != "/a/slots.jsonl" {
		t.Errorf("LogPath = %q, want /a/slots.jsonl", got)
	}
}
