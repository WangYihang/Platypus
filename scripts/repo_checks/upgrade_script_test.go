package repo_checks

import (
	"os/exec"
	"runtime"
	"testing"
)

func TestUpgradeScript(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a script for Linux")
	}
	if out, err := exec.Command("sh", "../upgrade.test.sh").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
