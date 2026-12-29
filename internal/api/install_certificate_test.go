package api

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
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

// serveCert serves a self-signed certificate for ip on 127.0.0.1.
func serveCert(t *testing.T, ip string, until time.Time) (*httptest.Server, *x509.CertPool) {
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
	return srv, roots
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
		srv, roots := serveCert(t, c.ip, c.until)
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

// A request that is given up must not leave its failure to the others.
func TestCertificateCheck_CancelledRequest(t *testing.T) {
	srv, roots := serveCert(t, "127.0.0.1", time.Now().Add(24*time.Hour))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got := (&certificateCheck{roots: roots, known: anyAddress}).of(ctx, srv.Listener.Addr().String()); got != certTrusted {
		t.Errorf("got %s, want %s", got, certTrusted)
	}
}

// The default command is the strict one: it never skips the check, and it
// carries the server's own CA when it has one. The status of the certificate
// is reported all the same, for the page to show. The server connects to its
// own addresses only: another port of one of its names is not looked at.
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
	srv, roots := serveCert(t, "127.0.0.1", valid)
	other, otherRoots := serveCert(t, "127.0.0.1", valid)
	addr, otherPort := srv.Listener.Addr().String(), other.Listener.Addr().String()
	reg := settings.New(db, nil)
	if err := reg.Set(t.Context(), settings.KeyServerAddresses, `["`+addr+`"]`, admin.ID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { core.SetInstallTrust(core.InstallTrust{}) })
	for _, c := range []struct {
		addr  string
		roots *x509.CertPool
		ownCA string
		want  string
	}{
		{addr, roots, "ca", certTrusted},
		{addr, x509.NewCertPool(), "", certUntrusted},
		{otherPort, otherRoots, "ca", certUnknown},
		{otherPort, otherRoots, "", certUnknown},
	} {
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
		wantCA := c.ownCA != ""
		if got.Certificate != c.want || got.SkipTLSVerify ||
			strings.Contains(got.InstallCommand, " -k ") ||
			strings.Contains(got.InstallCommand, `--cacert "$c"`) != wantCA {
			t.Errorf("%s: certificate %s, skip %v, %s; want status %s, skip false, carries-CA %v",
				w.Result().Status, got.Certificate, got.SkipTLSVerify, got.InstallCommand, c.want, wantCA)
		}
	}
}
