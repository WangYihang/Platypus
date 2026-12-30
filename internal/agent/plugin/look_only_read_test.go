package plugin

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/agent/lookonly"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// realpath mirrors what the openat walk gives as the resolved path: symlinks
// followed. /proc/net is a symlink to self/net, so a reader asking for
// /proc/net/tcp reaches /proc/<pid>/net/tcp, and the table entry resolves the
// same way — the match is on those real paths, as in production.
func realpath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

func lookCtx(id, method string, manifestPaths ...string) *pluginCtx {
	caps := pluginbundle.ManifestCapabilities{}
	if len(manifestPaths) > 0 {
		caps.FSRead = &pluginbundle.CapFSReadSpec{Paths: manifestPaths}
	}
	pctx := &pluginCtx{id: id, manifest: &pluginbundle.Manifest{ID: id, Capabilities: caps}}
	pctx.setMethod(method)
	return pctx
}

// The read-path table bounds each allowed reader to the paths and the function
// class its one job needs, refuses the sensitive parts of /proc outright, and
// refuses a method with no row.
func TestLookOnlyReadCheck(t *testing.T) {
	lookonly.SetActive(true)
	t.Cleanup(func() { lookonly.SetActive(false) })

	Ls, St, Rl, C := opListDir, opStat, opReadlink, opRead
	cases := []struct {
		name, id, method, path string
		op                     readOp
		ok                     bool
	}{
		// sys-files-read: look anywhere, read no content.
		{"files-read look any", "com.platypus.sys-files-read", "list_dir", "/var/lib/whatever", Ls, true},
		{"files-read stat shadow", "com.platypus.sys-files-read", "stat", "/etc/shadow", St, true},
		{"files-read no content", "com.platypus.sys-files-read", "stat", "/etc/shadow", C, false},

		// credential-files: where, not what.
		{"cred look aws", "com.platypus.sys-credential-files-linux", "collect_credential_files", "/home/u/.aws/credentials", St, true},
		{"cred no content", "com.platypus.sys-credential-files-linux", "collect_credential_files", "/home/u/.aws/credentials", C, false},
		{"cred outside list", "com.platypus.sys-credential-files-linux", "collect_credential_files", "/var/secret", St, false},

		// ssh: public/authorized/config content allowed; private keys look-only.
		{"ssh pub content", "com.platypus.sys-ssh-audit-linux", "collect_ssh_keys", "/home/u/.ssh/id_rsa.pub", C, true},
		{"ssh authorized content", "com.platypus.sys-ssh-audit-linux", "collect_ssh_keys", "/home/u/.ssh/authorized_keys", C, true},
		{"ssh privkey no content", "com.platypus.sys-ssh-audit-linux", "collect_ssh_keys", "/home/u/.ssh/id_rsa", C, false},
		{"ssh privkey look ok", "com.platypus.sys-ssh-audit-linux", "collect_ssh_keys", "/home/u/.ssh/id_rsa", St, true},
		{"ssh host key no content", "com.platypus.sys-ssh-audit-linux", "collect_ssh_keys", "/etc/ssh/ssh_host_ed25519_key", C, false},
		{"ssh host key look ok", "com.platypus.sys-ssh-audit-linux", "collect_ssh_keys", "/etc/ssh/ssh_host_ed25519_key", St, true},
		{"ssh sshd_config content", "com.platypus.sys-ssh-audit-linux", "collect_ssh_config", "/etc/ssh/sshd_config", C, true},

		// net: /proc/net (a symlink to self/net) and status content ok; passwd
		// ok. /proc/net/tcp is given as its real path, as the walk reaches it
		// and the table entry resolves to it.
		{"net tcp content", "com.platypus.sys-net-linux", "list_connections", realpath("/proc/net/tcp"), C, true},
		{"net status content", "com.platypus.sys-net-linux", "list_connections", "/proc/1234/status", C, true},
		{"net passwd content", "com.platypus.sys-net-linux", "list_connections", "/etc/passwd", C, true},

		// net fd give-back: listdir of the fd dir and readlink of an entry are
		// allowed for the socket readers that map a socket to its process, but
		// not stat or content, and not for any other plugin or method.
		{"net fd listdir ok", "com.platypus.sys-net-linux", "list_listeners", "/proc/1234/fd", Ls, true},
		{"net fd readlink ok", "com.platypus.sys-net-linux", "list_connections", "/proc/1234/fd/3", Rl, true},
		{"net fd stat refused", "com.platypus.sys-net-linux", "list_connections", "/proc/1234/fd/3", St, false},
		{"net fd content refused", "com.platypus.sys-net-linux", "list_connections", "/proc/1234/fd/3", C, false},
		{"net fd self readlink ok", "com.platypus.sys-net-linux", "list_listeners", "/proc/self/fd/7", Rl, true},
		{"net environ still refused", "com.platypus.sys-net-linux", "list_connections", "/proc/1/environ", Rl, false},
		// net-security maps sockets to programs the same way, so it gets the
		// same narrow fd give-back (listdir + readlink only).
		{"net-sec fd listdir ok", "com.platypus.sys-net-security-linux", "collect_network_security", "/proc/1234/fd", Ls, true},
		{"net-sec fd readlink ok", "com.platypus.sys-net-security-linux", "collect_network_security", "/proc/1234/fd/3", Rl, true},
		{"net-sec fd stat refused", "com.platypus.sys-net-security-linux", "collect_network_security", "/proc/1234/fd/3", St, false},
		{"net-sec fd content refused", "com.platypus.sys-net-security-linux", "collect_network_security", "/proc/1234/fd/3", C, false},
		{"net-sec environ still refused", "com.platypus.sys-net-security-linux", "collect_network_security", "/proc/1/environ", Rl, false},
		{"procs fd listdir refused", "com.platypus.sys-procs-linux", "process_list", "/proc/1234/fd", Ls, false},
		{"files-read fd readlink refused", "com.platypus.sys-files-read", "readlink", "/proc/1234/fd/3", Rl, false},

		// git-repos: .git/config content allowed (remotes); home stat'd.
		{"git config content", "com.platypus.sys-git-repos-linux", "collect_git_repos", "/home/u/proj/.git/config", C, true},
		{"git home look", "com.platypus.sys-git-repos-linux", "collect_git_repos", "/home/u/proj", St, true},

		// Sensitive /proc refused for every reader, whatever the row.
		{"environ refused (procs)", "com.platypus.sys-procs-linux", "process_list", "/proc/1/environ", C, false},
		{"self environ refused", "com.platypus.sys-procs-linux", "process_list", "/proc/self/environ", St, false},
		{"mem refused", "com.platypus.sys-procs-linux", "process_list", "/proc/9/mem", C, false},
		{"task fd refused", "com.platypus.sys-procs-linux", "process_list", "/proc/9/task/10/fd/1", St, false},
		{"procs status ok", "com.platypus.sys-procs-linux", "process_list", "/proc/9/status", C, true},

		// No row → refused.
		{"unknown method", "com.platypus.sys-net-linux", "totally_unknown", "/proc/net/tcp", C, false},
		{"unknown plugin", "com.platypus.sys-made-up", "x", "/etc/hostname", St, false},
	}
	for _, c := range cases {
		pctx := lookCtx(c.id, c.method)
		err := pctx.lookOnlyReadCheck(c.path, c.path, c.op)
		if (err == nil) != c.ok {
			t.Errorf("%s: check(%q, op=%v) err=%v, want ok=%v", c.name, c.path, c.op, err, c.ok)
		}
		if err != nil && !strings.Contains(err.Error(), lookonly.RefuseCode) {
			t.Errorf("%s: refusal should name %q: %v", c.name, lookonly.RefuseCode, err)
		}
	}
}

// Off a look-only host the check is a no-op: readers behave exactly as before.
func TestLookOnlyReadCheck_InactiveAllowsEverything(t *testing.T) {
	lookonly.SetActive(false)
	pctx := lookCtx("com.platypus.sys-net-linux", "list_connections")
	for _, p := range []string{"/proc/1/environ", "/etc/shadow", "/anything"} {
		if err := pctx.lookOnlyReadCheck(p, p, opRead); err != nil {
			t.Fatalf("inactive mode refused %q: %v", p, err)
		}
	}
}

// A reader whose manifest fs.read is wide ("/") is still bound by the agent's
// table under look-only: the manifest being wider changes nothing.
func TestLookOnlyReadCheck_WiderManifestChangesNothing(t *testing.T) {
	lookonly.SetActive(true)
	t.Cleanup(func() { lookonly.SetActive(false) })
	// sys-net with a manifest that would allow everything.
	pctx := lookCtx("com.platypus.sys-net-linux", "list_connections", "/")
	if err := pctx.lookOnlyReadCheck("/etc/shadow", "/etc/shadow", opRead); err == nil {
		t.Fatal("wide manifest let a non-table path through under look-only")
	}
	// The table paths still work.
	tcp := realpath("/proc/net/tcp")
	if err := pctx.lookOnlyReadCheck(tcp, tcp, opRead); err != nil {
		t.Fatalf("table path refused: %v", err)
	}
}

// Content a reader may read must be a subset of what it may look at: no reading
// bytes of a file you cannot even see.
func TestLookOnlyContentSubsetOfLook(t *testing.T) {
	lookonly.SetActive(true)
	t.Cleanup(func() { lookonly.SetActive(false) })
	for id, byMethod := range lookOnlyReadContentSamples {
		for method, samples := range byMethod {
			pctx := lookCtx(id, method)
			for _, p := range samples {
				if err := pctx.lookOnlyReadCheck(p, p, opRead); err != nil {
					continue // not a content path here; nothing to check
				}
				if err := pctx.lookOnlyReadCheck(p, p, opStat); err != nil {
					t.Errorf("%s/%s: %q is content-readable but not lookable: %v", id, method, p, err)
				}
			}
		}
	}
}

// Representative content paths per reader, used by the subset invariant above.
var lookOnlyReadContentSamples = map[string]map[string][]string{
	"com.platypus.sys-ssh-audit-linux": {
		"collect_ssh_keys": {"/home/u/.ssh/id_rsa.pub", "/home/u/.ssh/authorized_keys", "/etc/passwd"},
	},
	"com.platypus.sys-net-linux": {
		"list_connections": {"/proc/net/tcp", "/proc/1/status", "/etc/passwd"},
	},
	"com.platypus.sys-git-repos-linux": {
		"collect_git_repos": {"/home/u/p/.git/config", "/etc/passwd"},
	},
}

// The /proc/<pid>/fd readlink give-back answers only socket links, so the two
// socket readers map a socket to its process without disclosing the path of any
// other open file a process holds.
func TestFDReadlinkWithheld(t *testing.T) {
	cases := []struct {
		name         string
		active       bool
		link, target string
		wantWithheld bool
	}{
		{"socket answered", true, "/proc/1234/fd/3", "socket:[45678]", false},
		{"self socket answered", true, "/proc/self/fd/7", "socket:[1]", false},
		{"task socket answered", true, "/proc/9/task/10/fd/1", "socket:[2]", false},
		{"open file withheld", true, "/proc/1234/fd/3", "/etc/shadow", true},
		{"pipe withheld", true, "/proc/1234/fd/0", "pipe:[99]", true},
		{"anon inode withheld", true, "/proc/1234/fd/4", "anon_inode:[eventfd]", true},
		{"inactive answers anything", false, "/proc/1234/fd/3", "/etc/shadow", false},
		{"non-fd link unaffected", true, "/etc/alternatives/x", "/usr/bin/x", false},
	}
	for _, c := range cases {
		if got := fdReadlinkWithheld(c.active, c.link, c.target); got != c.wantWithheld {
			t.Errorf("%s: fdReadlinkWithheld(%v,%q,%q)=%v want %v",
				c.name, c.active, c.link, c.target, got, c.wantWithheld)
		}
	}
}

// macOS reaches files through /private firmlinks; a table entry written with
// the everyday name must match the real path. (Table test: the mapping is
// GOOS-guarded, so it is exercised here with an explicit goos.)
func TestFirmlinkAliasFor(t *testing.T) {
	cases := []struct{ goos, in, want string }{
		{"darwin", "/private/etc/ssh/sshd_config", "/etc/ssh/sshd_config"},
		{"darwin", "/private/var/db/x", "/var/db/x"},
		{"darwin", "/private/etc", "/etc"},
		{"darwin", "/etc/passwd", ""},     // not under /private
		{"darwin", "/privateer/x", ""},    // not a firmlink segment
		{"linux", "/private/etc/ssh", ""}, // only macOS
	}
	for _, c := range cases {
		if got := firmlinkAliasFor(c.goos, c.in); got != c.want {
			t.Errorf("firmlinkAliasFor(%q,%q)=%q want %q", c.goos, c.in, got, c.want)
		}
	}
	// A glob entry /etc/ssh/*.pub matches the /private form via the alias.
	pctx := lookCtx("com.platypus.sys-ssh-audit-linux", "collect_ssh_keys")
	if firmlinkAliasFor("darwin", "/private/etc/ssh/host.pub") != "/etc/ssh/host.pub" {
		t.Fatal("alias precondition")
	}
	if !pctx.matchesReadGlob("/etc/ssh/host.pub", []string{"/etc/ssh/*.pub"}) {
		t.Fatal("glob should match the everyday path")
	}
}
