package api

import (
	"context"
	"crypto/tls"
	"encoding/asn1"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"time"
)

// PROTOTYPE (#645). RDP switches to TLS in the middle of its first messages,
// which a browser cannot do. RDCleanPath, the protocol of IronRDP, has the
// client send its X.224 request in one message with where it wants to go. The
// proxy passes that on, does the TLS handshake with the desktop and answers
// with the X.224 response and the desktop's certificates. From there on it
// carries what is inside TLS, so THE SERVER CAN READ THE SESSION. With NLA
// (CredSSP) the password is encrypted once more, for the holder of the
// desktop's certificate; without NLA the server could read it too.

const rdCleanPathVersion = 3390

type rdCleanPathError struct {
	Code int `asn1:"explicit,tag:0"`
}

type rdCleanPath struct {
	Version       int64            `asn1:"explicit,tag:0"`
	Error         rdCleanPathError `asn1:"explicit,optional,tag:1"`
	Destination   string           `asn1:"explicit,optional,utf8,tag:2"`
	ProxyAuth     string           `asn1:"explicit,optional,utf8,tag:3"`
	ServerAuth    string           `asn1:"explicit,optional,utf8,tag:4"`
	Preconnection string           `asn1:"explicit,optional,utf8,tag:5"`
	X224          []byte           `asn1:"explicit,optional,tag:6"`
	Certificates  [][]byte         `asn1:"explicit,optional,tag:7"`
	ServerAddress string           `asn1:"explicit,optional,utf8,tag:9"`
}

const maxX224 = 4 << 10

// startRDP does the first messages between browser and desktop. The result
// carries what is inside TLS. The destination of the request is ignored: the
// server connected already, to the host it checked.
func startRDP(ctx context.Context, browser io.ReadWriter, desktop net.Conn, address string) (io.ReadWriteCloser, error) {
	raw, err := readDER(browser)
	if err != nil {
		return nil, err
	}
	var req rdCleanPath
	if _, err := asn1.Unmarshal(raw, &req); err != nil {
		return nil, fmt.Errorf("the first message is no RDCleanPath: %w", err)
	}
	if req.Version != rdCleanPathVersion || len(req.X224) == 0 || len(req.X224) > maxX224 {
		return nil, errors.New("an RDCleanPath request of another kind")
	}
	if _, err := desktop.Write(req.X224); err != nil {
		return nil, err
	}
	// TPKT: version 3, 0, and the length with these four bytes.
	head := make([]byte, 4)
	if _, err := io.ReadFull(desktop, head); err != nil {
		return nil, fmt.Errorf("the desktop did not answer: %w", err)
	}
	n := int(binary.BigEndian.Uint16(head[2:]))
	if head[0] != 3 || n < 7 || n > maxX224 {
		return nil, errors.New("this is no RDP server")
	}
	x224 := append(head, make([]byte, n-4)...)
	if _, err := io.ReadFull(desktop, x224[4:]); err != nil {
		return nil, err
	}
	// The desktop's certificate is its own. The user would have to be
	// asked about it, as every RDP client does.
	conn := tls.Client(desktop, &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12}) //nolint:gosec // G402: see above
	if err := conn.HandshakeContext(ctx); err != nil {
		return nil, fmt.Errorf("TLS with the desktop: %w", err)
	}
	answer := rdCleanPath{Version: rdCleanPathVersion, X224: x224, ServerAddress: address}
	for _, c := range conn.ConnectionState().PeerCertificates {
		answer.Certificates = append(answer.Certificates, c.Raw)
	}
	out, err := asn1.Marshal(answer)
	if err != nil {
		return nil, err
	}
	_, err = browser.Write(out)
	return conn, err
}

// readDER reads one SEQUENCE of at most 64 KiB.
func readDER(r io.Reader) ([]byte, error) {
	head := make([]byte, 2, 4)
	if _, err := io.ReadFull(r, head); err != nil {
		return nil, err
	}
	n := int(head[1])
	if head[0] != 0x30 || n > 0x82 || n == 0x80 {
		return nil, errors.New("the first message is no RDCleanPath")
	}
	if n > 0x80 {
		size := make([]byte, n-0x80)
		if _, err := io.ReadFull(r, size); err != nil {
			return nil, err
		}
		head = append(head, size...)
		n = 0
		for _, v := range size {
			n = n<<8 | int(v)
		}
	}
	out := append(head, make([]byte, n)...)
	_, err := io.ReadFull(r, out[len(head):])
	return out, err
}

// streamConn gives a stream without deadlines and addresses to package tls.
type streamConn struct{ io.ReadWriteCloser }

func (streamConn) LocalAddr() net.Addr              { return &net.TCPAddr{} }
func (streamConn) RemoteAddr() net.Addr             { return &net.TCPAddr{} }
func (streamConn) SetDeadline(time.Time) error      { return nil }
func (streamConn) SetReadDeadline(time.Time) error  { return nil }
func (streamConn) SetWriteDeadline(time.Time) error { return nil }
