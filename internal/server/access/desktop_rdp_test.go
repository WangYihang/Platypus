package access

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/asn1"
	"encoding/hex"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strings"
	"testing"

	"github.com/coder/websocket"

	"github.com/WangYihang/Platypus/internal/storage"
)

// The first messages of RDP: the browser's inside RDCleanPath, and the answer of
// a desktop that takes Network Level Authentication.
var (
	rdpAsks    = []byte{3, 0, 0, 19, 14, 0xe0, 0, 0, 0, 0, 0, 1, 0, 8, 0, 3, 0, 0, 0}
	rdpAnswers = []byte{3, 0, 0, 19, 14, 0xd0, 0, 0, 0, 0, 0, 2, 0, 8, 0, 2, 0, 0, 0}
)

// serveRDP is a desktop that hangs up after TLS, with the certificate c.
func (s *desktopScene) serveRDP(t *testing.T, c tls.Certificate) {
	t.Helper()
	conn, err := s.listener.Accept()
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()
	_, _ = io.ReadFull(conn, make([]byte, len(rdpAsks)))
	_, _ = conn.Write(rdpAnswers)
	inside := tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{c}})
	_, _ = inside.Read(make([]byte, 4096))
}

// A certificate that nobody accepted keeps the browser from sending anything for
// the password. An accepted one is remembered, and another one is told.
func TestDesktopCertificate(t *testing.T) {
	s := newDesktopScene(t)
	ws, closed := s.show(t) // takes the first connection
	go func() { _ = ws.Close(websocket.StatusNormalClosure, "") }()
	within(t, "the desktop", closed)
	s.set(t, http.MethodPut, s.project+"/desktop_policy", fmt.Sprintf(`{"enabled":true,"clipboard":false,"ports":["rdp:%d"]}`, s.port))
	one, two := selfSigned(t), selfSigned(t)
	sum := func(c tls.Certificate) string {
		hash := sha256.Sum256(c.Certificate[0])
		return hex.EncodeToString(hash[:])
	}
	first, second := sum(one), sum(two)
	ask, err := asn1.Marshal(struct {
		Version int    `asn1:"explicit,tag:0"`
		X224    []byte `asn1:"explicit,tag:6"`
	}{3390, rdpAsks})
	must(t, err)
	for _, c := range []struct {
		what, accepts, reason string
		desktop               tls.Certificate
	}{
		{"unknown", "", "desktop_certificate: new:" + first, one},
		{"another one accepted", second, "desktop_certificate: new:" + first, one},
		{"accepted", first, "desktop_refused: wrong_password", one},
		{"known", "", "desktop_refused: wrong_password", one},
		{"changed", "", "desktop_certificate: changed:" + second, two},
		{"changed, the old one accepted", first, "desktop_certificate: changed:" + second, two},
		{"changed and accepted", second, "desktop_refused: wrong_password", two},
		{"the old one again", "", "desktop_certificate: changed:" + first, one},
	} {
		go s.serveRDP(t, c.desktop)
		url := fmt.Sprintf("%s%s/agents/%s/desktop/ws?protocol=rdp&port=%d&certificate=%s", strings.Replace(s.srv.URL, "http", "ws", 1), s.project, s.here.host.AgentID, s.port, c.accepts)
		ws, _, err := websocket.Dial(t.Context(), url, &websocket.DialOptions{Subprotocols: []string{"desktop"}, HTTPHeader: http.Header{"Authorization": {"Bearer " + s.member}}})
		must(t, err)
		must(t, ws.Write(t.Context(), websocket.MessageBinary, ask))
		_ = ws.Write(t.Context(), websocket.MessageBinary, []byte{0x30, 5, 0xa0, 3, 2, 1, 6}) // begins to sign in
		for err == nil {
			_, _, err = ws.Read(t.Context())
		}
		if websocket.CloseStatus(err) != 4001 || !strings.Contains(err.Error(), c.reason+`"`) {
			t.Errorf("%s: %v, want %s", c.what, err, c.reason)
		}
	}
	s.logged(t)
	rows, _, err := s.db.Activities().List(t.Context(), storage.AllHosts(), storage.ActivityFilter{Actions: []string{"desktop.close"}, Limit: 50})
	must(t, err)
	replaced := 0
	for _, r := range rows {
		if strings.Contains(r.Meta, `"certificate_accepted":true`) && strings.Contains(r.Meta, `"certificate_before":"`+first+`"`) {
			replaced++
		}
	}
	if replaced != 1 {
		t.Errorf("%d rows say that a certificate was replaced, want 1", replaced)
	}
}

func selfSigned(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	must(t, err)
	c := &x509.Certificate{SerialNumber: big.NewInt(1)}
	raw, err := x509.CreateCertificate(rand.Reader, c, c, &key.PublicKey, key)
	must(t, err)
	return tls.Certificate{Certificate: [][]byte{raw}, PrivateKey: key}
}
