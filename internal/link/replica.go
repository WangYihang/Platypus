package link

// Replica-to-replica channel (#425). Server replicas forward agent
// streams to the replica that holds an agent's link over a direct,
// cluster-internal TCP connection. Every connection runs a
// Noise_NNpsk0_25519_ChaChaPoly_SHA256 handshake keyed by the
// deployment's shared replica secret, so both ends prove they know it
// (mutual authentication) and everything after the handshake is
// encrypted. The first message carries the initiator's hello and the
// second the responder's, both opaque to this package (internal/cluster
// puts the replica id and the supported protocol versions in them).
//
// A cleartext version byte precedes the first message and is bound into
// the prologue; bump ReplicaWireVersion with any incompatible change to
// this handshake. Protocol versions above it are negotiated in the
// hellos, so a rolling upgrade (#438) runs N and N-1 side by side.

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net"

	"github.com/flynn/noise"
)

// ReplicaWireVersion is the version byte in front of the replica
// channel handshake.
const ReplicaWireVersion byte = 1

const replicaPrologueLabel = "platypus-replica"

// ReplicaPSK derives the 32-byte Noise pre-shared key from the
// deployment's replica secret.
func ReplicaPSK(secret []byte) []byte {
	h := sha256.New()
	h.Write([]byte("platypus-replica-psk/v1\x00"))
	h.Write(secret)
	return h.Sum(nil)
}

func replicaHandshakeState(psk []byte, initiator bool) (*noise.HandshakeState, error) {
	if len(psk) != 32 {
		return nil, errors.New("link: replica psk must be 32 bytes")
	}
	return noise.NewHandshakeState(noise.Config{
		CipherSuite:           cipherSuite,
		Pattern:               noise.HandshakeNN,
		Initiator:             initiator,
		Prologue:              []byte(fmt.Sprintf("%s/%d", replicaPrologueLabel, ReplicaWireVersion)),
		PresharedKey:          psk,
		PresharedKeyPlacement: 0,
	})
}

// ReplicaClientHandshake runs the initiator side over conn, sending
// hello and returning the encrypted connection and the responder's
// hello. A wrong secret on either side fails here.
func ReplicaClientHandshake(conn net.Conn, psk, hello []byte) (net.Conn, []byte, error) {
	hs, err := replicaHandshakeState(psk, true)
	if err != nil {
		return nil, nil, err
	}
	msg1, _, _, err := hs.WriteMessage([]byte{ReplicaWireVersion}, hello)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: write message 1: %v", ErrHandshake, err)
	}
	if err := writeMsg(conn, msg1); err != nil {
		return nil, nil, fmt.Errorf("link: send replica handshake: %w", err)
	}
	msg2, err := readMsg(conn)
	if err != nil {
		return nil, nil, fmt.Errorf("link: read replica handshake: %w", err)
	}
	peer, cs1, cs2, err := hs.ReadMessage(nil, msg2)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: peer does not hold the replica secret: %v", ErrHandshake, err)
	}
	return newSecureConn(conn, cs1, cs2), peer, nil
}

// ReplicaServerHandshake runs the responder side over conn. respond
// gets the initiator's hello and returns the hello to send back, or an
// error to refuse the connection.
func ReplicaServerHandshake(conn net.Conn, psk []byte, respond func(peerHello []byte) ([]byte, error)) (net.Conn, []byte, error) {
	hs, err := replicaHandshakeState(psk, false)
	if err != nil {
		return nil, nil, err
	}
	msg1, err := readMsg(conn)
	if err != nil {
		return nil, nil, fmt.Errorf("link: read replica handshake: %w", err)
	}
	if len(msg1) < 1 || msg1[0] != ReplicaWireVersion {
		return nil, nil, fmt.Errorf("%w: replica wire version", ErrBadPreamble)
	}
	peer, _, _, err := hs.ReadMessage(nil, msg1[1:])
	if err != nil {
		return nil, nil, fmt.Errorf("%w: peer does not hold the replica secret: %v", ErrHandshake, err)
	}
	reply, err := respond(peer)
	if err != nil {
		return nil, nil, err
	}
	msg2, cs1, cs2, err := hs.WriteMessage(nil, reply)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: write message 2: %v", ErrHandshake, err)
	}
	if err := writeMsg(conn, msg2); err != nil {
		return nil, nil, fmt.Errorf("link: send replica handshake: %w", err)
	}
	// The responder sends with the second cipher state.
	return newSecureConn(conn, cs2, cs1), peer, nil
}
