//go:build android || linux

// Package androiddns makes Go's pure-Go resolver work on Android, where
// Android has no /etc/resolv.conf and DNS goes through netd's dnsproxyd
// socket instead. The wire protocol mirrors bionic's libnetd_client and
// the DnsResolver mainline module.
package androiddns

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync/atomic"
	"syscall"
)

const (
	// maxCmdSize is FrameworkListener's CMD_BUF_SIZE in AOSP: the
	// command including its trailing NUL must arrive in one read.
	maxCmdSize = 1024
	// maxAnswerSize is our cap on dnsproxyd's reply (netd itself uses
	// 8 KiB).
	maxAnswerSize = 0xffff
)

// noResNSend records that the daemon rejected resnsend, meaning this is
// Android 9 or older; subsequent queries use getaddrinfo.
var noResNSend atomic.Bool

var errUnknownCommand = errors.New("androiddns: dnsproxyd does not recognize the command")

func query(ctx context.Context, msg []byte) ([]byte, error) {
	if !noResNSend.Load() {
		ans, err := queryResNSend(ctx, msg)
		if !errors.Is(err, errUnknownCommand) {
			return ans, err
		}
		noResNSend.Store(true)
	}
	return queryGetAddrInfo(ctx, msg)
}

// reply is a dnsproxyd connection whose first four reply bytes are in
// head. Binary replies start with a big-endian int32; FrameworkListener
// text replies start with an ASCII response code.
type reply struct {
	net.Conn
	head [4]byte
	stop func() bool
}

func (r *reply) Close() error {
	r.stop()
	return r.Conn.Close()
}

func sendCommand(ctx context.Context, cmd string) (*reply, error) {
	if len(cmd)+1 > maxCmdSize {
		return nil, fmt.Errorf("androiddns: %d byte command too large for dnsproxyd command buffer", len(cmd)+1)
	}
	var d net.Dialer
	c, err := d.DialContext(ctx, "unix", socketPath)
	if err != nil {
		return nil, fmt.Errorf("androiddns: %w", err)
	}
	r := &reply{Conn: c}
	r.stop = context.AfterFunc(ctx, func() { _ = c.Close() })
	if deadline, ok := ctx.Deadline(); ok {
		_ = c.SetDeadline(deadline)
	}
	// FrameworkListener requires the NUL terminator in the same read.
	if _, err := c.Write([]byte(cmd + "\x00")); err != nil {
		_ = r.Close()
		return nil, fmt.Errorf("androiddns: %w", err)
	}
	if uc, ok := c.(*net.UnixConn); ok {
		_ = uc.CloseWrite()
	}
	if _, err := io.ReadFull(c, r.head[:]); err != nil {
		_ = r.Close()
		return nil, fmt.Errorf("androiddns: reading result: %w", err)
	}
	return r, nil
}

func isTextReply(head [4]byte) bool {
	return head[0] >= '0' && head[0] <= '9'
}

func (r *reply) textError() error {
	rest, _ := io.ReadAll(io.LimitReader(r.Conn, 256))
	text := strings.TrimRight(string(r.head[:])+string(rest), "\x00")
	if strings.HasPrefix(text, "500 Command not recognized") {
		return errUnknownCommand
	}
	return fmt.Errorf("androiddns: dnsproxyd: %q", text)
}

// queryResNSend forwards the raw DNS query to netd (Android 10+).
func queryResNSend(ctx context.Context, msg []byte) ([]byte, error) {
	cmd := "resnsend 0 0 " + base64.StdEncoding.EncodeToString(msg)
	r, err := sendCommand(ctx, cmd)
	if err != nil {
		return nil, err
	}
	defer r.Close()

	if isTextReply(r.head) {
		return nil, r.textError()
	}
	if res := int32(binary.BigEndian.Uint32(r.head[:])); res < 0 {
		return nil, fmt.Errorf("androiddns: dnsproxyd error %d (%v)", res, syscall.Errno(-res))
	}
	ansLen, err := readBE32(r)
	if err != nil {
		return nil, fmt.Errorf("androiddns: reading answer length: %w", err)
	}
	if ansLen > maxAnswerSize {
		return nil, fmt.Errorf("androiddns: bogus answer length %d", ansLen)
	}
	ans := make([]byte, ansLen)
	if _, err := io.ReadFull(r, ans); err != nil {
		return nil, fmt.Errorf("androiddns: reading answer: %w", err)
	}
	return ans, nil
}

func readBE32(r io.Reader) (uint32, error) {
	var be [4]byte
	if _, err := io.ReadFull(r, be[:]); err != nil {
		return 0, err
	}
	return binary.BigEndian.Uint32(be[:]), nil
}
