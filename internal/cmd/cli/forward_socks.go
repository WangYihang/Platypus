package main

import (
	"bytes"
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"io"
	"net/netip"

	"github.com/WangYihang/Platypus/internal/forward"
)

// The part of SOCKS5 that a proxy for connections needs: RFC 1928 with
// CONNECT only, and the password of RFC 1929.

const socksUser = "platypus"

const (
	socksVersion    = 5
	socksNoAuth     = 0
	socksPassword   = 2
	socksNoMethod   = 0xff
	socksConnect    = 1
	socksIPv4       = 1
	socksName       = 3
	socksIPv6       = 4
	socksAuthFormat = 1
)

// Answers to a request.
const (
	socksOK             = 0
	socksFailed         = 1
	socksNotAllowed     = 2
	socksUnreachable    = 4
	socksRefused        = 5
	socksNoSuchCommand  = 7
	socksNoSuchAddrType = 8
)

var (
	errNotSOCKS      = errors.New("not a SOCKS5 client")
	errSOCKSPassword = errors.New("wrong user name or password")
)

// socksRequest answers the greeting of a client and returns the target it
// asks for. After an error the client has its answer. It reads no byte too
// many: what follows belongs to the target.
func socksRequest(c io.ReadWriter, password string) (host string, port uint16, err error) {
	if err := socksGreeting(c, password); err != nil {
		return "", 0, err
	}
	head, err := readN(c, 4) // version, command, reserved, address type
	if err != nil {
		return "", 0, err
	}
	if head[0] != socksVersion {
		return "", 0, errNotSOCKS
	}
	if head[1] != socksConnect {
		return "", 0, errors.Join(errors.New("only CONNECT is offered"), socksAnswer(c, socksNoSuchCommand))
	}
	host, err = socksAddress(c, head[3])
	if err != nil {
		return "", 0, err
	}
	p, err := readN(c, 2)
	if err != nil {
		return "", 0, err
	}
	port = binary.BigEndian.Uint16(p)
	if host, err = forward.NormalHost(host); err != nil || port == 0 {
		return "", 0, errors.Join(errors.New("the target cannot be read"), socksAnswer(c, socksUnreachable))
	}
	return host, port, nil
}

func socksGreeting(c io.ReadWriter, password string) error {
	head, err := readN(c, 2)
	if err != nil {
		return err
	}
	if head[0] != socksVersion {
		return errNotSOCKS
	}
	methods, err := readN(c, int(head[1]))
	if err != nil {
		return err
	}
	method := byte(socksPassword)
	if password == "" {
		method = socksNoAuth
	}
	if !bytes.Contains(methods, []byte{method}) {
		_, err := c.Write([]byte{socksVersion, socksNoMethod})
		return errors.Join(errors.New("the client did not offer the password that the proxy asks for"), err)
	}
	if _, err := c.Write([]byte{socksVersion, method}); err != nil || password == "" {
		return err
	}
	return socksAuth(c, password)
}

func socksAuth(c io.ReadWriter, password string) error {
	format, err := readN(c, 1)
	if err != nil {
		return err
	}
	if format[0] != socksAuthFormat {
		return errNotSOCKS
	}
	user, err := readField(c)
	if err != nil {
		return err
	}
	pass, err := readField(c)
	if err != nil {
		return err
	}
	if subtle.ConstantTimeCompare(user, []byte(socksUser))&subtle.ConstantTimeCompare(pass, []byte(password)) != 1 {
		_, err := c.Write([]byte{socksAuthFormat, 1})
		return errors.Join(errSOCKSPassword, err)
	}
	_, err = c.Write([]byte{socksAuthFormat, 0})
	return err
}

func socksAddress(c io.ReadWriter, kind byte) (string, error) {
	switch kind {
	case socksName:
		name, err := readField(c)
		return string(name), err
	case socksIPv4, socksIPv6:
		n := 4
		if kind == socksIPv6 {
			n = 16
		}
		b, err := readN(c, n)
		if err != nil {
			return "", err
		}
		ip, _ := netip.AddrFromSlice(b)
		return ip.String(), nil
	}
	return "", errors.Join(errors.New("unknown kind of address"), socksAnswer(c, socksNoSuchAddrType))
}

// socksAnswer ends the handshake. The address in it is not known here.
func socksAnswer(c io.Writer, code byte) error {
	_, err := c.Write([]byte{socksVersion, code, 0, socksIPv4, 0, 0, 0, 0, 0, 0})
	return err
}

// socksCode is the answer for the outcome of a connection.
func socksCode(err error) byte {
	var r *forward.Refusal
	switch {
	case err == nil:
		return socksOK
	case !errors.As(err, &r):
		return socksFailed
	}
	switch r.Code {
	case forward.CodeNotAllowed:
		return socksNotAllowed
	case forward.CodeConnectionRefused:
		return socksRefused
	case forward.CodeUnresolved, forward.CodeUnreachable, forward.CodeTimeout:
		return socksUnreachable
	}
	return socksFailed
}

func readN(r io.Reader, n int) ([]byte, error) {
	b := make([]byte, n)
	_, err := io.ReadFull(r, b)
	return b, err
}

// readField reads a length and as many bytes.
func readField(r io.Reader) ([]byte, error) {
	n, err := readN(r, 1)
	if err != nil {
		return nil, err
	}
	return readN(r, int(n[0]))
}
