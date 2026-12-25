package sshserve

import "testing"

func TestNoFailureLooksLikeSuccess(t *testing.T) {
	for code, want := range map[int]int{0: 0, 7: 7, 300: 300, 256: 255, 512: 255} {
		if got, _ := howEnded(nil, code); got != want {
			t.Errorf("a program that ended with %d gives %d, not %d", code, got, want)
		}
	}
}

func TestWhatACommandIs(t *testing.T) {
	for command, want := range map[string][2]bool{ // needsBegin, readsCommands
		"": {false, true}, "powershell": {false, true}, " PowerShell.exe ": {false, true}, "cmd": {false, true},
		"powershell -NoProfile -ExecutionPolicy Bypass -Command -": {false, true}, "powershell.exe -nologo": {false, true}, "powershell -File -": {false, true},
		"powershell -NoProfile x.ps1": {}, "powershell -NoProfile -File x.ps1": {}, "powershell -": {}, "powershell -Command - x": {}, "powershell\nwhoami": {}, "powershell -Command x": {}, "cmd /c dir": {}, "whoami": {}, "[int]1": {}, "params": {}, "end-it": {true, false},
		"param($x) $x": {true, false}, "using namespace System": {true, false}, "\n[CmdletBinding()]param()": {true, false}, "# x": {true, false},
	} {
		if got := [2]bool{needsBegin.MatchString(command), readsCommands.MatchString(command)}; got != want {
			t.Errorf("%q: %v, want %v", command, got, want)
		}
	}
}
