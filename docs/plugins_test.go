package docs

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// The guide of the security model lists every capability, in both languages.
func TestPluginSecurity_ListsEveryCapability(t *testing.T) {
	var want []string
	for _, c := range pluginbundle.AllCapabilityIDs {
		want = append(want, string(c))
	}
	block := regexp.MustCompile("(?s)```\n(log .+?)```")
	for _, path := range []string{"plugins/SECURITY.md", "zh/plugins/SECURITY.md"} {
		m := block.FindStringSubmatch(readDoc(t, path))
		if m == nil {
			t.Errorf("%s has no list of capabilities", path)
			continue
		}
		sameNames(t, path, strings.Fields(m[1]), want)
	}
}

// The guide for authors lists every host function an agent registers.
func TestPluginAuthors_ListsEveryHostFunction(t *testing.T) {
	const path = "plugins/AUTHORS.md"
	var got []string
	row := regexp.MustCompile("(?m)^\\| (`host_[^|]+)\\|")
	for _, m := range row.FindAllStringSubmatch(readDoc(t, path), -1) {
		for name := range strings.SplitSeq(m[1], "/") {
			got = append(got, strings.Trim(name, " `"))
		}
	}
	sameNames(t, path, got, plugin.HostFunctionNames())
}

func readDoc(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func sameNames(t *testing.T, path string, got, want []string) {
	t.Helper()
	got, want = slices.Sorted(slices.Values(got)), slices.Sorted(slices.Values(want))
	if !slices.Equal(got, want) {
		t.Errorf("%s lists %v, the code has %v", path, got, want)
	}
}
