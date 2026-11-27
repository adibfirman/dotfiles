package slot

import (
	"runtime"
	"testing"
)

// vmStatSample is vm_stat output with 16 KB pages: 12800 free, 51200 inactive, and 1600 speculative pages.
const vmStatSample = `Mach Virtual Memory Statistics: (page size of 16384 bytes)
Pages free:                               12800.
Pages active:                            300000.
Pages inactive:                           51200.
Pages speculative:                         1600.
Pages throttled:                              0.
Pages wired down:                        100000.
Pages purgeable:                              0.
`

// TestParseVMStat checks that free, inactive, speculative, and purgeable pages count as free memory.
func TestParseVMStat(t *testing.T) {
	got, err := parseVMStat(vmStatSample)
	if err != nil {
		t.Fatalf("parseVMStat: %v", err)
	}
	// (12800 + 51200 + 1600 + 0) pages * 16384 bytes = 1025 MB.
	if got != 1025 {
		t.Errorf("parseVMStat = %d MB, want 1025 MB", got)
	}
	if _, err := parseVMStat("no numbers here"); err == nil {
		t.Error("parseVMStat of bad text: got no error, want one")
	}
}

// TestProbeOnMac checks that the real probe works on macOS.
func TestProbeOnMac(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the probe uses macOS commands")
	}
	m, err := Probe()
	if err != nil {
		t.Fatalf("Probe: %v", err)
	}
	if m.Pressure != PressureNormal && m.Pressure != PressureWarn && m.Pressure != PressureCritical {
		t.Errorf("Pressure = %d, want 1, 2, or 4", m.Pressure)
	}
	if m.FreeMemMB <= 0 || m.FreeDiskMB <= 0 {
		t.Errorf("Probe = %+v, want free memory and free disk above 0", m)
	}
}
