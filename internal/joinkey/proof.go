package joinkey

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"strings"
)

// Door is what the hosts of a project know of a key: enough to recognise who
// has it, not enough to enroll.
func (k *Key) Door() []byte {
	_, secret, _ := strings.Cut(k.Token, ".")
	return mac([]byte(secret), "platypus join door 1")
}

// The question and the answer of the search. To who does not have the door
// both are random.
const (
	ask     = "platypus+"
	say     = "platypus="
	nonce   = 16
	macLen  = 16
	askLen  = len(ask) + nonce + macLen
	sayLen  = len(say) + 2 + macLen
	context = "EXPORTER-platypus-join"
)

// Question returns the packet that asks for hosts with the door, and its nonce.
func Question(door []byte) (packet, n []byte) {
	n = make([]byte, nonce)
	_, _ = rand.Read(n) // never fails
	packet = append([]byte(ask), n...)
	return append(packet, mac(door, "ask", n)[:macLen]...), n
}

// Asks tells whether a packet looks like a question.
func Asks(packet []byte) bool {
	return len(packet) == askLen && string(packet[:len(ask)]) == ask
}

// Answer returns what to answer to a question that was asked with door: that
// the host is at port. nil if it was asked with another one.
func Answer(door, question []byte, port uint16) []byte {
	if !Asks(question) {
		return nil
	}
	n, sum := question[len(ask):len(ask)+nonce], question[len(ask)+nonce:]
	if !hmac.Equal(sum, mac(door, "ask", n)[:macLen]) {
		return nil
	}
	p := binary.BigEndian.AppendUint16(nil, port)
	return append(append([]byte(say), p...), mac(door, "say", n, p)[:macLen]...)
}

// Answered returns the port in an answer to the question with nonce n.
func Answered(door, n, packet []byte) (port uint16, ok bool) {
	if len(packet) != sayLen || string(packet[:len(say)]) != say {
		return 0, false
	}
	p, sum := packet[len(say):len(say)+2], packet[len(say)+2:]
	port = binary.BigEndian.Uint16(p)
	return port, port != 0 && hmac.Equal(sum, mac(door, "say", n, p)[:macLen])
}

// ALPN is the protocol between a new host and one of the project.
const ALPN = "platypus-join/1"

// Header names of that protocol, and where in it.
const (
	Path         = "/join"
	HeaderProof  = "Proof"
	HeaderServer = "Server"
)

// Side is who proves something.
type Side string

// The two ends of a connection.
const (
	NewHost Side = "new host"
	Host    Side = "host"
)

// Proof shows that side has door. It is worth nothing on another connection.
func Proof(door []byte, side Side, conn *tls.ConnectionState) (string, error) {
	exported, err := conn.ExportKeyingMaterial(context, nil, sha256.Size)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(mac(door, string(side), exported)), nil
}

// Proves tells whether proof is that of side with door.
func Proves(proof string, door []byte, side Side, conn *tls.ConnectionState) bool {
	want, err := Proof(door, side, conn)
	return err == nil && subtle.ConstantTimeCompare([]byte(proof), []byte(want)) == 1
}

// mac: label has no zero byte, and the parts of one label always have the same
// lengths.
func mac(key []byte, label string, parts ...[]byte) []byte {
	h := hmac.New(sha256.New, key)
	_, _ = h.Write([]byte(label + "\x00"))
	for _, p := range parts {
		_, _ = h.Write(p)
	}
	return h.Sum(nil)
}
