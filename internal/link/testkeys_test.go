package link

import (
	"crypto/ed25519"
	"crypto/rand"
	"testing"
)

// testLink holds a server static key plus an agent identity for tests
// that exercise Dial / Serve without a real PKI: the "certificate" is
// opaque bytes because only the server-side caller interprets it.
type testLink struct {
	server StaticKey
	agent  StaticKey
	edPub  ed25519.PublicKey
}

func newTestLink(t *testing.T) *testLink {
	t.Helper()
	srv, err := GenerateStaticKey()
	if err != nil {
		t.Fatalf("GenerateStaticKey: %v", err)
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("ed25519: %v", err)
	}
	agent, err := StaticKeyFromEd25519(priv)
	if err != nil {
		t.Fatalf("StaticKeyFromEd25519: %v", err)
	}
	return &testLink{server: srv, agent: agent, edPub: pub}
}

func (l *testLink) serverConfig() ServerConfig {
	return ServerConfig{Keys: StaticKeys(l.server)}
}

func (l *testLink) serveOptions() ServeOptions {
	return ServeOptions{ServerConfig: l.serverConfig()}
}

func (l *testLink) dialOptions(url string) DialOptions {
	return DialOptions{
		URL:       url,
		ServerKey: l.server.Public,
		Static:    l.agent,
		Cert:      []byte("test-cert"),
	}
}
