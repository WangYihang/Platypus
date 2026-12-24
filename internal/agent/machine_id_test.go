package agent

import (
	"os"
	"runtime"
	"strings"
	"testing"
)

// It is what the sys-info plugin reports and the web UI tells to paste.
func TestMachineIDIsTheFile(t *testing.T) {
	b, err := os.ReadFile("/etc/machine-id")
	if runtime.GOOS != "linux" || err != nil {
		t.Skip("no /etc/machine-id")
	}
	if got := MachineID(); got != strings.TrimSpace(string(b)) {
		t.Fatalf("machine id %q, want %q", got, b)
	}
}
