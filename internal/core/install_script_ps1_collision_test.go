package core

import (
	"os/exec"
	"strings"
	"testing"
)

// The command one-liner and the served script each Add-Type a CA class, and the
// one-liner's `iwr | iex` runs both definitions in one process. Their names
// differ (PlatypusServerCACmd vs PlatypusServerCA), so defining both under
// $ErrorActionPreference='Stop' does not throw a duplicate-type error.
//
// PowerShell 7 on Linux is the floor here; a definition that compiles on it
// compiles on Windows PowerShell 5.1 too, where the collision was. (The 5.1
// run itself stays on the by-hand check before release.) Were the names the
// same again, the second Add-Type would throw and this test would fail.
func TestPS1_CAClasses_NoCollision(t *testing.T) {
	pwsh, err := exec.LookPath("pwsh")
	if err != nil {
		t.Skip("no pwsh on this host")
	}
	script := "$ErrorActionPreference='Stop'\n" +
		ps1ServerCACmdSafe + "\n" + // the command one-liner's class
		"Add-Type @'\n" + ps1ServerCAClass + "\n'@\n" + // the served script's class
		"Write-Output PLATYPUS_OK\n"
	out, err := exec.Command(pwsh, "-NoProfile", "-NonInteractive", "-Command", script).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "PLATYPUS_OK") {
		t.Fatalf("defining both CA classes in one process failed: err=%v\n%s", err, out)
	}
}
