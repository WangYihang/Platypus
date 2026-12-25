//go:build linux

package plugin_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/storage"
)

// TestSysSSHAuditLinux_CollectedByServer runs the server's collection
// against the real plugin: this machine's accounts, plus a home with a
// key anyone may change.
func TestSysSSHAuditLinux_CollectedByServer(t *testing.T) {
	reg := installSSHAudit(t)
	home := sshAuditHome(t)
	account := filepath.Base(home)
	pub, private := sshAuditKey(t, "")
	line := `command="run hunter2",from="10.0.0.0/8" ` + strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pub))) + " me@laptop\n"
	for name, data := range map[string]string{"authorized_keys": line, "id_ed25519": string(private)} {
		path := filepath.Join(home, ".ssh", name)
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, 0o666); err != nil { // whatever the umask
			t.Fatal(err)
		}
	}

	ctx := context.Background()
	db, host := serverWithHost(t, "agent-ssh")

	audit, err := inventory.CollectSSHAudit(ctx, serveRegistry(t, reg, "agent-ssh"), db, host)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range audit.Accounts {
		if a.User == account && (a.AuthorizedKeys != 1 || len(a.PrivateKeys) != 1 || a.SSHDir.Mode != 0o700) {
			t.Errorf("account = %+v", a)
		}
	}
	keys, _, err := db.SSHAudits().Keys(ctx, storage.AllHosts(), storage.SSHKeyFilter{ProjectID: "p1", Fingerprint: ssh.FingerprintSHA256(pub)}, storage.PageOpts{})
	if err != nil || len(keys) != 1 {
		t.Fatalf("keys = %v, %v", keys, err)
	}
	if k := keys[0]; k.User != account || k.Line != 1 || k.Comment != "me@laptop" || len(k.Options) != 2 || *k.Options[0].Value != "run hunter2" {
		t.Errorf("key = %+v", k)
	}
	findings, audited, err := db.SSHAudits().Findings(ctx, storage.AllHosts(), host.ID)
	if err != nil || !audited {
		t.Fatalf("audited = %v, %v", audited, err)
	}
	for _, check := range []string{"ssh_audit.authorized_keys_permissions", "ssh_audit.private_key_permissions", "ssh_audit.unencrypted_private_key"} {
		if !slices.ContainsFunc(findings, func(f *storage.AuditFinding) bool {
			return f.CheckID == check && strings.Contains(f.Evidence, account+":"+home+"/.ssh/")
		}) {
			t.Errorf("no %s finding for %s", check, account)
		}
	}
	for _, f := range findings {
		if strings.Contains(f.Evidence, "hunter2") {
			t.Errorf("%s: a command in the evidence: %s", f.CheckID, f.Evidence)
		}
	}
	t.Logf("%d accounts, incomplete=%v %v, %d findings", len(audit.Accounts), audit.Incomplete, audit.IncompleteReasons, len(findings))
}
