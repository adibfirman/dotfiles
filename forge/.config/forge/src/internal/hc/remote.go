package hc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const (
	// remoteTimeout bounds one hc call on another machine, so a machine that does not answer never holds the
	// caller for long.
	remoteTimeout = 30 * time.Second
	// remoteExecSeconds is the time limit that hc exec gets for the program on the other machine.
	remoteExecSeconds = 20
)

// StdinRunner runs the hc binary with the given arguments and the given text on stdin, and returns its exit code
// and output. Tests pass a fake StdinRunner so no real machine is called.
type StdinRunner func(stdin string, args ...string) (code int, stdout string, stderr string)

// Remote runs hc commands on another machine: a file write, and a program without a terminal.
type Remote struct {
	run StdinRunner
}

// NewRemote returns a Remote that uses run. A nil run uses the real hc binary, with a time limit for each call.
func NewRemote(run StdinRunner) *Remote {
	if run == nil {
		run = execStdin("FORGE_HC", "hc", remoteTimeout)
	}
	return &Remote{run: run}
}

// execStdin returns a StdinRunner that runs the binary named by envVar, or def when that variable is empty.
// It never uses a shell, and it ends the binary after limit.
func execStdin(envVar, def string, limit time.Duration) StdinRunner {
	return func(stdin string, args ...string) (int, string, string) {
		bin := os.Getenv(envVar)
		if bin == "" {
			bin = resolveBin(def)
		}
		ctx, cancel := context.WithTimeout(context.Background(), limit)
		defer cancel()
		cmd := exec.CommandContext(ctx, bin, args...)
		cmd.Stdin = strings.NewReader(stdin)
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		err := cmd.Run()
		if err == nil {
			return 0, stdout.String(), stderr.String()
		}
		if ctx.Err() != nil {
			return 1, stdout.String(), fmt.Sprintf("no answer after %s", limit)
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return exitErr.ExitCode(), stdout.String(), stderr.String()
		}
		// The binary did not start, so there is no exit code. Report it as a failure.
		return 1, stdout.String(), stderr.String() + err.Error()
	}
}

// call runs one hc command and turns a non-zero exit into an error with the stderr text. name is the hc command
// in the error text.
func (r *Remote) call(name, stdin string, args ...string) (string, error) {
	code, stdout, stderr := r.run(stdin, args...)
	if code != 0 {
		return "", fmt.Errorf("hc %s: exit %d: %s", name, code, strings.TrimSpace(stderr))
	}
	return stdout, nil
}

// WriteFile writes content as the file on the machine with hc file write. hc makes the missing folders.
// A relative file path starts in the home folder of the machine.
func (r *Remote) WriteFile(machine, file, content string) error {
	_, err := r.call("file write", content, "file", "write", "--on", machine, file)
	return err
}

// Exec runs one program on the machine with hc exec, without a shell, and returns what it wrote to stdout.
// A relative path starts in the home folder of the machine.
func (r *Remote) Exec(machine string, argv ...string) (string, error) {
	args := append([]string{"exec", "--on", machine, "--timeout", strconv.Itoa(remoteExecSeconds), "--"}, argv...)
	return r.call("exec", "", args...)
}
