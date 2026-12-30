package core

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The last part of the script starts the agent with the token in the
// environment, keeps its exit code, and leaves no token in the session.
func TestPS1_TokenIsNoArgument(t *testing.T) {
	pwsh, err := exec.LookPath("pwsh")
	if err != nil || runtime.GOOS == "windows" {
		t.Skip("no pwsh on this host, or Windows, where the agent below does not run")
	}
	got := renderInstallScriptPS1(testConsume(), testPinsWithCA, "distributor.example.com", false)
	_, start, ok := strings.Cut(got, "$env:PLATYPUS_INSTALL_TOKEN = ")
	if !ok {
		t.Fatal(got)
	}
	start, _, _ = strings.Cut("$env:PLATYPUS_INSTALL_TOKEN = "+start, "if ($Code)")
	agent := filepath.Join(t.TempDir(), "agent")
	if err := os.WriteFile(agent, []byte("#!/bin/sh\necho \"args=$*\"\necho \"token=$PLATYPUS_INSTALL_TOKEN\"\nexit 7\n"), 0o700); err != nil { //nolint:gosec // a program
		t.Fatal(err)
	}
	script := "$ErrorActionPreference = 'Stop'; $Bin = $env:AGENT; $Service = '--service', 'install'\n" +
		"$AgentHost = 'srv'; $AgentPort = '1'; $AgentServerKey = '-k'; $AgentToken = 'plt_secret'\n" +
		start + "\nWrite-Output \"left=$env:PLATYPUS_INSTALL_TOKEN code=$Code\"\n"
	cmd := exec.Command(pwsh, "-NoProfile", "-Command", script)
	cmd.Env = append(os.Environ(), "AGENT="+agent)
	out, err := cmd.CombinedOutput()
	if want := "args=--service install --server srv:1 --server-key=-k\ntoken=plt_secret\nleft= code=7\n"; err != nil || string(out) != want {
		t.Errorf("%v\ngot  %q\nwant %q", err, out, want)
	}
}
