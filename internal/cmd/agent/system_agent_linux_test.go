package agent

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestRootAgentPID(t *testing.T) {
	for name, c := range map[string]struct {
		cmdline, uid, nspid string
		want                int
	}{
		"of root":           {"/root/.platypus/agent/bin/platypus-agent\x00--detach\x00", "0", "42", 42},
		"of a user":         {"platypus-agent\x00", "1000", "42", 0},
		"in a container":    {"platypus-agent\x00", "0", "42\t1", 0},
		"dead":              {"", "0", "42", 0},
		"another program":   {"vi\x00platypus-agent\x00", "0", "42", 0},
		"from the download": {"/tmp/platypus-agent-aB3dEf\x00--detach\x00", "0", "42", 42},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			proc := filepath.Join(dir, "42")
			if err := os.Mkdir(proc, 0o700); err != nil {
				t.Fatal(err)
			}
			status := "Name:\tx\nUid:\t" + c.uid + "\t" + c.uid + "\t0\t0\nNSpid:\t" + c.nspid + "\nVmPeak:\t1 kB\n"
			for file, text := range map[string]string{"cmdline": c.cmdline, "status": status} {
				if err := os.WriteFile(filepath.Join(proc, file), []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			want := []int(nil)
			if c.want != 0 {
				want = []int{c.want}
			}
			if got := rootAgentPIDs(dir); !slices.Equal(got, want) {
				t.Errorf("pids = %d, want %d", got, want)
			}
		})
	}
}
