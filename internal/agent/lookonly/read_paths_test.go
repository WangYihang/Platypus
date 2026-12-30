package lookonly

import "testing"

// Every look-only-allowed method must be classified exactly once: either it
// reads through the fs host functions and has a read-path row, or it does not
// touch them and is listed in noFSMethods. A reader added to
// allowedPluginMethods later then cannot slip through unbounded — the build's
// test run fails until it is placed.
func TestEveryAllowedMethodClassified(t *testing.T) {
	for plugin, methods := range allowedPluginMethods {
		for method := range methods {
			_, _, _, hasRow := ReadRule(plugin, method)
			noFS := TouchesNoFS(plugin, method)
			switch {
			case hasRow && noFS:
				t.Errorf("%s/%s is in BOTH the read-path table and noFSMethods; it must be one", plugin, method)
			case !hasRow && !noFS:
				t.Errorf("%s/%s is look-only-allowed but unclassified: give it a read-path row in lookOnlyReadPaths, or list it in noFSMethods if it never touches the fs host functions", plugin, method)
			}
		}
	}
}

// Neither map may name a method that is not look-only-allowed: a stray row
// would be dead, and worse, hint that a non-allowed method is reachable.
func TestNoStrayReadRows(t *testing.T) {
	check := func(kind string, m map[string]map[string]bool) {
		for plugin, methods := range m {
			for method := range methods {
				if !allowedPluginMethods[plugin][method] {
					t.Errorf("%s names %s/%s, which is not look-only-allowed", kind, plugin, method)
				}
			}
		}
	}
	// read table
	for plugin, methods := range lookOnlyReadPaths {
		for method := range methods {
			if !allowedPluginMethods[plugin][method] {
				t.Errorf("lookOnlyReadPaths names %s/%s, which is not look-only-allowed", plugin, method)
			}
		}
	}
	check("noFSMethods", noFSMethods)
}

// A content-only split must still allow looking, and a look-only (metadata)
// row must carry no content paths — guard the shape of the hand-written rows.
func TestReadRuleShapes(t *testing.T) {
	// sys-files-read: look anywhere, read nothing.
	look, content, anyLook, ok := ReadRule("com.platypus.sys-files-read", "stat")
	if !ok || !anyLook || len(content) != 0 {
		t.Errorf("sys-files-read/stat: anyLook=%v content=%v want anyLook, no content", anyLook, content)
	}
	_ = look
	// credential-files: look widely, but read the content of /etc/passwd only
	// (needed to find home directories outside /home and /root); the credential
	// files themselves stay where-not-what.
	_, content, _, ok = ReadRule("com.platypus.sys-credential-files-linux", "collect_credential_files")
	if !ok || len(content) != 1 || content[0] != "/etc/passwd" {
		t.Errorf("credential-files: content=%v, want only [/etc/passwd]", content)
	}
	// ssh keys: both looking and (some) content allowed. That content is a
	// proper subset of what may be looked at (private keys look-only) is
	// checked against the matcher in the plugin package.
	look, content, _, ok = ReadRule("com.platypus.sys-ssh-audit-linux", "collect_ssh_keys")
	if !ok || len(content) == 0 || len(look) == 0 {
		t.Errorf("ssh keys: want both look and content non-empty, got look=%d content=%d", len(look), len(content))
	}
}
