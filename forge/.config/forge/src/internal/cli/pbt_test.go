package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"forge/internal/bendx"
)

func TestPBTMinRunsOf(t *testing.T) {
	t.Run("missing loops file falls back to default", func(t *testing.T) {
		if got := pbtMinRunsOf(t.TempDir()); got != bendx.MinPBTRuns {
			t.Fatalf("pbtMinRunsOf = %d, want %d", got, bendx.MinPBTRuns)
		}
	})

	t.Run("reads proof.pbtMinRuns from loops.json", func(t *testing.T) {
		home := t.TempDir()
		writeFile(t, filepath.Join(home, "loops.json"), `{"proof":{"pbtMinRuns":2500}}`)
		if got := pbtMinRunsOf(home); got != 2500 {
			t.Fatalf("pbtMinRunsOf = %d, want 2500", got)
		}
	})

	t.Run("invalid loops.json falls back to default", func(t *testing.T) {
		home := t.TempDir()
		writeFile(t, filepath.Join(home, "loops.json"), `{not json`)
		if got := pbtMinRunsOf(home); got != bendx.MinPBTRuns {
			t.Fatalf("pbtMinRunsOf = %d, want %d", got, bendx.MinPBTRuns)
		}
	})
}

func TestWritePBTResult(t *testing.T) {
	t.Run("pass below minimum prints note and returns nil", func(t *testing.T) {
		var buf bytes.Buffer
		err := writePBTResult(&buf, bendx.PBTResult{Passed: true, NumRuns: 100}, 1000)
		if err != nil {
			t.Fatalf("err = %v, want nil", err)
		}
		got := buf.String()
		if !strings.Contains(got, "verdict: PASS (100 runs)\n") || !strings.Contains(got, "note: below proof.pbtMinRuns (1000), not enough for UNVERIFIED\n") {
			t.Fatalf("output =\n%s\nwant PASS and below-minimum note", got)
		}
	})

	t.Run("pass at or above minimum prints no note", func(t *testing.T) {
		var buf bytes.Buffer
		err := writePBTResult(&buf, bendx.PBTResult{Passed: true, NumRuns: 1000}, 1000)
		if err != nil {
			t.Fatalf("err = %v, want nil", err)
		}
		if got := buf.String(); got != "verdict: PASS (1000 runs)\n" {
			t.Fatalf("output = %q, want only PASS line", got)
		}
	})

	t.Run("counterexample prints seed, path, and value", func(t *testing.T) {
		var buf bytes.Buffer
		res := bendx.PBTResult{
			Passed: false,
			Runs: []bendx.PBTRun{{
				Failed:             true,
				Seed:               42,
				CounterexamplePath: "0:1",
				Counterexample:     json.RawMessage(`[5]`),
			}},
		}
		if err := writePBTResult(&buf, res, 1000); err != nil {
			t.Fatalf("err = %v, want nil", err)
		}
		got := buf.String()
		for _, want := range []string{"verdict: COUNTEREXAMPLE\n", "seed: 42\n", "path: 0:1\n", "counterexample: [5]\n"} {
			if !strings.Contains(got, want) {
				t.Fatalf("output =\n%s\nwant %q", got, want)
			}
		}
	})

	t.Run("error returns exitRefused", func(t *testing.T) {
		var buf bytes.Buffer
		err := writePBTResult(&buf, bendx.PBTResult{Passed: false, Error: "boom"}, 1000)
		var ee exitError
		if !errors.As(err, &ee) || ee.code != exitRefused {
			t.Fatalf("err = %v, want exitRefused", err)
		}
		if got := buf.String(); got != "verdict: ERROR (boom)\n" {
			t.Fatalf("output = %q, want ERROR line", got)
		}
	})
}
