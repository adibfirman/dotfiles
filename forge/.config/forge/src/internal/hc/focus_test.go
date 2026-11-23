package hc

import (
	"slices"
	"strings"
	"testing"
)

// TestFocusArgv checks the herdr-app command that shows a terminal.
func TestFocusArgv(t *testing.T) {
	r := &recorder{}
	c := &CLI{app: r.run}
	if err := c.Focus("t7"); err != nil {
		t.Fatalf("Focus: %v", err)
	}
	want := []string{"do", "agent.focus", "--terminal", "t7"}
	if len(r.args) != 1 || !slices.Equal(r.args[0], want) {
		t.Fatalf("herdr-app calls = %q, want [%q]", r.args, want)
	}
}

// TestFocusFailure checks that a failed herdr-app call returns its exit code and stderr.
func TestFocusFailure(t *testing.T) {
	r := &recorder{code: 1, stderr: "no window\n"}
	c := &CLI{app: r.run}
	err := c.Focus("t7")
	if err == nil || !strings.Contains(err.Error(), "exit 1: no window") {
		t.Fatalf("Focus error = %v, want exit 1 with the stderr text", err)
	}
}
