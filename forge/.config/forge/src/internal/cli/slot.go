package cli

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"forge/internal/slot"
)

// claudeMaxWait is the longest wait in the queue inside a Claude Bash call. The Bash tool stops a command after 2 minutes.
const claudeMaxWait = 90 * time.Second

// slotUsage is the usage line of forge slot.
const slotUsage = "forge slot run [--class light|medium|heavy|ci | --tool <name>] [--label <text>] [--max-wait <duration>] -- <command>... | forge slot report"

// cmdSlot runs `forge slot run` and `forge slot report`.
func cmdSlot(e Env, args []string, out io.Writer) error {
	if len(args) == 0 {
		return usagef("%s", slotUsage)
	}
	switch args[0] {
	case "run":
		return slotRun(e, args[1:], out)
	case "report":
		return slot.Report(slot.LogPath(slot.Dir(e.env)), out)
	}
	return usagef("unknown slot command %q. Use: %s", args[0], slotUsage)
}

// slotRun runs a command with a slot. A command with no class, a nested call, or FORGE_SLOT=off runs at once.
// When the slot folder fails, the command runs with no slot, so the queue never blocks the work.
func slotRun(e Env, args []string, out io.Writer) error {
	f, err := parseArgs(args, []string{"class", "tool", "label", "max-wait"}, nil)
	if err != nil {
		return err
	}
	argv := f.pos
	if len(argv) == 0 {
		return usagef("forge slot run needs a command after --")
	}
	class, err := slotClass(e, f.get("class"), f.get("tool"), argv)
	if err != nil {
		return err
	}
	maxWait := time.Duration(0)
	if v := f.get("max-wait"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return usagef("bad --max-wait %q: %v", v, err)
		}
		maxWait = d
	} else if e.env("CLAUDECODE") == "1" {
		maxWait = claudeMaxWait
	}
	if class == slot.ClassNone || e.env("FORGE_SLOT") == "off" || e.env("FORGE_SLOT_HELD") != "" {
		return execDirect(argv)
	}
	label := f.get("label")
	if label == "" {
		label = commandLabel(argv)
	}
	code, err := slot.Run(slot.RunInput{Dir: slot.Dir(e.env), Class: class, Label: label, Argv: argv, MaxWait: maxWait, Stdout: out})
	if err != nil {
		fmt.Fprintf(os.Stderr, "forge slot: %v; the command runs with no slot\n", err)
		return execDirect(argv)
	}
	if code != 0 {
		return exitError{code: code}
	}
	return nil
}

// slotClass returns the class of the command: the --class value, else the class of the tool and its words.
// A test or check command (medium) in an interactive terminal gets no slot, because a test runner there may
// watch the files and never exit. Agents and scripts have no terminal, so their tests still queue.
func slotClass(e Env, className, tool string, argv []string) (slot.Class, error) {
	if className != "" {
		c, ok := slot.ParseClass(className)
		if !ok {
			return slot.ClassNone, usagef("unknown class %q: use light, medium, heavy, or ci", className)
		}
		return c, nil
	}
	if tool == "" {
		return slot.ClassNone, nil
	}
	class := slot.Classify(tool, argv[1:])
	if class == slot.ClassMedium && e.IsTerminal != nil && e.IsTerminal() && e.env("CI") == "" {
		return slot.ClassNone, nil
	}
	return class, nil
}

// execDirect replaces this process with the command. The command then gets the terminal and the signals
// as if forge was not there.
func execDirect(argv []string) error {
	path, err := exec.LookPath(argv[0])
	if err != nil {
		return refusef("find %s: %v", argv[0], err)
	}
	err = syscall.Exec(path, argv, os.Environ())
	return refusef("run %s: %v", argv[0], err)
}

// commandLabel names a command by its tool name and its arguments, cut at 60 characters.
func commandLabel(argv []string) string {
	words := append([]string{filepath.Base(argv[0])}, argv[1:]...)
	label := strings.Join(words, " ")
	if len(label) > 60 {
		label = label[:57] + "..."
	}
	return label
}
