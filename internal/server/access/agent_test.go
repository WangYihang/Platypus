package access

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/linkkey"
	"github.com/WangYihang/Platypus/internal/pki"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// agentServer listens for agents that a test plays itself.
type agentServer struct {
	*accessServer
	srv *httptest.Server
	key linkkey.Key
}

func newAgentServer(t *testing.T) *agentServer {
	t.Helper()
	return newAccessServer(t).listen(t)
}

func (a *accessServer) listen(t *testing.T) *agentServer {
	t.Helper()
	s := &agentServer{accessServer: a}
	var err error
	s.key, err = linkkey.New(s.db).Ensure(t.Context())
	must(t, err)
	s.srv = httptest.NewServer(s.engine)
	t.Cleanup(s.srv.Close)
	return s
}

// connect approves p's host and links its agent with a new certificate.
func (s *agentServer) connect(t *testing.T, p *accessProject) *link.Session {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	must(t, err)
	must(t, s.db.Hosts().Approve(t.Context(), p.host.ID, s.root.ID, "", time.Now()))
	cert, err := pki.New(s.db).IssueAgentCert(t.Context(), pki.IssueInput{ProjectID: p.id, AgentID: p.host.AgentID, AgentPubKey: pub})
	must(t, err)
	sess, err := s.dial(t, key, []byte(cert.CertPEM))
	must(t, err)
	for range 1000 { // the server registers the link just after the handshake
		if _, ok := s.links.Get(p.host.AgentID); ok {
			return sess
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the agent never connected")
	return nil
}

func (s *agentServer) dial(t *testing.T, key ed25519.PrivateKey, certPEM []byte) (*link.Session, error) {
	t.Helper()
	static, err := link.StaticKeyFromEd25519(key)
	must(t, err)
	block, _ := pem.Decode(certPEM)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	sess, err := link.Dial(ctx, link.DialOptions{
		URL:       "ws" + strings.TrimPrefix(s.srv.URL, "http") + "/api/v1/agent/link",
		ServerKey: s.key.Public, Static: static, Cert: block.Bytes,
		HTTPClient: &http.Client{Transport: &http.Transport{}},
	})
	if err == nil {
		t.Cleanup(func() { _ = sess.Close() })
	}
	return sess, err
}

// serve answers the streams the server opens with answer until the link
// ends.
func serve(sess *link.Session, answer func(hdr *v2pb.StreamHeader, stream io.ReadWriteCloser)) {
	for {
		hdr, stream, err := sess.Accept()
		if err != nil {
			return
		}
		go func() {
			defer func() { _ = stream.Close() }()
			answer(hdr, stream)
		}()
	}
}
