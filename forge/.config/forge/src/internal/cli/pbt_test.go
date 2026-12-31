package cli

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"forge/internal/bendx"
)

// TestWritePBTVerdict checks the lines that a PBT agent reads after each result.
func TestWritePBTVerdict(t *testing.T) {
	tests := []struct {
		name string
		v    bendx.PBTVerdict
		want string
	}{
		{"strong", bendx.PBTVerdict{Result: bendx.PBTStrong, Runs: 20000, Hits: 412, Caught: "add, line 3"}, "verdict: strong\nruns: 20000\nhits: 412\nfails on: add, line 3\n"},
		{"weak", bendx.PBTVerdict{Result: bendx.PBTWeak, Runs: 20000, Hits: 3, Reason: "only 3 of 20000"}, "verdict: weak\nruns: 20000\nhits: 3\nreason: only 3 of 20000\n"},
		{"counterexample", bendx.PBTVerdict{Result: bendx.PBTCounterexample, Runs: 7, Hits: 2, Seed: 42, Path: "0:1", Counterexample: "[5]"}, "verdict: counterexample\nruns: 7\nhits: 2\nseed: 42\npath: 0:1\ncounterexample: [5]\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			writePBTVerdict(&buf, tt.v)
			if buf.String() != tt.want {
				t.Fatalf("output =\n%s\nwant\n%s", buf.String(), tt.want)
			}
		})
	}
}

// TestPBTNeedsTheDefsOfTheLaw checks that the command refuses a law whose note names no defs: nothing says what the
// program can break.
func TestPBTNeedsTheDefsOfTheLaw(t *testing.T) {
	e, _ := testEnv(t, newRepo(t), nil)
	law := filepath.Join(t.TempDir(), "laws", "cap")
	writeFile(t, filepath.Join(law, "NOTE.md"), "Intent: a cap.\nWhy: money.\n")
	code, _, errOut := runCmd(e, "pbt", law)
	if code != exitRefused || !strings.Contains(errOut, "has no Defs line") {
		t.Fatalf("exit %d, stderr %q, want a refusal for the missing Defs line", code, errOut)
	}
}
