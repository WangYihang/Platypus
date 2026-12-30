//go:build linux

package plugin_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/hostfacts/networksecurity"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/storage"
)

// TestSysNetSecurityLinux_Scope: fs.read is all the collector has, no
// directory with everything below it, and no key.
func TestSysNetSecurityLinux_Scope(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "plugins", "system", "sys-net-security-linux", "plugin.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := pluginbundle.ParseManifest(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got := m.DeclaredCapabilities(); !slices.Equal(got, []pluginbundle.CapabilityID{"log", "fs.read"}) {
		t.Errorf("capabilities = %v; want fs.read, and log, which all have", got)
	}
	for _, p := range m.Capabilities.FSRead.Paths {
		if strings.HasSuffix(p, "/**") || strings.HasSuffix(p, "/") || strings.Contains(p, "key") || strings.Contains(p, "private") {
			t.Errorf("%s: more than a certificate", p)
		}
	}
}

// expiredCertificate writes one with its key where servers have them.
func expiredCertificate(t *testing.T) (path, key string) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cert := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "platypus.test"}, DNSNames: []string{"platypus.test"},
		NotBefore: time.Now().Add(-48 * time.Hour), NotAfter: time.Now().Add(-24 * time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, pub, priv)
	if err != nil {
		t.Fatal(err)
	}
	pkcs8, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	if os.Mkdir("/etc/ssl", 0o755) == nil { // a host without OpenSSL
		t.Cleanup(func() { _ = os.Remove("/etc/ssl") })
	}
	f, err := os.CreateTemp("/etc/ssl", "platypus-test-*.pem")
	if err != nil {
		t.Skipf("cannot write a certificate to /etc/ssl: %v", err)
	}
	t.Cleanup(func() { _ = os.Remove(f.Name()) })
	for _, b := range []*pem.Block{{Type: "PRIVATE KEY", Bytes: pkcs8}, {Type: "CERTIFICATE", Bytes: der}} {
		if err := pem.Encode(f, b); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return f.Name(), base64.StdEncoding.EncodeToString(pkcs8)
}

// TestSysNetSecurityLinux_CollectedByServer runs the server's collection
// against the two real plugins: this machine, plus two sockets and a
// certificate of its own.
func TestSysNetSecurityLinux_CollectedByServer(t *testing.T) {
	reg, paths, sk, pk := newInventoryRegistry(t)
	addSourceInventoryPlugin(t, reg, paths, sk, pk, "sys-net-security-linux", inventory.NetworkSecurityPluginID, "sys_net_security_linux.wasm", []pluginbundle.CapabilityID{"fs.read"})
	addSourceInventoryPlugin(t, reg, paths, sk, pk, "sys-firewall-linux", "com.platypus.sys-firewall-linux", "sys_firewall_linux.wasm", []pluginbundle.CapabilityID{"exec"})
	path, key := expiredCertificate(t)
	tcp, err := net.Listen("tcp4", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tcp.Close() }()
	udp, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = udp.Close() }()

	ctx := context.Background()
	db, host := serverWithHost(t, "agent-network")
	kind := storage.InventoryKindNetworkSecurity
	started := time.Now()
	audit, warnings, err := inventory.RefreshAudit(ctx, serveRegistry(t, reg, "agent-network"), db, host, kind, storage.InventoryTriggerManual)
	if err != nil {
		t.Fatal(err)
	}
	took := time.Since(started)
	if audit.Incomplete {
		t.Errorf("incomplete: %v", audit.IncompleteReasons)
	}
	got := map[string]*networksecurity.Item{}
	items, _, _, err := db.HostAudits(kind).List(ctx, storage.AuditItemFilter{HostID: host.ID}, storage.PageOpts{Limit: 200})
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		raw := it.Item.(json.RawMessage)
		if strings.Contains(string(raw), key[:40]) {
			t.Errorf("a private key: %s", raw)
		}
		v := &networksecurity.Item{}
		if err := json.Unmarshal(raw, v); err != nil {
			t.Fatal(err)
		}
		name := it.Name
		if v.Listener != nil { // without the user and the unit, which depend on where this runs
			name = fmt.Sprintf("%s %s:%d", v.Listener.Proto, v.Listener.Address, v.Listener.Port)
		}
		got[name] = v
		if v.Firewall != nil {
			t.Logf("firewall: %+v", *v.Firewall)
		}
	}
	comm, err := os.ReadFile("/proc/self/comm")
	if err != nil {
		t.Fatal(err)
	}
	self := strings.TrimSpace(string(comm))
	for name, scope := range map[string]string{"tcp " + tcp.Addr().String(): "all", "udp " + udp.LocalAddr().String(): "loopback"} {
		it := got[name]
		if it == nil || it.Listener.Scope != scope || len(it.Listener.Programs) != 1 || it.Listener.Programs[0].Name != self || it.Listener.Programs[0].User == "" {
			t.Errorf("%s: %+v", name, it)
			continue
		}
		t.Logf("%s: %+v", name, it.Listener.Programs[0])
	}
	cert := got[path+" CN=platypus.test platypus.test"]
	if cert == nil || cert.Certificate.Key != "Ed25519" || !cert.Certificate.SelfSigned || len(cert.Flags) != 1 || cert.Flags[0].Flag != "certificate_expired" {
		t.Errorf("certificate = %+v", cert)
	}
	if audit.Types["firewall"] != 2 {
		t.Errorf("types = %v; want the firewall of two families", audit.Types)
	}
	findings, err := db.HostAudits(kind).Findings(ctx, host.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range findings {
		t.Logf("%s %s: %s", f.CheckID, f.Severity, f.Evidence)
	}
	t.Logf("%d items %v in %s, counts %v, %d warnings %q", audit.ItemsTotal, audit.Types, took.Round(time.Millisecond), audit.Counts, len(audit.Warnings), warnings)
}
