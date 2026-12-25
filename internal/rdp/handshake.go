package rdp

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/asn1"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// RDP turns to TLS after its first messages, which a browser cannot do. So the
// browser speaks RDCleanPath, the protocol of IronRDP: it sends its first message
// for the desktop, and gets the answer with the certificates of the desktop.
// After that it sends what is inside TLS, which ends here.

const cleanPathVersion = 3390

type cleanPathError struct {
	Code int `asn1:"explicit,tag:0"`
}

type cleanPath struct {
	Version       int64          `asn1:"explicit,tag:0"`
	Error         cleanPathError `asn1:"explicit,optional,tag:1"`
	Destination   string         `asn1:"explicit,optional,utf8,tag:2"` // ignored: it is chosen here
	ProxyAuth     string         `asn1:"explicit,optional,utf8,tag:3"`
	ServerAuth    string         `asn1:"explicit,optional,utf8,tag:4"`
	Preconnection string         `asn1:"explicit,optional,utf8,tag:5"`
	X224          []byte         `asn1:"explicit,optional,tag:6"`
	Certificates  [][]byte       `asn1:"explicit,optional,tag:7"`
	ServerAddress string         `asn1:"explicit,optional,utf8,tag:9"`
}

const (
	x224Request  = 0xe0
	x224Confirm  = 0xd0
	negRequest   = 1
	negResponse  = 2
	protocolNLA  = 2
	protocolNLA2 = 8 // with one more answer at its end
)

func (s *Session) handshake(ctx context.Context) error {
	protocol, answer, err := s.askDesktop()
	if err != nil {
		return err
	}
	// Desktops make their certificates themselves: checkCert compares it with the
	// one that the user accepted.
	inside := tls.Client(streamConn{s.desktop}, &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12}) //nolint:gosec // G402: see above
	if err := inside.HandshakeContext(ctx); err != nil {
		return broken("the desktop does not speak TLS 1.2: %v", err)
	}
	certificates := inside.ConnectionState().PeerCertificates
	if err := s.checkCert(ctx, certificates[0]); err != nil {
		return err
	}
	s.inside, s.fromD = inside, bufio.NewReaderSize(inside, 64<<10)
	out := cleanPath{Version: cleanPathVersion, X224: answer, ServerAddress: "desktop"}
	for _, c := range certificates {
		out.Certificates = append(out.Certificates, c.Raw)
	}
	raw, err := asn1.Marshal(out)
	if err != nil {
		return err
	}
	if _, err := s.browser.Write(raw); err != nil {
		return err
	}
	if err := s.carrySignIn(protocol); err != nil {
		return err
	}
	if s.connect, err = readTPKT(s.fromB, browserSide); err != nil {
		return err
	}
	s.size, err = readConnect(s.connect, s.client)
	return err
}

// askDesktop passes on the first message, which says how to sign in. The desktop
// must take NLA: without it the password would be readable here.
func (s *Session) askDesktop() (protocol int, answer []byte, err error) {
	raw, err := readDER(s.fromB, browserSide)
	if err != nil {
		return 0, nil, err
	}
	var req cleanPath
	if rest, err := asn1.Unmarshal(raw, &req); err != nil || len(rest) > 0 || req.Version != cleanPathVersion {
		return 0, nil, broken("the browser does not speak RDCleanPath")
	}
	kind, asked, ok := negotiation(req.X224, x224Request)
	if !ok || kind != negRequest || asked&protocolNLA == 0 {
		return 0, nil, broken("the browser does not ask for Network Level Authentication")
	}
	if _, err := s.desktop.Write(req.X224); err != nil {
		return 0, nil, err
	}
	answer, err = readTPKT(s.desktop, desktopSide)
	if errors.Is(err, io.EOF) {
		return 0, nil, broken("the desktop does not speak RDP")
	}
	if err != nil {
		return 0, nil, err
	}
	kind, protocol, ok = negotiation(answer, x224Confirm)
	if !ok || kind != negResponse || protocol != protocolNLA && protocol != protocolNLA2 {
		return 0, nil, broken("the desktop does not use Network Level Authentication, without which this server could read the password")
	}
	return protocol, answer, nil
}

// negotiation reads the last 8 bytes of the first message of either side: its
// kind, and the protocols. Flags of a request ask for another way to sign in.
func negotiation(p []byte, want byte) (kind, protocols int, ok bool) {
	if len(p) < 19 || p[0] != formTPKT || int(binary.BigEndian.Uint16(p[2:])) != len(p) || p[5] != want {
		return 0, 0, false
	}
	p = p[len(p)-8:]
	if binary.LittleEndian.Uint16(p[2:]) != 8 || p[0] == negRequest && p[1] != 0 {
		return 0, 0, false
	}
	return int(p[0]), int(binary.LittleEndian.Uint32(p[4:])), true
}

// readDER reads one SEQUENCE.
func readDER(r io.Reader, who string) ([]byte, error) {
	out := make([]byte, 2)
	if _, err := io.ReadFull(r, out); err != nil {
		return nil, cut(err)
	}
	n := int(out[1])
	if out[0] != 0x30 || n > 0x82 || n == 0x80 {
		return nil, broken("%s sent a message of the sign-in that cannot be read", who)
	}
	if n > 0x80 {
		size := make([]byte, n-0x80)
		if _, err := io.ReadFull(r, size); err != nil {
			return nil, cut(err)
		}
		out, n = append(out, size...), 0
		for _, v := range size {
			n = n<<8 | int(v)
		}
	}
	head := len(out)
	out = append(out, make([]byte, n)...)
	_, err := io.ReadFull(r, out[head:])
	return out, cut(err)
}

// Refusal says why the desktop did not let the user in.
type Refusal struct {
	// Why is one of the Refused… below, or the number that Windows gave.
	Why string
}

func (r *Refusal) Error() string { return r.Why }

// The reasons that the page has a sentence for.
const (
	RefusedWrong      = "wrong_password"
	RefusedLocked     = "locked"
	RefusedChange     = "password_must_change"
	RefusedDisabled   = "disabled"
	RefusedNotAllowed = "not_allowed"
)

// refusals are the numbers of Windows for them.
var refusals = map[uint32]string{
	0xc000006d: RefusedWrong, 0xc000006a: RefusedWrong, 0xc0000064: RefusedWrong,
	0xc0000234: RefusedLocked,
	0xc0000224: RefusedChange, 0xc0000071: RefusedChange,
	0xc0000072: RefusedDisabled, 0xc0000193: RefusedDisabled,
	0xc000006e: RefusedNotAllowed, 0xc000006f: RefusedNotAllowed, 0xc0000070: RefusedNotAllowed,
	0xc000015b: RefusedNotAllowed, 0xc0000022: RefusedNotAllowed,
}

func refusal(code uint32) error {
	if why := refusals[code]; why != "" {
		return &Refusal{why}
	}
	return &Refusal{fmt.Sprintf("0x%08x", code)}
}

// signInMessage is a TSRequest of NLA ([MS-CSSP] 2.2.1).
type signInMessage struct {
	Version int `asn1:"explicit,tag:0"`
	Tokens  []struct {
		Token []byte `asn1:"explicit,tag:0"`
	} `asn1:"explicit,optional,tag:1"`
	Password []byte `asn1:"explicit,optional,tag:2"` // encrypted for the desktop
	Key      []byte `asn1:"explicit,optional,tag:3"`
	Error    int64  `asn1:"explicit,optional,tag:4"`
	Nonce    []byte `asn1:"explicit,optional,tag:5"`
}

func readSignIn(r io.Reader, who string) (m signInMessage, raw []byte, err error) {
	if raw, err = readDER(r, who); err != nil {
		return m, nil, err
	}
	if rest, err := asn1.Unmarshal(raw, &m); err != nil || len(rest) > 0 {
		return m, nil, broken("%s sent a message of the sign-in that cannot be read", who)
	}
	return m, raw, nil
}

// carryAnswer carries one message of the sign-in from the desktop.
func (s *Session) carryAnswer() error {
	m, raw, err := readSignIn(s.fromD, desktopSide)
	if errors.Is(err, io.EOF) { // older ones give no reason
		return &Refusal{RefusedWrong}
	}
	if err != nil {
		return err
	}
	if m.Error != 0 {
		return refusal(uint32(m.Error)) //nolint:gosec // G115: 32 bits, whatever the sign
	}
	_, err = s.browser.Write(raw)
	return err
}

// carrySignIn carries the messages of NLA, one of the browser and one of the
// desktop in turn, until the browser has sent the password.
func (s *Session) carrySignIn(protocol int) error {
	for {
		m, raw, err := readSignIn(s.fromB, browserSide)
		if err != nil {
			return err
		}
		if _, err := s.inside.Write(raw); err != nil {
			return err
		}
		if len(m.Password) > 0 {
			break
		}
		if err := s.carryAnswer(); err != nil {
			return err
		}
	}
	if protocol != protocolNLA2 {
		return nil
	}
	last := make([]byte, 4)
	if _, err := io.ReadFull(s.fromD, last); err != nil {
		return cut(err)
	}
	if binary.LittleEndian.Uint32(last) != 0 {
		return &Refusal{RefusedNotAllowed}
	}
	_, err := s.browser.Write(last)
	return err
}
