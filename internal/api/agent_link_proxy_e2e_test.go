package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/agent"
	"github.com/WangYihang/Platypus/internal/authn"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/enrollment"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/pki"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// tapConn records every byte that crosses a connection, both ways.
type tapConn struct {
	net.Conn
	tap *byteTap
}

func (c *tapConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.tap.write(p[:n])
	return n, err
}

func (c *tapConn) Write(p []byte) (int, error) {
	c.tap.write(p)
	return c.Conn.Write(p)
}

type byteTap struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (t *byteTap) write(p []byte) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf.Write(p)
}

func (t *byteTap) bytes() []byte {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]byte(nil), t.buf.Bytes()...)
}

// e2eServer is a plain-HTTP Platypus server (enrollment + agent link,
// as with --listen-plain) behind a TLS-terminating reverse proxy that
// has its own certificate, unrelated to any project CA.
type e2eServer struct {
	db        *storage.DB
	svc       *core.AgentLinkService
	serverKey link.StaticKey
	pat       string
	proxy     *httptest.Server
	proxyCA   []byte
	tap       *byteTap
}

func startProxiedServer(t *testing.T) *e2eServer {
	t.Helper()
	gin.SetMode(gin.TestMode)
	kek := make([]byte, 32)
	_, _ = rand.Read(kek)
	t.Setenv(pki.KEKEnvVar, hex.EncodeToString(kek))

	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	admin := &user.User{ID: "user-admin", Username: "admin", PasswordHash: "x", Role: user.RoleAdmin, CreatedAt: time.Now().UTC()}
	if err := db.Users().Create(ctx, admin); err != nil {
		t.Fatalf("Users.Create: %v", err)
	}
	if err := db.Projects().Create(ctx, &storage.Project{ID: "proj-1", Name: "P1", Slug: "p1", CreatedAt: time.Now().UTC(), CreatedBy: admin.ID}); err != nil {
		t.Fatalf("Projects.Create: %v", err)
	}
	pkiSvc := pki.New(db)
	if _, err := pkiSvc.EnsureCA(ctx, "proj-1", admin.ID); err != nil {
		t.Fatalf("EnsureCA: %v", err)
	}
	enrollSvc := enrollment.New(db).WithPKI(pkiSvc)
	pat, err := enrollSvc.MintEnrollmentToken(ctx, enrollment.MintEnrollmentTokenInput{
		ProjectID: "proj-1", MaxUses: 1, TTL: time.Hour, IssuedByUser: admin.ID, AutoApprove: true,
	})
	if err != nil {
		t.Fatalf("MintEnrollmentToken: %v", err)
	}
	serverKey, err := link.GenerateStaticKey()
	if err != nil {
		t.Fatalf("GenerateStaticKey: %v", err)
	}

	// The backend speaks plain HTTP: TLS ends at the proxy.
	allow := func(h string) bool { return h == "127.0.0.1" }
	svc := core.NewAgentLinkService()
	r := gin.New()
	r.Use(waitForHandlers(t))
	RegisterV2AgentEnrollRoute(r, NewEnrollV2Handler(enrollSvc, pkiSvc, link.StaticKeys(serverKey)).WithAllowedHosts(allow).WithDB(db))
	RegisterV2AgentLinkRoute(r, NewAgentLinkHandler(svc, ProjectCA(db), link.StaticKeys(serverKey)).WithAllowedHosts(allow).WithDB(db))
	backend := httptest.NewServer(r)
	t.Cleanup(backend.Close)

	// The proxy sees everything in clear after terminating TLS: tap
	// its connections to the backend.
	target, _ := url.Parse(backend.URL)
	tap := &byteTap{}
	rp := httputil.NewSingleHostReverseProxy(target)
	rp.Transport = tapTransport(tap)
	proxy := httptest.NewTLSServer(rp)
	t.Cleanup(proxy.Close)

	return &e2eServer{
		db: db, svc: svc, serverKey: serverKey, pat: pat.PlaintextToken,
		proxy:   proxy,
		proxyCA: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: proxy.Certificate().Raw}),
		tap:     tap,
	}
}

// TestAgentLink_ThroughTLSTerminatingProxy runs the real agent
// bring-up — sealed enrollment, then the Noise link — through a
// reverse proxy that terminates TLS with its own certificate, runs an
// RPC over the link, and checks that the proxy saw none of the
// secrets: not the PAT, not the issued certificate, not the RPC.
func TestAgentLink_ThroughTLSTerminatingProxy(t *testing.T) {
	s := startProxiedServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	proxyHost := strings.TrimPrefix(s.proxy.URL, "https://")
	identityDir := t.TempDir()
	sess, err := agent.BootstrapV2(ctx, agent.BootstrapV2Options{
		IdentityDir: identityDir,
		ServerURL:   "wss://" + proxyHost + "/api/v1/agent/link",
		EnrollURL:   "https://" + proxyHost,
		ServerKey:   link.EncodeServerKey(s.serverKey.Public),
		TLSCAPEM:    s.proxyCA,
		PAT:         s.pat,
		Hostname:    "e2e-host",
	})
	if err != nil {
		t.Fatalf("BootstrapV2 through the proxy: %v", err)
	}
	defer sess.Close()

	const command, output = "rpc-command-marker-7f3a", "rpc-output-marker-91c2"
	go func() {
		_ = agent.ServeLink(ctx, sess, agent.AgentHandlerDeps{RPC: agent.AgentRPCHandlers{
			Exec: func(_ context.Context, req *v2pb.ExecRequest) *v2pb.ExecResponse {
				return &v2pb.ExecResponse{Stdout: []byte(output + ":" + req.Command)}
			},
		}})
	}()

	id, err := agent.LoadActiveIdentity(identityDir)
	if err != nil {
		t.Fatalf("LoadActiveIdentity: %v", err)
	}
	block, _ := pem.Decode(id.CertPEM)
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatalf("parse agent cert: %v", err)
	}
	agentID, _, err := authn.ParseAgentSANs(leaf)
	if err != nil {
		t.Fatalf("parseAgentSANs: %v", err)
	}
	if !waitRegistered(s.svc, agentID) {
		t.Fatal("agent not registered behind the proxy")
	}

	resp, err := core.CallAgentRPC(ctx, s.svc, authz.AsAgent(), agentID, &v2pb.RpcRequest{
		Payload: &v2pb.RpcRequest_Exec{Exec: &v2pb.ExecRequest{Command: command}},
	})
	if err != nil {
		t.Fatalf("CallAgentRPC: %v", err)
	}
	if got := string(resp.GetExec().GetStdout()); got != output+":"+command {
		t.Fatalf("RPC stdout = %q", got)
	}

	seen := s.tap.bytes()
	if !bytes.Contains(seen, []byte("/api/v1/agent/link")) || !bytes.Contains(seen, []byte("/api/v1/agents/enroll")) {
		t.Fatal("tap did not see the enrollment and link requests; the test is not exercising the proxy")
	}
	for name, secret := range map[string][]byte{
		"PAT":                 []byte(s.pat),
		"PAT secret":          []byte(s.pat[strings.LastIndex(s.pat, ".")+1:]),
		"agent certificate":   block.Bytes[len(block.Bytes)-64:],
		"certificate PEM":     []byte("BEGIN CERTIFICATE"),
		"RPC request":         []byte(command),
		"RPC response":        []byte(output),
		"agent hostname":      []byte("e2e-host"),
		"agent id":            []byte(agentID),
		"agent public key":    leaf.RawSubjectPublicKeyInfo,
		"enrollment protobuf": []byte("CERTIFICATE REQUEST"),
	} {
		if bytes.Contains(seen, secret) {
			t.Errorf("the TLS-terminating proxy saw the %s in clear", name)
		}
	}
}

// tapTransport returns an http.Transport whose backend connections
// are tapped.
func tapTransport(tap *byteTap) *http.Transport {
	return &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			c, err := (&net.Dialer{}).DialContext(ctx, network, addr)
			if err != nil {
				return nil, err
			}
			return &tapConn{Conn: c, tap: tap}, nil
		},
	}
}
