package drive

import (
	"strings"
	"testing"
	"time"

	"forge/internal/hc"
)

// TestLimitedAgentWaits checks that an agent at a usage-limit screen gets no reminder, no failed try, and one notice.
func TestLimitedAgentWaits(t *testing.T) {
	e := newEnv(t, "auto")
	e.toExplore()
	e.ag.nodeState["explore"] = hc.Limited
	e.tick()
	e.clock = e.clock.Add(10 * time.Minute)
	e.tick()
	if len(e.ag.nudged) != 0 {
		t.Fatalf("reminders = %d, want 0", len(e.ag.nudged))
	}
	if got := e.node("explore").LastError; got != "" {
		t.Fatalf("last error = %q, want none", got)
	}
	notices := 0
	for _, l := range e.logLines("notice") {
		if strings.Contains(l.Text, "usage limit") {
			notices++
		}
	}
	if notices != 1 {
		t.Fatalf("usage limit notices = %d, want 1", notices)
	}
}

// TestAgentsLimitedForgetsATerminalThatWentOn checks the gate for new agents.
func TestAgentsLimitedForgetsATerminalThatWentOn(t *testing.T) {
	e := newEnv(t, "auto")
	e.ag.termNode["t9"] = "explore"
	e.ag.nodeState["explore"] = hc.Limited
	e.d.idle = map[string]time.Time{limitPrefix + "t9": e.clock}
	if !agentsLimited(e.d) {
		t.Fatal("a terminal at the limit: want true")
	}
	e.ag.nodeState["explore"] = hc.Working
	if agentsLimited(e.d) {
		t.Fatal("a terminal that went on: want false")
	}
	if _, ok := e.d.idle[limitPrefix+"t9"]; ok {
		t.Fatal("the key of a terminal that went on is still there")
	}
}
