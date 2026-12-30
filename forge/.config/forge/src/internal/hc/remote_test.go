package hc

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// stdinRecorder is a StdinRunner that records every stdin text and argv, and returns a fixed answer.
type stdinRecorder struct {
	stdin  []string
	args   [][]string
	code   int
	stdout string
	stderr string
}

// run is the StdinRunner method value that the tests pass to NewRemote.
func (r *stdinRecorder) run(stdin string, args ...string) (int, string, string) {
	r.stdin = append(r.stdin, stdin)
	r.args = append(r.args, args)
	return r.code, r.stdout, r.stderr
}

// TestRemoteWriteFileArgv checks the exact hc file write command line, and that the content goes to stdin.
func TestRemoteWriteFileArgv(t *testing.T) {
	rec := &stdinRecorder{}
	if err := NewRemote(rec.run).WriteFile("homelab", "vault/__WORK__/pay/a.md", "# A\n"); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	want := []string{"file", "write", "--on", "homelab", "vault/__WORK__/pay/a.md"}
	if len(rec.args) != 1 || !slices.Equal(rec.args[0], want) {
		t.Fatalf("argv = %q, want %q", rec.args, want)
	}
	if rec.stdin[0] != "# A\n" {
		t.Errorf("stdin = %q, want the content", rec.stdin[0])
	}
}

// TestRemoteExecArgv checks the exact hc exec command line, and that stdout comes back.
func TestRemoteExecArgv(t *testing.T) {
	rec := &stdinRecorder{stdout: "vault\nvault/__WORK__\n"}
	out, err := NewRemote(rec.run).Exec("homelab", "find", "vault", "-type", "d")
	if err != nil {
		t.Fatalf("Exec: %v", err)
	}
	want := []string{"exec", "--on", "homelab", "--timeout", "20", "--", "find", "vault", "-type", "d"}
	if len(rec.args) != 1 || !slices.Equal(rec.args[0], want) {
		t.Fatalf("argv = %q, want %q", rec.args, want)
	}
	if out != "vault\nvault/__WORK__\n" || rec.stdin[0] != "" {
		t.Errorf("out = %q, stdin = %q, want the stdout and no stdin", out, rec.stdin[0])
	}
}

// TestRemoteNonZeroExit checks that a non-zero exit of hc is an error with the exit code and the stderr text.
func TestRemoteNonZeroExit(t *testing.T) {
	rec := &stdinRecorder{code: 4, stdout: "half", stderr: "unknown machine \"nope\"\n"}
	remote := NewRemote(rec.run)
	err := remote.WriteFile("nope", "a.md", "x")
	if err == nil || !strings.Contains(err.Error(), "hc file write: exit 4: unknown machine") {
		t.Errorf("WriteFile err = %v, want the exit code and the stderr text", err)
	}
	out, err := remote.Exec("nope", "true")
	if err == nil || out != "" || !strings.Contains(err.Error(), "hc exec: exit 4: unknown machine") {
		t.Errorf("Exec out = %q, err = %v, want no output and the exit code", out, err)
	}
}

// TestExecStdinFeedsStdin checks that the real runner gives the stdin text to the binary. It runs cat, not hc.
func TestExecStdinFeedsStdin(t *testing.T) {
	run := execStdin("FORGE_TEST_NO_SUCH_VARIABLE", "cat", 5*time.Second)
	code, out, errText := run("hello vault\n")
	if code != 0 || out != "hello vault\n" {
		t.Errorf("cat: code = %d, out = %q, stderr = %q, want the stdin text back", code, out, errText)
	}
}

// TestExecStdinTimeLimit checks that the real runner ends a binary that runs past the limit. It runs sleep, not hc.
func TestExecStdinTimeLimit(t *testing.T) {
	run := execStdin("FORGE_TEST_NO_SUCH_VARIABLE", "sleep", 100*time.Millisecond)
	start := time.Now()
	code, _, errText := run("", "5")
	if code != 1 || !strings.Contains(errText, "no answer after") {
		t.Errorf("sleep: code = %d, stderr = %q, want code 1 and the time limit text", code, errText)
	}
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("the runner took %s, want an end near the 100ms limit", took)
	}
}
