package slot

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"syscall"
)

// Probe reads the memory pressure, the free memory, and the free disk of the home folder.
// It uses macOS commands, so it returns an error on another system. The caller then uses OpenMachine.
func Probe() (Machine, error) {
	out, err := exec.Command("/usr/sbin/sysctl", "-n", "kern.memorystatus_vm_pressure_level").Output()
	if err != nil {
		return Machine{}, fmt.Errorf("slot: read the memory pressure: %w", err)
	}
	level, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		return Machine{}, fmt.Errorf("slot: read the memory pressure %q: %w", out, err)
	}
	vm, err := exec.Command("/usr/bin/vm_stat").Output()
	if err != nil {
		return Machine{}, fmt.Errorf("slot: run vm_stat: %w", err)
	}
	freeMB, err := parseVMStat(string(vm))
	if err != nil {
		return Machine{}, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return Machine{}, fmt.Errorf("slot: find the home folder: %w", err)
	}
	var st syscall.Statfs_t
	if err := syscall.Statfs(home, &st); err != nil {
		return Machine{}, fmt.Errorf("slot: read the free disk: %w", err)
	}
	diskMB := int(st.Bavail * uint64(st.Bsize) / (1 << 20))
	return Machine{FreeMemMB: freeMB, FreeDiskMB: diskMB, Pressure: Pressure(level)}, nil
}

// pageSizeRe reads the page size from the first line of vm_stat.
var pageSizeRe = regexp.MustCompile(`page size of (\d+) bytes`)

// freePageRows are the vm_stat rows that count as free memory: free pages, and pages that macOS can take back at once.
var freePageRows = []string{"Pages free", "Pages inactive", "Pages speculative", "Pages purgeable"}

// parseVMStat returns the free memory in MB from the output of vm_stat.
func parseVMStat(out string) (int, error) {
	m := pageSizeRe.FindStringSubmatch(out)
	if m == nil {
		return 0, fmt.Errorf("slot: vm_stat has no page size")
	}
	pageSize, err := strconv.Atoi(m[1])
	if err != nil {
		return 0, fmt.Errorf("slot: vm_stat page size %q: %w", m[1], err)
	}
	pages, found := 0, 0
	for _, line := range strings.Split(out, "\n") {
		name, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		for _, row := range freePageRows {
			if strings.TrimSpace(name) != row {
				continue
			}
			n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimSpace(value), "."))
			if err != nil {
				return 0, fmt.Errorf("slot: vm_stat row %q: %w", row, err)
			}
			pages += n
			found++
		}
	}
	if found == 0 {
		return 0, fmt.Errorf("slot: vm_stat has no free page rows")
	}
	return pages * pageSize / (1 << 20), nil
}
