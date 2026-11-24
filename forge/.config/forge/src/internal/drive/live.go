package drive

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"forge/internal/store"
)

const (
	// logTailBytes is how much of the end of a round log the driver reads for the earlier events.
	logTailBytes = 64 * 1024
	// earlierEvents is how many earlier events the driver prints when it starts.
	earlierEvents = 20
	// clockFormat is the time of a live line, in local time.
	clockFormat = "15:04:05"
	// noClock is the time of an earlier event whose time cannot be read.
	noClock = "--:--:--"
)

// safeLive replaces every control character with one space: each rune below 0x20, and 0x7f.
// That covers newline, carriage return, tab, and ESC, so a text from an agent cannot change the terminal
// and cannot make a second line.
func safeLive(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, s)
}

// writeLive prints one event as one line of the live log: time, node, kind, and text.
// The node, the kind, and the text are made safe first. It does nothing when Deps.Live is nil.
// A write error is ignored, because the log file is the record.
func (d *Deps) writeLive(clock, node, kind, text string) {
	if d.Live == nil {
		return
	}
	if node == "" {
		node = "-"
	}
	_, _ = fmt.Fprintf(d.Live, "%s  %-26s  %-8s  %s\n", clock, safeLive(node), safeLive(kind), safeLive(text))
}

// writeEnd prints the last line of the live log, "driver ends: <reason>". The reason is made safe first.
// It does nothing when Deps.Live is nil.
func (d *Deps) writeEnd(reason string) {
	if d.Live == nil {
		return
	}
	_, _ = fmt.Fprintf(d.Live, "driver ends: %s\n", safeLive(reason))
}

// printHeader prints the first lines of the driver terminal: the run, the log file of the newest round,
// and the last earlier events of that log. The earlier events come only when the log has some.
func printHeader(run store.Run, d *Deps) {
	if d.Live == nil {
		return
	}
	n := 1
	latest, ok, err := store.LatestRound(run)
	if err == nil && ok {
		n = latest.N
	}
	logPath, err := filepath.Abs(run.LogPath(n))
	if err != nil {
		logPath = run.LogPath(n)
	}
	_, _ = fmt.Fprintf(d.Live, "forge drive: %s\n", run.ID)
	_, _ = fmt.Fprintf(d.Live, "log file: %s\n", logPath)
	lines, err := readLogTail(logPath)
	if err != nil || len(lines) == 0 {
		return
	}
	if len(lines) > earlierEvents {
		lines = lines[len(lines)-earlierEvents:]
	}
	_, _ = fmt.Fprintln(d.Live, "earlier events:")
	for _, l := range lines {
		d.writeLive(storedClock(l.TS), l.Node, l.Kind, l.Text)
	}
	_, _ = fmt.Fprintln(d.Live)
}

// storedClock returns the local time of a stored RFC 3339 time, or noClock when it cannot be read.
func storedClock(ts string) string {
	t, err := time.Parse(time.RFC3339, ts)
	if err != nil {
		return noClock
	}
	return t.Local().Format(clockFormat)
}

// readLogTail returns the lines of a round log that lie in its last 64 KB. Broken lines are skipped.
// A missing file has no lines and no error.
func readLogTail(path string) ([]store.LogLine, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("stat %s: %w", path, err)
	}
	var start int64
	if info.Size() > logTailBytes {
		start = info.Size() - logTailBytes
	}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return nil, fmt.Errorf("seek %s: %w", path, err)
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if start > 0 {
		// The first line of the tail may start in the middle of a line. Drop that part.
		i := bytes.IndexByte(data, '\n')
		if i < 0 {
			return nil, nil
		}
		data = data[i+1:]
	}
	var lines []store.LogLine
	for _, raw := range bytes.Split(data, []byte("\n")) {
		if len(bytes.TrimSpace(raw)) == 0 {
			continue
		}
		var l store.LogLine
		if err := json.Unmarshal(raw, &l); err != nil {
			continue
		}
		lines = append(lines, l)
	}
	return lines, nil
}

// endReason says why the loop ends, from the state of the newest round.
func endReason(run store.Run) string {
	latest, ok, err := store.LatestRound(run)
	switch {
	case err != nil:
		return "could not read the rounds: " + err.Error()
	case !ok:
		return "no round runs and no follow-up waits"
	case latest.Status == store.RoundStopped:
		return "round stopped: " + latest.StopReason
	case latest.Status == store.RoundDone:
		return "round done and no follow-up waits"
	}
	return "no round runs and no follow-up waits"
}
