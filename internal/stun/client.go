package stun

import (
	"context"
	"crypto/rand"
	"net"
	"net/netip"
	"time"
)

// again is how long after the question it is sent once more, as UDP may lose it.
const again = 300 * time.Millisecond

// Ask returns the address that server (host:port) sees, over "udp4" or "udp6".
// It waits until ctx ends, which the caller must limit.
func Ask(ctx context.Context, network, server string) (netip.AddrPort, error) {
	conn, err := (&net.Dialer{}).DialContext(ctx, network, server)
	if err != nil {
		return netip.AddrPort{}, err
	}
	defer func() { _ = conn.Close() }()
	defer context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })()

	var id ID
	_, _ = rand.Read(id[:]) // it never fails
	q := request(id)
	if _, err := conn.Write(q); err != nil {
		return netip.AddrPort{}, err
	}
	defer time.AfterFunc(again, func() { _, _ = conn.Write(q) }).Stop()
	b := make([]byte, maxPacket)
	for {
		n, err := conn.Read(b)
		if err != nil {
			return netip.AddrPort{}, err
		}
		if a, err := parseAnswer(b[:n], id); err == nil {
			return a, nil
		}
	}
}
