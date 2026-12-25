package direct

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"math/big"
	"time"

	"github.com/quic-go/quic-go"
)

// protocol is the version of what is said over the connection.
const protocol = "platypus-direct/1"

var quicConfig = &quic.Config{
	HandshakeIdleTimeout: 2 * time.Second,
	InitialPacketSize:    1200, // the least there is: a VPN may have a small MTU
	// Short: a way that broke must not hold up a copy.
	MaxIdleTimeout:             5 * time.Second,
	KeepAlivePeriod:            time.Second,
	MaxIncomingStreams:         4,
	MaxIncomingUniStreams:      -1,
	MaxStreamReceiveWindow:     16 << 20,
	MaxConnectionReceiveWindow: 24 << 20,
}

// identity is a key for one connection. The private half never leaves the
// process; the server passes the public one on.
func identity() (ed25519.PublicKey, tls.Certificate, error) {
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		return nil, tls.Certificate{}, err
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotAfter: time.Now().Add(24 * time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, pub, key)
	return pub, tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, err
}

var errKey = errors.New("not the key that the server named")

// pinned accepts one key of the other side and nothing else.
func pinned(cert tls.Certificate, peer []byte) *tls.Config {
	return &tls.Config{
		MinVersion:             tls.VersionTLS13,
		Certificates:           []tls.Certificate{cert},
		ClientAuth:             tls.RequireAnyClientCert,
		InsecureSkipVerify:     true, //nolint:gosec // G402: VerifyConnection compares the key, which is all there is to know
		SessionTicketsDisabled: true,
		ServerName:             "platypus",
		NextProtos:             []string{protocol},
		VerifyConnection: func(s tls.ConnectionState) error {
			if len(s.PeerCertificates) == 1 {
				if k, ok := s.PeerCertificates[0].PublicKey.(ed25519.PublicKey); ok && k.Equal(ed25519.PublicKey(peer)) {
					return nil
				}
			}
			return errKey
		},
	}
}
