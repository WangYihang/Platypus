//go:build linux

package plugin_test

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// serveRegistry answers the server's plugin calls to agentID from reg,
// over a real link session.
func serveRegistry(t *testing.T, reg *plugin.Registry, agentID string) *core.AgentLinkService {
	t.Helper()
	serverConn, agentConn := net.Pipe()
	agents := make(chan *link.Session, 1)
	go func() {
		s, err := link.NewServerSession(agentConn)
		if err != nil {
			t.Errorf("agent session: %v", err)
		}
		agents <- s
	}()
	server, err := link.NewClientSession(serverConn)
	if err != nil {
		t.Fatal(err)
	}
	agent := <-agents
	if agent == nil {
		t.FailNow()
	}
	t.Cleanup(func() {
		_ = server.Close()
		_ = agent.Close()
	})
	go func() {
		for {
			_, stream, err := agent.Accept()
			if err != nil {
				return
			}
			var req v2pb.RpcRequest
			if link.ReadFrame(stream, &req) == nil {
				_ = link.WriteFrame(stream, &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_PluginCall{
					PluginCall: reg.Invoke(context.Background(), req.GetPluginCall()),
				}})
			}
			_ = stream.Close()
		}
	}()
	links := core.NewAgentLinkService()
	links.Register(agentID, server)
	return links
}

// serverWithHost is a server's database with one host, whose agent is
// agentID.
func serverWithHost(t *testing.T, agentID string) (*storage.DB, *storage.Host) {
	t.Helper()
	ctx := context.Background()
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	now := time.Now().UTC()
	if err := db.Users().Create(ctx, &user.User{ID: "u1", Username: "u1", PasswordHash: "x", Role: user.RoleAdmin, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := db.Projects().Create(ctx, &storage.Project{ID: "p1", Name: "p1", Slug: "p1", CreatedAt: now, CreatedBy: "u1"}); err != nil {
		t.Fatal(err)
	}
	host, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{
		ProjectID: "p1", MachineID: "m1", Fingerprint: "f1", Hostname: "alpha", OS: "linux", SeenAt: now, AgentID: agentID,
	})
	if err != nil {
		t.Fatal(err)
	}
	return db, host
}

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
	keys, _, err := db.SSHAudits().Keys(ctx, storage.SSHKeyFilter{ProjectID: "p1", Fingerprint: ssh.FingerprintSHA256(pub)}, storage.PageOpts{})
	if err != nil || len(keys) != 1 {
		t.Fatalf("keys = %v, %v", keys, err)
	}
	if k := keys[0]; k.User != account || k.Line != 1 || k.Comment != "me@laptop" || len(k.Options) != 2 || *k.Options[0].Value != "run hunter2" {
		t.Errorf("key = %+v", k)
	}
	findings, audited, err := db.SSHAudits().Findings(ctx, host.ID)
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
