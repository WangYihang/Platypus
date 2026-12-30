package lookonly

import (
	"os"
	"slices"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// The host_command report table must hold exactly the commands the signed
// manifest pins — no more, no fewer — and each as the manifest spells it. If a
// manifest command is added, removed or changed (a new flag, a different query),
// this fails, so the look-only allowlist is a deliberate, audited snapshot of
// the manifest rather than something that drifts from it. (The gate re-checks
// the manifest command at call time against this same table.)
func TestCommandTable_MatchesManifests(t *testing.T) {
	cases := []struct {
		path, id string
	}{
		{"../../server/sysplugins/embedded/system-plugins/com.platypus.sys-databases-linux/1.0.0/plugin.yaml", "com.platypus.sys-databases-linux"},
		{"../../server/sysplugins/embedded/system-plugins/com.platypus.sys-web-servers-linux/1.0.0/plugin.yaml", "com.platypus.sys-web-servers-linux"},
	}
	for _, c := range cases {
		b, err := os.ReadFile(c.path)
		if err != nil {
			t.Fatalf("%s: %v", c.id, err)
		}
		var m pluginbundle.Manifest
		if err := yaml.Unmarshal(b, &m); err != nil {
			t.Fatalf("%s: %v", c.id, err)
		}
		rules := commandTable[c.id]["report"]
		if len(rules) != len(m.Capabilities.Commands) {
			t.Fatalf("%s: table has %d report rules, manifest has %d commands", c.id, len(rules), len(m.Capabilities.Commands))
		}
		// Every manifest command is in the table (by program list and args), and
		// the gate allows it.
		for _, mc := range m.Capabilities.Commands {
			found := false
			for _, r := range rules {
				fa, ok := r.args.(fixedArgs)
				if r.via == ViaCommand && ok && slices.Equal(r.programs, mc.Program) && slices.Equal([]string(fa), mc.Args) {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("%s: manifest command %q is not in the look-only table (program %v)", c.id, mc.Name, mc.Program)
			}
			if reason := CheckFixedCommand(c.id, "report", mc.Program, mc.Args); reason != "" {
				t.Errorf("%s: gate refused manifest command %q: %s", c.id, mc.Name, reason)
			}
		}
		// Every table rule corresponds to a manifest command, so the table never
		// allows one the manifest has dropped.
		for _, r := range rules {
			fa := r.args.(fixedArgs)
			found := false
			for _, mc := range m.Capabilities.Commands {
				if slices.Equal(r.programs, mc.Program) && slices.Equal([]string(fa), mc.Args) {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("%s: table rule for %v is not in the manifest", c.id, r.programs)
			}
		}
	}
}

// A tampered host_command (an extra argument, a different program) is refused.
func TestCheckFixedCommand_Tampering(t *testing.T) {
	const id = "com.platypus.sys-databases-linux"
	// redis INFO, as the manifest has it, is allowed.
	redis := []string{"-h", "127.0.0.1", "-p", "6379", "INFO"}
	if CheckFixedCommand(id, "report", []string{"/usr/bin/redis-cli", "/usr/local/bin/redis-cli", "/usr/bin/valkey-cli"}, redis) != "" {
		t.Error("the manifest's redis command was refused")
	}
	bad := [][2]any{
		{[]string{"/usr/bin/redis-cli"}, redis}, // program list narrowed
		{[]string{"/usr/bin/redis-cli", "/usr/local/bin/redis-cli", "/usr/bin/valkey-cli"}, append(slices.Clone(redis), "KEYS", "*")},              // extra args
		{[]string{"/usr/bin/redis-cli", "/usr/local/bin/redis-cli", "/usr/bin/valkey-cli"}, []string{"-h", "127.0.0.1", "-p", "6379", "SHUTDOWN"}}, // acting
	}
	for _, c := range bad {
		if CheckFixedCommand(id, "report", c[0].([]string), c[1].([]string)) == "" {
			t.Errorf("a tampered host_command was allowed: %v", c[1])
		}
	}
}
