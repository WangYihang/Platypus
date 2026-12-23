//go:build linux

package plugin_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// TestSysDevtoolsLinux_Scope: of all programs the plugin may only start rpm,
// and it may read no home and no directory of programs as a whole.
func TestSysDevtoolsLinux_Scope(t *testing.T) {
	m := sourceManifest(t, "sys-devtools-linux")
	if got := m.Capabilities.Exec.Commands; !slices.Equal(got, []string{"/usr/bin/rpm"}) {
		t.Errorf("commands = %v", got)
	}
	for _, p := range m.Capabilities.FSRead.Paths {
		if strings.HasSuffix(p, "/**") || strings.HasSuffix(p, "/") || slices.Contains([]string{"/home", "/root", "/usr", "/opt"}, p) {
			t.Errorf("%s: everything below a directory", p)
		}
	}
}

// TestSysDevtoolsLinux_Collects compares the plugin with what the tools of
// this machine say themselves.
func TestSysDevtoolsLinux_Collects(t *testing.T) {
	const id = "com.platypus.sys-devtools-linux"
	reg := installSourceInventoryPluginCaps(t, "sys-devtools-linux", id, "sys_devtools_linux.wasm", []pluginbundle.CapabilityID{"exec", "fs.read"})
	home, err := os.MkdirTemp("/home", "platypus-devtools-test-")
	if err != nil {
		t.Skipf("cannot create a home in /home: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	if err := os.MkdirAll(filepath.Join(home, ".pyenv/versions/3.12.1/bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	// A FIFO in place of a setting must not block the agent.
	if out, err := exec.Command("mkfifo", filepath.Join(home, ".pyenv/version")).CombinedOutput(); err != nil {
		t.Skipf("mkfifo: %v: %s", err, out)
	}

	items, _ := collectAll(t, reg, id, "collect_devtools", 3)
	inHome := false
	defaults := map[string]map[string]any{}
	for _, it := range items["tool"] {
		tool, _ := it["tool"].(string)
		switch {
		case it["user"] == filepath.Base(home):
			inHome = it["version"] == "3.12.1" && it["source"] == "pyenv"
		case it["user"] == "" && it["default"] == true:
			defaults[tool] = it
		}
		t.Logf("%v %v %v %v %v %v", it["tool"], it["version"], it["default"], it["source"], it["path"], it["user"])
	}
	if !inHome {
		t.Error("the version in the home was not found")
	}
	number := regexp.MustCompile(`\d+(\.\d+)+`)
	for _, tool := range []string{"python", "node", "java", "php", "perl", "git", "docker", "gcc", "clang", "make", "cmake", "ninja"} {
		it := defaults[tool]
		if it == nil || it["version"] == "" {
			t.Logf("%s: %v", tool, it)
			continue
		}
		name := map[string]string{"python": "python3"}[tool]
		if name == "" {
			name = tool
		}
		var program string
		for _, dir := range []string{"/usr/local/sbin", "/usr/local/bin", "/usr/sbin", "/usr/bin"} {
			if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
				program = filepath.Join(dir, name)
				break
			}
		}
		cmd := exec.Command(program, "--version")
		cmd.Env = []string{"PATH=/usr/local/bin:/usr/bin:/bin", "HOME=/nonexistent"}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Logf("%s does not run: %v", tool, err)
			continue
		}
		version, _ := it["version"].(string)
		if says := number.FindString(string(out)); !strings.HasPrefix(version, says) && !strings.HasPrefix(says, version) {
			t.Errorf("%s: %s; it says %s", tool, version, says)
		}
	}
	t.Logf("warnings %v", items["warning"])
}
