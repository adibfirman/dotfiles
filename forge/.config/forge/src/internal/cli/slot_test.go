package cli

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"forge/internal/slot"
)

// slotEnv returns an Env whose slot folder is a new temp folder. No other variable is set.
func slotEnv(t *testing.T) Env {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "slots")
	return Env{Getenv: func(name string) string {
		if name == "FORGE_SLOT_DIR" {
			return dir
		}
		return ""
	}}
}

// TestSlotRunReturnsTheExitCode checks that a command with a class runs with a slot and keeps its exit code.
func TestSlotRunReturnsTheExitCode(t *testing.T) {
	var out, stderr bytes.Buffer
	code := report(cmdSlot(slotEnv(t), []string{"run", "--class", "light", "--", "/bin/sh", "-c", "exit 4"}, &out), &stderr)
	if code != 4 {
		t.Errorf("exit code = %d, want 4 (stderr %q)", code, stderr.String())
	}
}

// TestSlotRunUsageErrors checks the usage errors of forge slot. None of the cases reach the command.
func TestSlotRunUsageErrors(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{name: "no subcommand", args: nil, want: "forge slot run"},
		{name: "unknown subcommand", args: []string{"go"}, want: `unknown slot command "go"`},
		{name: "no command", args: []string{"run", "--class", "light"}, want: "needs a command after --"},
		{name: "bad class", args: []string{"run", "--class", "huge", "--", "/usr/bin/true"}, want: `unknown class "huge"`},
		{name: "bad max wait", args: []string{"run", "--class", "light", "--max-wait", "soon", "--", "/usr/bin/true"}, want: `bad --max-wait "soon"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out, stderr bytes.Buffer
			code := report(cmdSlot(slotEnv(t), tt.args, &out), &stderr)
			if code != exitUsage || !strings.Contains(stderr.String(), tt.want) {
				t.Errorf("code %d, stderr %q, want code %d and %q", code, stderr.String(), exitUsage, tt.want)
			}
		})
	}
}

// TestSlotReportWithNoLog checks that forge slot report works before any job ran.
func TestSlotReportWithNoLog(t *testing.T) {
	var out bytes.Buffer
	if err := cmdSlot(slotEnv(t), []string{"report"}, &out); err != nil {
		t.Fatalf("report: %v", err)
	}
	if !strings.Contains(out.String(), "No slot log yet.") {
		t.Errorf("out = %q, want the no-log message", out.String())
	}
}

// TestCommandLabel checks that a label uses the tool name and is cut at 60 characters.
func TestCommandLabel(t *testing.T) {
	if got := commandLabel([]string{"/opt/homebrew/bin/pnpm", "install"}); got != "pnpm install" {
		t.Errorf("label = %q, want %q", got, "pnpm install")
	}
	if got := commandLabel([]string{"go", strings.Repeat("x", 80)}); len(got) != 60 || !strings.HasSuffix(got, "...") {
		t.Errorf("long label = %q (%d chars), want 60 chars that end in ...", got, len(got))
	}
}

// TestSlotClassInATerminal checks that a test command in an interactive terminal gets no slot, that the same
// command with no terminal or with CI set keeps its class, and that an install in a terminal still queues.
func TestSlotClassInATerminal(t *testing.T) {
	term := func(ci string) Env {
		return Env{IsTerminal: func() bool { return true }, Getenv: func(name string) string {
			if name == "CI" {
				return ci
			}
			return ""
		}}
	}
	tests := []struct {
		name string
		e    Env
		argv []string
		want slot.Class
	}{
		{name: "test in a terminal", e: term(""), argv: []string{"/bin/pnpm", "test"}, want: slot.ClassNone},
		{name: "test in a terminal with CI", e: term("1"), argv: []string{"/bin/pnpm", "test"}, want: slot.ClassMedium},
		{name: "test with no terminal", e: Env{}, argv: []string{"/bin/pnpm", "test"}, want: slot.ClassMedium},
		{name: "install in a terminal", e: term(""), argv: []string{"/bin/pnpm", "install"}, want: slot.ClassHeavy},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := slotClass(tt.e, "", "pnpm", tt.argv)
			if err != nil || got != tt.want {
				t.Errorf("slotClass = %q, %v, want %q", got, err, tt.want)
			}
		})
	}
}
