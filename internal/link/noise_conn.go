package link

import (
	"errors"
	"fmt"
	"net"
	"sync"

	"github.com/flynn/noise"
)

// ErrTampered is returned by a secure connection's Read when a frame
// fails authentication: modified, reordered, replayed or dropped
// frames all end up here (Noise nonces are implicit counters). The
// connection is closed when it happens.
var ErrTampered = errors.New("link: frame failed authentication")

// maxPlaintext is the largest plaintext that fits one Noise transport
// message.
const maxPlaintext = noise.MaxMsgLen - noiseTagLen

// secureConn is a net.Conn that carries Noise transport messages over
// an underlying byte stream (the WebSocket NetConn). Each Write is cut
// into frames of at most maxPlaintext bytes; each frame travels as a
// u16 length prefix plus ciphertext. Deadlines, addresses and Close go
// straight to the underlying connection.
type secureConn struct {
	net.Conn
	budget bool // both sides have one, see Hello.Budget

	rmu     sync.Mutex
	recv    *noise.CipherState
	pending []byte // decrypted bytes not yet handed to Read
	rerr    error  // sticky read error

	wmu  sync.Mutex
	send *noise.CipherState
	werr error // sticky write error
}

func newSecureConn(c net.Conn, send, recv *noise.CipherState) *secureConn {
	return &secureConn{Conn: c, send: send, recv: recv}
}

// Read returns decrypted bytes. Any authentication failure is fatal.
func (c *secureConn) Read(p []byte) (int, error) {
	c.rmu.Lock()
	defer c.rmu.Unlock()
	if len(c.pending) == 0 {
		if c.rerr != nil {
			return 0, c.rerr
		}
		if err := c.readFrame(); err != nil {
			c.rerr = err
			return 0, err
		}
	}
	n := copy(p, c.pending)
	c.pending = c.pending[n:]
	return n, nil
}

func (c *secureConn) readFrame() error {
	ct, err := readMsg(c.Conn)
	if err != nil {
		return err
	}
	pt, err := c.recv.Decrypt(nil, nil, ct)
	if err != nil {
		_ = c.Close()
		return fmt.Errorf("%w: %v", ErrTampered, err)
	}
	c.pending = pt
	return nil
}

// Write encrypts p in as many frames as needed.
func (c *secureConn) Write(p []byte) (int, error) {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if c.werr != nil {
		return 0, c.werr
	}
	written := 0
	for written < len(p) {
		chunk := p[written:]
		if len(chunk) > maxPlaintext {
			chunk = chunk[:maxPlaintext]
		}
		if err := c.writeFrame(chunk); err != nil {
			c.werr = err
			return written, err
		}
		written += len(chunk)
	}
	return written, nil
}

func (c *secureConn) writeFrame(chunk []byte) error {
	ct, err := c.send.Encrypt(nil, nil, chunk)
	if err != nil {
		return fmt.Errorf("link: encrypt frame: %w", err)
	}
	return writeMsg(c.Conn, ct)
}
