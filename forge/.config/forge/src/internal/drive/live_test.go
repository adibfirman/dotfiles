package drive

import (
	"bytes"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"forge/internal/coord"
	"forge/internal/store"
)

// clockPrefix matches the time column of a live line, HH:MM:SS and two spaces.
var clockPrefix = regexp.MustCompile(`^\d\d:\d\d:\d\d  `)

// liveLines splits the live output into lines, without the final newline.
func liveLines(buf *bytes.Buffer) []string {
	text := strings.TrimRight(buf.String(), "\n")
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

// TestLiveLogPrintsStartAndDone checks that a node start and a node done each print one live line,
// with the node id and the kind in their columns.
func TestLiveLogPrintsStartAndDone(t *testing.T) {
	e := newEnv(t, "auto")
	e.config("true")
	var buf bytes.Buffer
	e.d.Live = &buf
	e.finishSimple()

	var sawStart, sawDone bool
	for _, line := range liveLines(&buf) {
		if !clockPrefix.MatchString(line) {
			t.Fatalf("live line has no time column: %q", line)
		}
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		if f[1] == "explore" && f[2] == "start" {
			sawStart = true
		}
		if f[1] == "commit-app" && f[2] == "done" {
			sawDone = true
		}
	}
	if !sawStart {
		t.Errorf("no start line for explore in:\n%s", buf.String())
	}
	if !sawDone {
		t.Errorf("no done line for commit-app in:\n%s", buf.String())
	}
}

// TestLiveLogMultilineTextIsOneLine checks that a text with line breaks prints as one terminal line.
func TestLiveLogMultilineTextIsOneLine(t *testing.T) {
	e := newEnv(t, "auto")
	e.config("true")
	e.toReview()
	var buf bytes.Buffer
	e.d.Live = &buf
	run := e.run
	if err := logLine(&run, e.d, 1, "explore", "notice", "first\nsecond\r\nthird"); err != nil {
		t.Fatal(err)
	}
	lines := liveLines(&buf)
	if len(lines) != 1 {
		t.Fatalf("one event printed %d lines, want 1:\n%s", len(lines), buf.String())
	}
	// Each control character becomes one space: "\n" one, and "\r\n" two.
	if !strings.HasSuffix(lines[0], "  first second  third") {
		t.Errorf("live text = %q, want it to end with the one-line text", lines[0])
	}
}

// TestLiveLogControlCharsAreSpaces checks that an ESC sequence and a tab in an event text print as one line,
// with no byte below 0x20 except the final newline.
func TestLiveLogControlCharsAreSpaces(t *testing.T) {
	e := newEnv(t, "auto")
	e.config("true")
	e.toReview()
	var buf bytes.Buffer
	e.d.Live = &buf
	run := e.run
	if err := logLine(&run, e.d, 1, "explore", "notice", "\x1b[2J\tdone"); err != nil {
		t.Fatal(err)
	}
	out := buf.Bytes()
	if n := bytes.Count(out, []byte("\n")); n != 1 || out[len(out)-1] != '\n' {
		t.Fatalf("event printed %d newlines, want one final newline: %q", n, out)
	}
	for i, b := range out[:len(out)-1] {
		if b < 0x20 || b == 0x7f {
			t.Fatalf("byte %d of the live line is control byte 0x%02x: %q", i, b, out)
		}
	}
	if !strings.HasSuffix(string(out), "  [2J done\n") {
		t.Errorf("live line = %q, want the ESC and the tab as spaces", out)
	}
}

// TestLiveLogNilWriterPrintsNothing checks that a driver with no live writer runs a round to its end without a panic,
// and that the log file still gets its lines.
func TestLiveLogNilWriterPrintsNothing(t *testing.T) {
	e := newEnv(t, "auto")
	e.config("true")
	e.d.Live = nil
	e.finishSimple()
	if err := Loop(e.run, e.d); err != nil {
		t.Fatalf("Loop with a nil live writer: %v", err)
	}
	if len(e.logLines("start")) == 0 {
		t.Error("the log file has no start line")
	}
}

// TestLoopHeaderAndEarlierEvents checks the header, the last 20 earlier events of a newest round that has events,
// and the last line of a driver that ends.
func TestLoopHeaderAndEarlierEvents(t *testing.T) {
	e := newEnv(t, "auto")
	e.config("true")
	e.finishSimple()
	for i := 1; i <= 25; i++ {
		line := store.LogLine{TS: "2026-11-23T10:00:00Z", Node: "x", Kind: "notice", Text: "event " + strconv.Itoa(i)}
		if err := store.AppendLog(e.run, 1, line); err != nil {
			t.Fatal(err)
		}
	}

	var buf bytes.Buffer
	e.d.Live = &buf
	if err := Loop(e.run, e.d); err != nil {
		t.Fatalf("Loop: %v", err)
	}
	lines := liveLines(&buf)
	if len(lines) < 4 {
		t.Fatalf("too few live lines:\n%s", buf.String())
	}
	if lines[0] != "forge drive: "+e.run.ID {
		t.Errorf("header line 1 = %q, want %q", lines[0], "forge drive: "+e.run.ID)
	}
	wantLog := "log file: " + filepath.Join(e.run.RoundDir(1), "log.jsonl")
	if lines[1] != wantLog {
		t.Errorf("header line 2 = %q, want %q", lines[1], wantLog)
	}
	if lines[2] != "earlier events:" {
		t.Fatalf("line 3 = %q, want %q", lines[2], "earlier events:")
	}
	end := 3
	for end < len(lines) && lines[end] != "" {
		end++
	}
	if got := end - 3; got != 20 {
		t.Errorf("earlier events printed = %d, want 20", got)
	}
	if !strings.HasSuffix(lines[end-1], "  event 25") {
		t.Errorf("last earlier event = %q, want the newest event 25", lines[end-1])
	}
	last := lines[len(lines)-1]
	if !strings.HasPrefix(last, "driver ends:") {
		t.Errorf("last line = %q, want it to start with %q", last, "driver ends:")
	}
}

// TestDefaultsGiveTheCoordinatorTheModelAndTheEffortOfTheModelsFile checks the coordinator of a real driver: its
// model and its effort are the ones of the role coordinator in the models file. With a file that cannot be read,
// both are empty, so claude picks its own model and the coordinator still answers.
func TestDefaultsGiveTheCoordinatorTheModelAndTheEffortOfTheModelsFile(t *testing.T) {
	home := t.TempDir()
	writeTo(t, filepath.Join(home, "models.json"), `{"default":{"model":"sonnet","effort":"medium"},"roles":{"coordinator":{"model":"haiku","effort":"low"}}}`)
	c, ok := Defaults(home).Coord.(coord.Coordinator)
	if !ok || c.Model != "haiku" || c.Effort != "low" {
		t.Fatalf("coordinator = %+v, want the model haiku and the effort low", Defaults(home).Coord)
	}
	writeTo(t, filepath.Join(home, "models.json"), `not JSON`)
	if c, _ := Defaults(home).Coord.(coord.Coordinator); c.Model != "" || c.Effort != "" {
		t.Fatalf("coordinator with a bad models file = %+v, want no model and no effort", c)
	}
}
