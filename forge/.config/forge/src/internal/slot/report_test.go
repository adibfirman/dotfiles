package slot

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// reportRow returns the fields of the report line whose first field is name.
func reportRow(report, name string) string {
	for _, line := range strings.Split(report, "\n") {
		f := strings.Fields(line)
		if len(f) > 0 && f[0] == name {
			return strings.Join(f, " ")
		}
	}
	return ""
}

// TestReport checks the p50 and max peak per class, the gave-up count, and the wait reasons with no numbers.
func TestReport(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "slots.jsonl")
	lines := []string{
		`{"kind":"done","class":"heavy","label":"pnpm install","peak_mb":3000}`,
		`{"kind":"done","class":"heavy","label":"pnpm install","peak_mb":4600}`,
		`{"kind":"done","class":"heavy","label":"pnpm build","peak_mb":3500}`,
		`{"kind":"gaveup","class":"medium","label":"pnpm test"}`,
		`{"kind":"wait","class":"heavy","reason":"a heavy job needs 4000 MB, 4000 of 7000 MB is reserved"}`,
		`{"kind":"wait","class":"light","reason":"a light job needs 1500 MB, 6000 of 7000 MB is reserved"}`,
		`{"kind":"wait","class":"heavy","reason":"the disk is almost full: 9000 MB free, 300 MB is reserved"}`,
		`not json`,
	}
	if err := os.WriteFile(logPath, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := Report(logPath, &out); err != nil {
		t.Fatalf("Report: %v", err)
	}
	got := out.String()
	if row := reportRow(got, "heavy"); row != "heavy 3 4000 3500 4600 0" {
		t.Errorf("heavy row = %q, want %q\n%s", row, "heavy 3 4000 3500 4600 0", got)
	}
	if row := reportRow(got, "medium"); row != "medium 0 2500 0 0 1" {
		t.Errorf("medium row = %q, want %q\n%s", row, "medium 0 2500 0 0 1", got)
	}
	for _, want := range []string{"- the memory budget is full: 2", "- the disk is almost full: 1"} {
		if !strings.Contains(got, want) {
			t.Errorf("report has no line %q:\n%s", want, got)
		}
	}
}

// TestReportNoLog checks the message when no job has used a slot yet.
func TestReportNoLog(t *testing.T) {
	var out bytes.Buffer
	if err := Report(filepath.Join(t.TempDir(), "none.jsonl"), &out); err != nil {
		t.Fatalf("Report: %v", err)
	}
	if !strings.Contains(out.String(), "No slot log yet.") {
		t.Errorf("report = %q, want the no-log message", out.String())
	}
}
