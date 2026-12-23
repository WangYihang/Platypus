//go:build windows

package plugin

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestRunTree_KillsChildren(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "cmd", "/c", "ping -t 127.0.0.77 > nul & rem")
	if err := runTree(cmd); err == nil {
		t.Fatal("no error from a command that was stopped")
	}
	out, err := exec.Command("powershell", "-NoProfile", "-Command",
		"@(Get-CimInstance Win32_Process -Filter \"Name='ping.exe'\" | Where-Object CommandLine -like '*127.0.0.77*').Count").Output()
	if err != nil || strings.TrimSpace(string(out)) != "0" {
		t.Errorf("ping processes left: %q, %v", out, err)
	}
}

func TestRunTree_CmdQuotes(t *testing.T) {
	var out strings.Builder
	cmd := exec.CommandContext(context.Background(), "cmd", "/c", `dir /b "C:\Program Files" && echo "a b"`)
	cmd.Stdout = &out
	if err := runTree(cmd); err != nil || !strings.Contains(out.String(), "Common Files") || !strings.Contains(out.String(), `"a b"`) {
		t.Errorf("%q, %v", out.String(), err)
	}
}
