package plugin

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

func TestPathHasPrefix(t *testing.T) {
	cases := []struct {
		p, prefix string
		want      bool
	}{
		{"/etc/nginx", "/etc/nginx", true},
		{"/etc/nginx/foo", "/etc/nginx", true},
		{"/etc/nginx/foo/bar", "/etc/nginx", true},
		{"/etc/nginx2", "/etc/nginx", false}, // sibling, not descendant
		{"/etc", "/etc/nginx", false},
		{"/var/log", "/etc/nginx", false},
		// Root prefix is everyday "give the plugin full read access" —
		// this matches the system ListDir / Stat allowlist; without
		// the special case in pathHasPrefix it would deny every
		// non-root absolute path.
		{"/tmp/foo", "/", true},
		{"/etc/nginx/nginx.conf", "/", true},
		{"/", "/", true},
	}
	for _, tc := range cases {
		t.Run(tc.p+"|"+tc.prefix, func(t *testing.T) {
			if got := pathHasPrefix(tc.p, tc.prefix); got != tc.want {
				t.Errorf("got %v want %v", got, tc.want)
			}
		})
	}
}

func TestCheckFSReadPath(t *testing.T) {
	allowed := t.TempDir()
	other := t.TempDir()

	// File inside the allowed tree.
	fInside := filepath.Join(allowed, "ok.txt")
	if err := os.WriteFile(fInside, []byte("hi"), 0o600); err != nil {
		t.Fatalf("seed: %v", err)
	}
	// File outside.
	fOutside := filepath.Join(other, "secret.txt")
	if err := os.WriteFile(fOutside, []byte("nope"), 0o600); err != nil {
		t.Fatalf("seed: %v", err)
	}
	// Symlink under allowed pointing outside — must be rejected.
	linkPath := filepath.Join(allowed, "leak")
	if err := os.Symlink(fOutside, linkPath); err != nil {
		t.Skipf("symlink unsupported on this platform: %v", err)
	}

	pctx := &pluginCtx{manifest: &pluginbundle.Manifest{
		Capabilities: pluginbundle.ManifestCapabilities{FSRead: &pluginbundle.CapFSReadSpec{Paths: []string{allowed}}},
	}}

	cases := []struct {
		name    string
		path    string
		wantErr string
	}{
		{"inside", fInside, ""},
		{"outside", fOutside, "path_not_in_allowlist"},
		{"symlink-out", linkPath, "path_not_in_allowlist"},
		{"relative", "etc/nginx", "path_not_absolute"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := pctx.checkFSReadPath(tc.path)
			if tc.wantErr == "" {
				if err != nil {
					t.Errorf("unexpected: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("err = %v, want substring %q", err, tc.wantErr)
			}
		})
	}

	// Capability completely missing → denied even for in-tree paths.
	pctx2 := &pluginCtx{manifest: &pluginbundle.Manifest{}}
	if _, err := pctx2.checkFSReadPath(fInside); err == nil ||
		!strings.Contains(err.Error(), "capability_denied") {
		t.Errorf("expected capability_denied, got %v", err)
	}
}

func TestCheckFSReadPath_HomeRelative(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	allowedDir := filepath.Join(home, ".platypus")
	if err := os.MkdirAll(allowedDir, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	inside := filepath.Join(allowedDir, "reboot-command")
	if err := os.WriteFile(inside, []byte("echo hi"), 0o600); err != nil {
		t.Fatalf("seed: %v", err)
	}
	outside := filepath.Join(home, "secret.txt")
	if err := os.WriteFile(outside, []byte("no"), 0o600); err != nil {
		t.Fatalf("seed: %v", err)
	}
	pctx := &pluginCtx{manifest: &pluginbundle.Manifest{
		Capabilities: pluginbundle.ManifestCapabilities{FSRead: &pluginbundle.CapFSReadSpec{Paths: []string{"~/.platypus"}}},
	}}
	if got, err := pctx.checkFSReadPath(inside); err != nil || got != inside {
		t.Errorf("inside = (%q, %v), want (%q, nil)", got, err, inside)
	}
	if _, err := pctx.checkFSReadPath(outside); err == nil ||
		!strings.Contains(err.Error(), "path_not_in_allowlist") {
		t.Errorf("outside err = %v, want path_not_in_allowlist", err)
	}
}

// TestCheckFSReadPath_Glob covers the new path-glob support added in
// D3. Mixed allowlists (some literal, some glob) work together.
func TestCheckFSReadPath_Glob(t *testing.T) {
	root := t.TempDir()
	logs := filepath.Join(root, "logs")
	if err := os.MkdirAll(logs, 0o755); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(logs, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	hit := filepath.Join(logs, "app.log")
	miss := filepath.Join(logs, "app.txt")
	deep := filepath.Join(sub, "nested.log")
	for _, f := range []string{hit, miss, deep} {
		if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	cases := []struct {
		name     string
		patterns []string
		path     string
		ok       bool
	}{
		{"single-star single-level hit", []string{logs + "/*.log"}, hit, true},
		{"single-star wrong ext", []string{logs + "/*.log"}, miss, false},
		{"single-star does NOT cross /", []string{logs + "/*.log"}, deep, false},
		{"double-star recurses", []string{logs + "/**/*.log"}, deep, true},
		{"double-star recurses + flat", []string{logs + "/**/*.log"}, hit, true},
		{"mixed: literal + glob, glob wins", []string{"/never/used", logs + "/*.log"}, hit, true},
		{"mixed: literal first matches", []string{logs, "/never/*"}, deep, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			pctx := &pluginCtx{manifest: &pluginbundle.Manifest{
				Capabilities: pluginbundle.ManifestCapabilities{FSRead: &pluginbundle.CapFSReadSpec{Paths: c.patterns}},
			}}
			_, err := pctx.checkFSReadPath(c.path)
			if c.ok {
				if err != nil {
					t.Errorf("unexpected denial: %v", err)
				}
			} else {
				if err == nil {
					t.Errorf("expected denial, got allow")
				}
			}
		})
	}
}

// TestCheckFSWritePath covers the write allowlist, which had no tests
// of its own until a symlink under an allowed dir was found to be a
// write portal out of it — see resolveForCreate.
func TestCheckFSWritePath(t *testing.T) {
	allowed := t.TempDir()
	other := t.TempDir()

	// Symlink under the allowed tree pointing at a directory outside
	// it. Writing *through* it must be denied at every depth.
	dirLink := filepath.Join(allowed, "leak")
	if err := os.Symlink(other, dirLink); err != nil {
		t.Skipf("symlink unsupported on this platform: %v", err)
	}

	pctx := &pluginCtx{manifest: &pluginbundle.Manifest{
		Capabilities: pluginbundle.ManifestCapabilities{FSWrite: &pluginbundle.CapFSWriteSpec{Paths: []string{allowed}}},
	}}

	cases := []struct {
		name    string
		path    string
		wantErr string
	}{
		{"existing-dir", allowed, ""},
		{"new-file", filepath.Join(allowed, "new.txt"), ""},
		{"new-file-nested", filepath.Join(allowed, "a", "b", "c.txt"), ""},
		{"outside", filepath.Join(other, "x.txt"), "path_not_in_allowlist"},
		{"relative", "etc/passwd", "path_not_absolute"},

		// One missing component: the parent (the symlink itself)
		// resolved, so this was already denied.
		{"through-symlink-depth1", filepath.Join(dirLink, "a"), "path_not_in_allowlist"},
		// Two or more missing: the parent did not resolve either, and
		// the unresolved path — still prefixed with the allowed dir —
		// used to sail through the check.
		{"through-symlink-depth2", filepath.Join(dirLink, "a", "b"), "path_not_in_allowlist"},
		{"through-symlink-depth3", filepath.Join(dirLink, "a", "b", "c"), "path_not_in_allowlist"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := pctx.checkFSWritePath(tc.path)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if !pathHasPrefix(got, mustEval(t, allowed)) && got != mustEval(t, allowed) {
					t.Errorf("resolved %q escaped the allowlist %q", got, allowed)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected %q, got allowed with resolved=%q", tc.wantErr, got)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("got %v, want error containing %q", err, tc.wantErr)
			}
		})
	}
}

// TestCheckFSWritePathNoEscapeOnDisk is the end-to-end form: run the
// check, then do exactly what hostFSWriteRange does with the result,
// and confirm the bytes stayed inside the allowlist.
func TestCheckFSWritePathNoEscapeOnDisk(t *testing.T) {
	allowed := t.TempDir()
	other := t.TempDir()

	if err := os.Symlink(other, filepath.Join(allowed, "leak")); err != nil {
		t.Skipf("symlink unsupported on this platform: %v", err)
	}

	pctx := &pluginCtx{manifest: &pluginbundle.Manifest{
		Capabilities: pluginbundle.ManifestCapabilities{FSWrite: &pluginbundle.CapFSWriteSpec{Paths: []string{allowed}}},
	}}

	clean, err := pctx.checkFSWritePath(filepath.Join(allowed, "leak", "a", "b"))
	if err == nil {
		// Should not get here, but if the check ever regresses, show
		// the actual damage rather than just a mismatched error string.
		_ = os.MkdirAll(filepath.Dir(clean), 0o750)
		_ = os.WriteFile(clean, []byte("escaped"), 0o600)
		if _, err := os.Stat(filepath.Join(other, "a", "b")); err == nil {
			t.Fatalf("write escaped the allowlist: landed in %s", other)
		}
		t.Fatalf("check allowed a write through a symlink out of %s", allowed)
	}
	if !strings.Contains(err.Error(), "path_not_in_allowlist") {
		t.Errorf("got %v, want path_not_in_allowlist", err)
	}
}

func mustEval(t *testing.T, p string) string {
	t.Helper()
	got, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatalf("EvalSymlinks(%s): %v", p, err)
	}
	return got
}

// The /proc test seam maps only /proc and paths below it, and is a
// no-op when unset (production).
func TestProcPath(t *testing.T) {
	if got := (&pluginCtx{}).procPath("/proc/1/cwd"); got != "/proc/1/cwd" {
		t.Errorf("unset seam mapped /proc/1/cwd to %q", got)
	}
	p := &pluginCtx{procRoot: "/fake/proc"}
	for in, want := range map[string]string{
		"/proc":       "/fake/proc",
		"/proc/1/cwd": "/fake/proc/1/cwd",
		"/proc/self":  "/fake/proc/self",
		"/procfs/x":   "/procfs/x",
		"/etc/passwd": "/etc/passwd",
		"/srv/proc/1": "/srv/proc/1",
	} {
		if got := p.procPath(in); got != want {
			t.Errorf("procPath(%q) = %q; want %q", in, got, want)
		}
	}
}

// TestCheckFSReadPath_HistoryCollectorScope pins what the command
// history collector's manifest (#512) lets it read in a home outside
// /home and /root: its history files, nothing else, and not through a
// symlink out of the scope.
func TestCheckFSReadPath_HistoryCollectorScope(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "examples", "plugins", "system",
		"sys-command-history-linux", "plugin.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := pluginbundle.ParseManifest(raw)
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(t.TempDir(), "var", "lib", "postgresql")
	if err := os.MkdirAll(filepath.Join(home, ".local", "share", "fish"), 0o755); err != nil {
		t.Fatal(err)
	}
	if resolved, err := filepath.EvalSymlinks(home); err == nil {
		home = resolved
	}
	files := map[string]bool{
		".bash_history":                  true,
		".psql_history":                  true,
		".local/share/fish/fish_history": true,
		".bashrc":                        false,
		".pgpass":                        false,
		"notes.bash_history.bak":         false,
	}
	for rel := range files {
		if err := os.WriteFile(filepath.Join(home, rel), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	secret := filepath.Join(filepath.Dir(home), "secret")
	if err := os.WriteFile(secret, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(home, ".zsh_history")
	if err := os.Symlink(secret, link); err != nil {
		t.Fatal(err)
	}
	pctx := &pluginCtx{manifest: m}
	for rel, ok := range files {
		_, err := pctx.checkFSReadPath(filepath.Join(home, rel))
		if ok && err != nil {
			t.Errorf("%s denied: %v", rel, err)
		}
		if !ok && err == nil {
			t.Errorf("%s allowed", rel)
		}
	}
	if _, err := pctx.checkFSReadPath(link); err == nil {
		t.Error("a history name symlinked out of the scope was allowed")
	}
	if _, err := pctx.checkFSReadPath(home); err == nil {
		t.Error("the home directory itself (listing) was allowed")
	}
	if _, err := pctx.checkFSReadPath("/etc/shadow"); err == nil {
		t.Error("/etc/shadow allowed; the scope should be /etc/passwd only")
	}
}

// TestCheckFSReadPath_ContainersScope pins what the containers collector's
// manifest (#446) lets it read: whether Docker runs, and where crictl leads.
func TestCheckFSReadPath_ContainersScope(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "examples", "plugins", "system",
		"sys-containers-linux", "plugin.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := pluginbundle.ParseManifest(raw)
	if err != nil {
		t.Fatal(err)
	}
	pctx := &pluginCtx{manifest: m}
	for want, paths := range map[bool][]string{
		true: {
			"/run/docker.pid", "/var/snap/docker/2963/run/docker.pid", "/proc/1/comm",
			"/etc/crictl.yaml", "/run/cri-dockerd.sock",
		},
		false: {
			"/", "/run", "/run/docker", "/run/docker.sock", "/proc", "/proc/1", "/proc/1/environ", "/proc/1/cmdline",
			"/proc/1/task/1/comm", "/var/snap/docker", "/var/snap/docker/2963/config/daemon.json",
			"/var/snap/docker/2963/x/run/docker.pid", "/var/snap/lxd/1/run/docker.pid",
			"/etc", "/etc/crictl.yaml.bak", "/etc/docker/daemon.json", "/root/.docker/config.json",
		},
	} {
		for _, path := range paths {
			if got := pctx.fsReadAllowed(path); got != want {
				t.Errorf("fsReadAllowed(%q) = %v; want %v", path, got, want)
			}
		}
	}
}

// TestCheckFSReadPath_AutostartScope pins what the autostart collector's
// manifest (#443) lets it read: the files that start something and those
// of sudo, but nothing else in a home, and no command.
func TestCheckFSReadPath_AutostartScope(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "examples", "plugins", "system",
		"sys-autostart-linux", "plugin.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := pluginbundle.ParseManifest(raw)
	if err != nil {
		t.Fatal(err)
	}
	if m.Capabilities.Exec != nil {
		t.Errorf("exec = %+v; want none", m.Capabilities.Exec)
	}
	pctx := &pluginCtx{manifest: m}
	for want, paths := range map[bool][]string{
		true: {
			"/etc/passwd", "/home", "/home/alice", "/root",
			"/etc/crontab", "/etc/anacrontab", "/etc/cron.d", "/etc/cron.d/x", "/etc/cron.daily/x",
			"/var/spool/cron/crontabs/alice", "/var/spool/cron/atjobs/a0000101c8f3a0", "/var/spool/at/x",
			"/etc/systemd/system/x.service.d/y.conf", "/etc/systemd/user/x.service",
			"/run/systemd/generator.late/x.service", "/usr/lib/systemd/system/x.service",
			"/usr/lib/systemd/user", "/usr/local/lib/systemd/system/x.service",
			"/home/alice/.config/systemd/user", "/home/alice/.config/systemd/user/a.wants/x.service",
			"/srv/git/.local/share/systemd/user/x.service",
			"/etc/rc.local", "/etc/rc.d/init.d/x", "/etc/rc2.d", "/etc/rc2.d/S01x", "/etc/rcS.d/S01x",
			"/etc/init.d/x", "/etc/runlevels/default/x",
			"/etc/profile.d/x.sh", "/etc/zsh/zshrc", "/root/.bashrc", "/srv/git/.profile",
			"/home/alice/.ssh/rc", "/etc/ssh/sshrc", "/etc/xdg/autostart/x.desktop",
			"/home/alice/.config/autostart", "/home/alice/.config/autostart/x.desktop",
			"/etc/sudoers", "/etc/sudoers.d/x",
		},
		false: {
			"/", "/etc", "/etc/shadow", "/etc/gshadow", "/etc/passwd-", "/etc/sudo_logsrvd.conf",
			"/etc/systemd", "/etc/systemd/network/wg0.netdev", "/run/systemd", "/run/systemd/netif/x",
			"/run/systemd/transient/x.service", "/etc/ssh", "/etc/ssh/ssh_host_rsa_key",
			"/etc/environment", "/etc/rc.conf", "/var/spool", "/var/spool/mail/alice",
			"/home/alice/.bash_history", "/home/alice/.ssh", "/home/alice/.ssh/id_rsa",
			"/home/alice/.ssh/authorized_keys", "/home/alice/.config", "/home/alice/.config/gh/hosts.yml",
			"/home/alice/.local/share/keyrings/x", "/home/alice/.netrc", "/home/alice/notes/x",
			"/root/.pgpass", "/root/.aws/credentials", "/home/alice/x.bashrc",
		},
	} {
		for _, path := range paths {
			if got := pctx.fsReadAllowed(path); got != want {
				t.Errorf("fsReadAllowed(%q) = %v; want %v", path, got, want)
			}
		}
	}
	// A startup file that links somewhere else is judged by its target.
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, ".pgpass"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, ".pgpass"), filepath.Join(home, ".bashrc")); err != nil {
		t.Fatal(err)
	}
	if _, err := pctx.checkFSReadPath(filepath.Join(home, ".bashrc")); err == nil {
		t.Error("a .bashrc that links to .pgpass is allowed")
	}
}

// TestCheckFSReadPath_SSHAuditScope pins what the SSH audit collector's
// manifest (#444) lets it read: /etc/passwd, /etc/ssh, .ssh directories
// and the home directories themselves, but nothing else in them.
func TestCheckFSReadPath_SSHAuditScope(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "examples", "plugins", "system",
		"sys-ssh-audit-linux", "plugin.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := pluginbundle.ParseManifest(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got := m.Capabilities.Exec.Commands; len(got) != 1 || got[0] != "/usr/sbin/sshd" {
		t.Errorf("exec commands = %q; want only /usr/sbin/sshd", got)
	}
	pctx := &pluginCtx{manifest: m}

	// Matched as resolved paths, so the result does not depend on what
	// this machine has.
	for path, want := range map[string]bool{
		"/etc/passwd":                        true,
		"/etc/ssh":                           true,
		"/etc/ssh/sshd_config.d/50-x.conf":   true,
		"/etc/ssh/ssh_host_rsa_key.pub":      true,
		"/home":                              true,
		"/home/alice":                        true,
		"/root":                              true,
		"/root/.ssh":                         true,
		"/root/.ssh/authorized_keys":         true,
		"/home/alice/.ssh/config":            true,
		"/home/corp/bob/.ssh/id_rsa":         true,
		"/var/lib/postgresql/.ssh":           true,
		"/var/lib/postgresql/.ssh/id_rsa":    true,
		"/.ssh/authorized_keys":              true,
		"/etc/shadow":                        false,
		"/etc/passwd-":                       false,
		"/etc":                               false,
		"/etc/ssh2/x":                        false,
		"/":                                  false,
		"/homes/alice":                       false,
		"/home/alice/.bashrc":                false,
		"/home/alice/.pgpass":                false,
		"/home/alice/notes/x":                false,
		"/root/.bash_history":                false,
		"/root/x.ssh/id_rsa":                 false,
		"/var/lib/postgresql":                false,
		"/var/lib/postgresql/.bashrc":        false,
		"/var/lib/postgresql/.pgpass":        false,
		"/var/lib/postgresql/.sshx/a":        false,
		"/etc/crypto-policies/config":        false,
		"/etc/ssl/private/ssl-cert-snake.ke": false,
	} {
		if got := pctx.fsReadAllowed(path); got != want {
			t.Errorf("fsReadAllowed(%q) = %v; want %v", path, got, want)
		}
	}

	// Through real files: symlinks are judged by where they lead.
	home := filepath.Join(t.TempDir(), "srv", "git")
	if err := os.MkdirAll(filepath.Join(home, ".ssh"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{".ssh/authorized_keys", ".pgpass", ".bashrc"} {
		if err := os.WriteFile(filepath.Join(home, rel), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(home, ".ssh", "id_rsa")
	if err := os.Symlink(filepath.Join(home, ".pgpass"), link); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]bool{
		filepath.Join(home, ".ssh", "authorized_keys"): true,
		filepath.Join(home, ".bashrc"):                 false,
		filepath.Join(home, ".pgpass"):                 false,
		filepath.Join(home, ".ssh", "..", ".pgpass"):   false,
		link: false,
		home: false,
	} {
		if _, err := pctx.checkFSReadPath(path); (err == nil) != want {
			t.Errorf("checkFSReadPath(%q) error = %v; want allowed=%v", path, err, want)
		}
	}
}

// TestCheckFSReadPath_LoginsScope pins what the login collector's
// manifest (#445) lets it read: four logs with their rotated files,
// /run/utmp, /etc/passwd and /etc/localtime, but not /var/log itself or
// anything else in it.
func TestCheckFSReadPath_LoginsScope(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "examples", "plugins", "system",
		"sys-logins-linux", "plugin.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := pluginbundle.ParseManifest(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range m.Capabilities.Exec.Commands {
		if filepath.Base(c) != "journalctl" || hasGlobMeta(c) {
			t.Errorf("exec command %q; want only journalctl", c)
		}
	}
	pctx := &pluginCtx{manifest: m}
	for path, want := range map[string]bool{
		"/etc/passwd":                true,
		"/run/utmp":                  true,
		"/var/log/wtmp":              true,
		"/var/log/wtmp.1":            true,
		"/var/log/btmp":              true,
		"/var/log/btmp-20261201.gz":  true,
		"/var/log/auth.log":          true,
		"/var/log/auth.log.2.gz":     true,
		"/var/log/secure":            true,
		"/var/log/secure-20261201":   true,
		"/":                          false,
		"/etc":                       false,
		"/etc/shadow":                false,
		"/etc/passwd-":               false,
		"/run":                       false,
		"/run/utmp.1":                false,
		"/var/log":                   false,
		"/var/log/syslog":            false,
		"/var/log/messages":          false,
		"/var/log/auth":              false,
		"/var/log/auth.logs":         false,
		"/var/log/securely":          false,
		"/var/log/lastlog":           false,
		"/var/log/wtmp.d/x":          false,
		"/var/log/secure-old/x":      false,
		"/var/log/mysql":             false,
		"/var/log/mysql/error.log":   false,
		"/var/log/audit/audit.log":   false,
		"/var/log/journal/x/system":  false,
		"/var/log/postgresql/btmp.1": false,
		"/home/alice/.bash_history":  false,
		"/root/.ssh/authorized_keys": false,
	} {
		if got := pctx.fsReadAllowed(path); got != want {
			t.Errorf("fsReadAllowed(%q) = %v; want %v", path, got, want)
		}
	}
	// A name in the scope that leads out of it is refused. Only resolved
	// paths count, so this is what such a link becomes.
	if _, err := pctx.checkFSReadPath("/var/log/../../etc/shadow"); err == nil {
		t.Error("/var/log/../../etc/shadow allowed")
	}
	// The zone file behind the link can be read, through the link.
	if _, err := os.Stat("/etc/localtime"); err == nil {
		if _, err := pctx.checkFSReadPath("/etc/localtime"); err != nil {
			t.Errorf("/etc/localtime: %v", err)
		}
	}
}
