package link

import (
	"crypto/rand"
	"fmt"

	"github.com/flynn/noise"
)

// Enrollment runs over a single HTTPS POST that may cross a
// TLS-terminating proxy. The body is a preamble plus the first message
// of Noise NK, carrying the enroll request (and its install token)
// encrypted to the server's static key; the response body is the
// second NK message, whose payload only the holder of that static key
// could have produced. A proxy can neither read the install token nor
// forge the certificate the agent receives.
//
// The request message alone is not replay-protected (NK's first
// message has no responder randomness): a captured request could be
// re-sent, but the server redeems the install token again (the token's
// use count bounds that) and the replayer cannot read the response.

// maxEnrollPayload is the largest payload one NK message can carry:
// the Noise limit minus the ephemeral key and the AEAD tag.
const maxEnrollPayload = noise.MaxMsgLen - 32 - noiseTagLen

// ContentTypeEnroll is the media type of sealed enrollment bodies.
const ContentTypeEnroll = "application/x-platypus-noise-enroll"

// EnrollOpener completes the agent side of an enrollment round trip.
type EnrollOpener struct{ hs *noise.HandshakeState }

// SealEnrollRequest encrypts payload to the pinned server key and
// returns the HTTP request body plus the opener for the response.
func SealEnrollRequest(serverKey []byte, host string, payload []byte) ([]byte, *EnrollOpener, error) {
	pre, err := newPreamble(serverKey, host)
	if err != nil {
		return nil, nil, err
	}
	if len(payload) > maxEnrollPayload {
		return nil, nil, fmt.Errorf("link: enroll request of %d bytes exceeds %d", len(payload), maxEnrollPayload)
	}
	hs, err := noise.NewHandshakeState(noise.Config{
		CipherSuite: cipherSuite,
		Random:      rand.Reader,
		Pattern:     noise.HandshakeNK,
		Initiator:   true,
		Prologue:    prologue(purposeEnroll, pre.host),
		PeerStatic:  serverKey,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("link: noise init: %w", err)
	}
	body, _, _, err := hs.WriteMessage(pre.marshal(), payload)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: seal enroll request: %v", ErrHandshake, err)
	}
	return body, &EnrollOpener{hs: hs}, nil
}

// Open decrypts and authenticates the server's response body.
func (o *EnrollOpener) Open(body []byte) ([]byte, error) {
	payload, _, _, err := o.hs.ReadMessage(nil, body)
	if err != nil {
		return nil, fmt.Errorf("%w: enroll response not from the pinned server: %v", ErrHandshake, err)
	}
	return payload, nil
}

// EnrollSealer completes the server side of an enrollment round trip.
type EnrollSealer struct {
	hs *noise.HandshakeState
	// Host is the normalized hostname the agent used.
	Host string
	// KeyID names the server key the agent pinned.
	KeyID KeyID
}

// OpenEnrollRequest decrypts a sealed enroll request body. The
// returned sealer must be used to answer it.
func OpenEnrollRequest(body []byte, cfg ServerConfig) ([]byte, *EnrollSealer, error) {
	pre, msg1, err := parsePreamble(body)
	if err != nil {
		return nil, nil, err
	}
	key, pro, err := resolveResponder(cfg, pre, purposeEnroll)
	if err != nil {
		return nil, nil, err
	}
	hs, err := noise.NewHandshakeState(noise.Config{
		CipherSuite:   cipherSuite,
		Random:        rand.Reader,
		Pattern:       noise.HandshakeNK,
		Prologue:      pro,
		StaticKeypair: key,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("link: noise init: %w", err)
	}
	payload, _, _, err := hs.ReadMessage(nil, msg1)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: open enroll request: %v", ErrHandshake, err)
	}
	return payload, &EnrollSealer{hs: hs, Host: pre.host, KeyID: pre.keyID}, nil
}

// Seal encrypts the response payload.
func (s *EnrollSealer) Seal(payload []byte) ([]byte, error) {
	if len(payload) > maxEnrollPayload {
		return nil, fmt.Errorf("link: enroll response of %d bytes exceeds %d", len(payload), maxEnrollPayload)
	}
	body, _, _, err := s.hs.WriteMessage(nil, payload)
	if err != nil {
		return nil, fmt.Errorf("%w: seal enroll response: %v", ErrHandshake, err)
	}
	return body, nil
}
