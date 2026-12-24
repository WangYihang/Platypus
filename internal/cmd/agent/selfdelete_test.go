package agent

import "testing"

func TestIsBootstrapTempPath(t *testing.T) {
	t.Setenv("HOME", "/home/alice")
	t.Setenv("PREFIX", "")
	cases := map[string]bool{
		"/tmp/platypus-agent-AbC123":                   true,
		"/var/tmp/platypus-agent-AbC123":               true,
		"/usr/local/bin/platypus-agent":                false,
		"/usr/local/bin/platypus-agent-AbC123":         false,
		"/home/alice/platypus-agent-AbC123":            true,
		"/home/alice/platypus-agent-AbC123/extra/file": false,
		"/some/random/dir/platypus-agent-AbC123":       false,
	}
	for path, want := range cases {
		if got := isBootstrapTempPath(path); got != want {
			t.Errorf("isBootstrapTempPath(%q) = %v, want %v", path, got, want)
		}
	}
}
