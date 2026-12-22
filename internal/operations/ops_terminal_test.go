package operations

import (
	"slices"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/apierror"
)

func TestDefaultShellChain(t *testing.T) {
	cases := []struct {
		os   string
		want []string
	}{
		{"linux", []string{"/bin/bash", "/bin/sh"}},
		{"LINUX", []string{"/bin/bash", "/bin/sh"}},
		{"  linux  ", []string{"/bin/bash", "/bin/sh"}},
		{"freebsd", []string{"/bin/bash", "/bin/sh"}},
		{"", []string{"/bin/bash", "/bin/sh"}},
		{"darwin", []string{"/bin/zsh", "/bin/bash", "/bin/sh"}},
		{"windows", []string{"powershell.exe", "cmd.exe"}},
	}
	for _, c := range cases {
		got := defaultShellChain(c.os)
		if !slices.Equal(got, c.want) {
			t.Errorf("defaultShellChain(%q) = %v, want %v", c.os, got, c.want)
		}
	}
}

func TestResolveShells(t *testing.T) {
	// A named shell is used alone, verbatim.
	got, err := resolveShells("/usr/bin/fish", "linux")
	if err != nil {
		t.Fatalf("resolveShells named: %v", err)
	}
	if !slices.Equal(got, []string{"/usr/bin/fish"}) {
		t.Errorf("named shell = %v, want [/usr/bin/fish]", got)
	}

	// No shell takes the per-OS chain.
	got, err = resolveShells("", "windows")
	if err != nil {
		t.Fatalf("resolveShells default: %v", err)
	}
	if !slices.Equal(got, []string{"powershell.exe", "cmd.exe"}) {
		t.Errorf("default windows = %v", got)
	}

	// An invalid named shell is refused with apierror.CodeInvalidArgument.
	if _, err := resolveShells("bad\nshell", "linux"); KindOf(err) != apierror.CodeInvalidArgument {
		t.Errorf("newline shell: kind = %v, want apierror.CodeInvalidArgument", KindOf(err))
	}
}

func TestValidateShell(t *testing.T) {
	ok := []string{"/bin/bash", "/bin/sh", "powershell.exe", "/usr/local/bin/fish"}
	for _, s := range ok {
		if err := validateShell(s); err != nil {
			t.Errorf("validateShell(%q) = %v, want nil", s, err)
		}
	}
	bad := map[string]string{
		"empty":           "",
		"newline":         "/bin/sh\n",
		"carriage return": "/bin/sh\r",
		"null":            "/bin/\x00sh",
		"leading space":   " /bin/sh",
		"trailing space":  "/bin/sh ",
		"too long":        "/" + strings.Repeat("a", 300),
	}
	for name, s := range bad {
		if err := validateShell(s); err == nil {
			t.Errorf("validateShell %s (%q) = nil, want error", name, s)
		}
	}
}
