package api

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/enrollment"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// serveCert serves a self-signed certificate for ip on 127.0.0.1. It returns a
// root pool that trusts it and the certificate as PEM (its own CA).
func serveCert(t *testing.T, ip string, until time.Time) (*httptest.Server, *x509.CertPool, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leaf := &x509.Certificate{
		SerialNumber: big.NewInt(1), NotBefore: until.Add(-48 * time.Hour), NotAfter: until,
		IPAddresses: []net.IP{net.ParseIP(ip)}, IsCA: true, BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, leaf, leaf, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(http.NotFoundHandler())
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	caPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	return srv, roots, caPEM
}

func TestCertificateCheck(t *testing.T) {
	valid := time.Now().Add(24 * time.Hour)
	for want, c := range map[string]struct {
		ip     string
		until  time.Time
		rooted bool
	}{
		certTrusted:   {"127.0.0.1", valid, true},
		certUntrusted: {"127.0.0.1", valid, false},
		certWrongName: {"192.0.2.1", valid, true},
		certExpired:   {"127.0.0.1", valid.Add(-25 * time.Hour), true},
	} {
		srv, roots, _ := serveCert(t, c.ip, c.until)
		addr := srv.Listener.Addr().String()
		if !c.rooted {
			roots = x509.NewCertPool()
		}
		check := &certificateCheck{roots: roots, known: anyAddress}
		if got := check.of(t.Context(), addr); got != want {
			t.Errorf("got %s, want %s", got, want)
		}
		srv.Close()
		if got := check.of(t.Context(), addr); got != want {
			t.Errorf("remembered %s, want %s", got, want)
		}
		check.at = time.Now().Add(-2 * certCheckKeep)
		if got := check.of(t.Context(), addr); got != certUnknown {
			t.Errorf("later, not reachable: %s, want %s", got, certUnknown)
		}
	}
}

func anyAddress(context.Context, string) bool { return true }

// A2: the command that goes through another host carries the server's own CA
// whenever the server has one, even when the direct command carries nothing
// because the address is a public proxy the system already trusts. The gateway
// reaches the server over its own link and ignores the command's address, so
// the certificate that arrives there is the server's own. This goes through the
// handler, the seam the earlier unit tests (which called installThrough with a
// CA directly) did not cover: before the fix the handler passed the direct
// command's address-conditional CA — empty for a trusted address — so the
// through-command carried nothing and the only try failed on the server's own
// certificate.
func TestInstallIssue_ThroughCarriesServerCA(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	proj := seedProjectForAPITest(t, db, "prod", admin)
	valid := time.Now().Add(24 * time.Hour)

	// The address in the command is a public-certificate proxy the system
	// trusts (status "trusted"); the server's own CA is a different one.
	proxy, proxyRoots, _ := serveCert(t, "127.0.0.1", valid)
	_, _, ownPEM := serveCert(t, "127.0.0.1", valid)
	proxyAddr := proxy.Listener.Addr().String()

	reg := settings.New(db, nil)
	if err := reg.Set(ctx, settings.KeyServerAddresses, `["`+proxyAddr+`"]`, admin.ID); err != nil {
		t.Fatal(err)
	}
	// Relay on, both globally and for the project, with one approved host that
	// carries others — so the issue gets a through-command.
	if err := reg.Set(ctx, settings.KeyRelayEnabled, "true", admin.ID); err != nil {
		t.Fatal(err)
	}
	if err := db.Relay().SetEnabled(ctx, proj.ID, true); err != nil {
		t.Fatal(err)
	}
	seedHost(t, db, proj.ID, "gw", storage.HostApprovalApproved)
	if err := db.Relay().SetReported(ctx, "gw", storage.RelayReport{Addrs: []string{"10.0.0.9:7420"}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	core.SetInstallTrust(core.InstallTrust{TLSCAPEM: ownPEM})
	t.Cleanup(func() { core.SetInstallTrust(core.InstallTrust{}) })

	h := NewInstallTokensHandler(db, enrollment.New(db), nil).WithSettings(reg).
		WithOwnHosts(func(host string) bool { return host == "127.0.0.1" }).WithCertificateCheck(reg.HasAddress)
	h.cert.roots = proxyRoots // the proxy's certificate is trusted here
	r := gin.New()
	r.Use(func(c *gin.Context) { SetPrincipal(c, &Principal{UserID: admin.ID, Role: user.RoleAdmin}) })
	r.POST("/projects/:pid/issue", h.Issue)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/projects/"+proj.ID+"/issue", strings.NewReader(`{"server_endpoint":"`+proxyAddr+`"}`)))
	var got issueInstallResponse
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("%d: %s", w.Code, w.Body.String())
	}
	// The address is trusted and public, so the direct command carries no CA.
	if got.Certificate != certTrusted {
		t.Fatalf("address status %s, want %s (body: %s)", got.Certificate, certTrusted, w.Body.String())
	}
	if strings.Contains(got.InstallCommand, "--cacert") {
		t.Errorf("direct command carries a CA for a trusted address: %s", got.InstallCommand)
	}
	// The through-command carries the server's own CA all the same.
	if len(got.ThroughHosts) == 0 {
		t.Fatalf("no through-command was issued (body: %s)", w.Body.String())
	}
	for _, g := range got.ThroughHosts {
		if !strings.Contains(g.Command, `--cacert "$c"`) {
			t.Errorf("through-command carries no CA though the server has one: %s", g.Command)
		}
	}
}

// freeLocalAddr binds a loopback port and releases it, so the address is a
// well-formed one of the server's that nothing answers on.
func freeLocalAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	return addr
}

// A request that is given up must not leave its failure to the others.
func TestCertificateCheck_CancelledRequest(t *testing.T) {
	srv, roots, _ := serveCert(t, "127.0.0.1", time.Now().Add(24*time.Hour))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got := (&certificateCheck{roots: roots, known: anyAddress}).of(ctx, srv.Listener.Addr().String()); got != certTrusted {
		t.Errorf("got %s, want %s", got, certTrusted)
	}
}

// The default command is the strict one: it never skips the check. It carries
// the server's own CA only when the certificate at the address is the server's
// own — then the status is certCarriedCA. Behind a public-certificate proxy the
// server's CA does not travel, and the status is what a new host makes of the
// proxy. The server connects to its own addresses only.
func TestInstallIssue_FollowsCertificate(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	proj := seedProjectForAPITest(t, db, "prod", admin)
	valid := time.Now().Add(24 * time.Hour)

	own, ownRoots, ownPEM := serveCert(t, "127.0.0.1", valid)
	proxy, proxyRoots, _ := serveCert(t, "127.0.0.1", valid) // a different CA, as a public proxy has
	ownAddr, proxyAddr := own.Listener.Addr().String(), proxy.Listener.Addr().String()

	// deadAddr is an address of the server's that nothing answers on, so the
	// server cannot reach it to look at the certificate (as behind NAT or a
	// firewall): a bound-and-released port refuses the connection at once.
	deadAddr := freeLocalAddr(t)

	reg := settings.New(db, nil)
	if err := reg.Set(t.Context(), settings.KeyServerAddresses, `["`+ownAddr+`","`+proxyAddr+`","`+deadAddr+`"]`, admin.ID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { core.SetInstallTrust(core.InstallTrust{}) })

	for name, c := range map[string]struct {
		addr      string
		roots     *x509.CertPool
		ownCA     string
		wantCert  string
		wantCarry bool
	}{
		// cert own × front none: the server's own certificate at the address.
		// Carry the server's CA, and say so.
		"own CA, own certificate": {ownAddr, ownRoots, ownPEM, certCarriedCA, true},
		// cert own × front proxy-public: a public-certificate proxy the system
		// trusts. The address does not present the own certificate, so carry
		// nothing and do not claim to; the system roots check it.
		"own CA, public proxy": {proxyAddr, proxyRoots, ownPEM, certTrusted, false},
		// cert own × front proxy-private: a proxy with a private certificate the
		// system does not trust. A certificate was seen but it is not the
		// server's own, so carry nothing — the person turns the switch on or
		// fixes the certificate.
		"own CA, private proxy": {proxyAddr, x509.NewCertPool(), ownPEM, certUntrusted, false},
		// cert own × front unreachable: the server cannot reach the address to
		// look. No certificate was seen, so carry the CA so a new host (which
		// can reach the address) still trusts the server; the status stays
		// unknown. This is the case the old code left carrying nothing.
		"own CA, unreachable": {deadAddr, ownRoots, ownPEM, certUnknown, true},
		// cert public × front none: a public certificate, not trusted by this
		// host here. Carry nothing; the status is what the system roots make of
		// it.
		"public cert, own certificate": {ownAddr, x509.NewCertPool(), "", certUntrusted, false},
		// cert public × front proxy-public: trusted by the system, no own CA to
		// carry.
		"public cert, public proxy": {proxyAddr, proxyRoots, "", certTrusted, false},
		// cert public × front unreachable: unknown, and no own CA to carry.
		"public cert, unreachable": {deadAddr, ownRoots, "", certUnknown, false},
		// A valid address, but not one the server knows as its own: nothing is
		// carried whatever the server has.
		"unknown address": {"127.0.0.1:1", ownRoots, ownPEM, certUnknown, false},
	} {
		t.Run(name, func(t *testing.T) {
			core.SetInstallTrust(core.InstallTrust{TLSCAPEM: c.ownCA})
			h := NewInstallTokensHandler(db, enrollment.New(db), nil).WithSettings(reg).
				WithOwnHosts(func(host string) bool { return host == "127.0.0.1" }).WithCertificateCheck(reg.HasAddress)
			h.cert.roots = c.roots
			r := gin.New()
			r.Use(func(c *gin.Context) { SetPrincipal(c, &Principal{UserID: admin.ID, Role: user.RoleAdmin}) })
			r.POST("/projects/:pid/issue", h.Issue)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/projects/"+proj.ID+"/issue", strings.NewReader(`{"server_endpoint":"`+c.addr+`"}`)))
			var got issueInstallResponse
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			// The direct command and the strict bundle carry the CA together,
			// and the response's flag agrees — so every command kind the page
			// offers checks the server the same way.
			direct := strings.Contains(got.InstallCommand, `--cacert "$c"`)
			bundle := strings.Contains(got.BundleCommandsStrict["curl"], `--cacert "$c"`)
			if got.Certificate != c.wantCert || got.SkipTLSVerify ||
				strings.Contains(got.InstallCommand, " -k ") ||
				direct != c.wantCarry || bundle != c.wantCarry || got.CarriesServerCA != c.wantCarry {
				t.Errorf("status %s (want %s), skip %v, carries direct=%v bundle=%v flag=%v (want %v)\n  %s",
					got.Certificate, c.wantCert, got.SkipTLSVerify, direct, bundle, got.CarriesServerCA, c.wantCarry, got.InstallCommand)
			}
		})
	}
}
