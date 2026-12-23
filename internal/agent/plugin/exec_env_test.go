package plugin

import "testing"

func TestCheckEnv(t *testing.T) {
	t.Setenv("PATH", "/opt/agent/bin:/usr/bin")
	one := []string{"/usr/bin/docker"}
	for _, tc := range []struct {
		name, value string
		ok          bool
	}{
		// What the bundled plugins set.
		{"LC_ALL", "C", true},
		{"DOCKER_HOST", "unix:///var/run/docker.sock", true},
		{"PATH", "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin", true},
		{"PATH", "/usr/sbin:/usr/bin:/sbin:/bin", true},
		{"PATH", "/opt/agent/bin:/usr/bin", true}, // the agent's own
		{"PATH", "/tmp:/usr/bin", false},
		{"PATH", "/usr/bin:", false}, // the current directory
		{"PATH", "/usr/bin/../../tmp", false},
		{"Path", "/tmp", false},
		{"LD_PRELOAD", "/tmp/x.so", false},
		{"ld_preload", "/tmp/x.so", false},
		{"LD_LIBRARY_PATH", "/tmp", false},
		{"DYLD_INSERT_LIBRARIES", "/tmp/x.dylib", false},
		{"GCONV_PATH", "/tmp", false},
		{"BASH_ENV", "/tmp/x", false},
		{"BASH_FUNC_ls%%", "() { :; }", false},
		{"PATH=/tmp:", "/usr/bin", false},
		{"", "x", false},
		{"OLD_PWD", "x", true},
	} {
		env := map[string]string{tc.name: tc.value}
		if err := checkEnv(one, env); (err == nil) != tc.ok {
			t.Errorf("%s=%s: %v, want ok=%v", tc.name, tc.value, err, tc.ok)
		}
		if err := checkEnv([]string{"*"}, env); err != nil {
			t.Errorf("%s=%s with *: %v", tc.name, tc.value, err)
		}
	}
}
