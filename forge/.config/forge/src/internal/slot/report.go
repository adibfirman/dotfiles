package slot

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"sort"
	"strings"
)

// reportClasses is the order of the classes in the report.
var reportClasses = []Class{ClassLight, ClassMedium, ClassHeavy, ClassCI}

// Report reads the slot log and writes a summary. For each class it writes the jobs done, the class cost,
// the peak memory p50 and max, and the jobs that gave up. Then it writes how often each wait reason came.
func Report(logPath string, out io.Writer) error {
	f, err := os.Open(logPath)
	if errors.Is(err, fs.ErrNotExist) {
		fmt.Fprintln(out, "No slot log yet.")
		return nil
	}
	if err != nil {
		return fmt.Errorf("slot: open the log: %w", err)
	}
	defer f.Close()
	peaks := map[Class][]int{}
	gaveUp := map[Class]int{}
	reasons := map[string]int{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var e Event
		if json.Unmarshal(sc.Bytes(), &e) != nil {
			continue
		}
		switch e.Kind {
		case EventDone:
			peaks[e.Class] = append(peaks[e.Class], e.PeakMB)
		case EventGaveUp:
			gaveUp[e.Class]++
		case EventWait:
			reasons[reasonKind(e.Reason)]++
		}
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("slot: read the log: %w", err)
	}
	fmt.Fprintf(out, "%-7s %5s %9s %9s %9s %8s\n", "class", "done", "cost_MB", "p50_MB", "max_MB", "gave_up")
	for _, c := range reportClasses {
		p := append([]int(nil), peaks[c]...)
		sort.Ints(p)
		p50, top := 0, 0
		if len(p) > 0 {
			p50, top = p[(len(p)-1)/2], p[len(p)-1]
		}
		fmt.Fprintf(out, "%-7s %5d %9d %9d %9d %8d\n", c, len(p), Costs[c].MemMB, p50, top, gaveUp[c])
	}
	fmt.Fprintln(out)
	fmt.Fprintln(out, "Why jobs waited:")
	if len(reasons) == 0 {
		fmt.Fprintln(out, "- no job waited")
		return nil
	}
	kinds := make([]string, 0, len(reasons))
	for k := range reasons {
		kinds = append(kinds, k)
	}
	sort.Slice(kinds, func(i, j int) bool {
		if reasons[kinds[i]] != reasons[kinds[j]] {
			return reasons[kinds[i]] > reasons[kinds[j]]
		}
		return kinds[i] < kinds[j]
	})
	for _, k := range kinds {
		fmt.Fprintf(out, "- %s: %d\n", k, reasons[k])
	}
	return nil
}

// reasonKind returns the kind of a wait reason with no numbers in it, so each kind is counted once.
func reasonKind(reason string) string {
	switch {
	case strings.HasPrefix(reason, "an older job goes first"):
		return "an older job goes first"
	case strings.Contains(reason, "jobs run, and the limit is"):
		return "the job limit is full"
	case strings.HasPrefix(reason, "a ") && strings.Contains(reason, "MB is reserved"):
		return "the memory budget is full"
	case strings.HasPrefix(reason, "the computer is low on memory"):
		return "the computer is low on memory"
	case strings.HasPrefix(reason, "the disk is almost full"):
		return "the disk is almost full"
	}
	return reason
}
