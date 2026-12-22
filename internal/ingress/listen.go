package ingress

import (
	"context"
	"net"
)

// Listen opens the server's public TCP listener.
//
// Its connections keep little unsent data in the kernel. Else the kernel
// takes megabytes of a download at once and then nothing for as long as a
// slow client needs for them, so the progress, counted as it is written,
// jumps ahead and then looks stalled (#564). Data in flight is not
// limited, so a fast client gets the same throughput.
func Listen(ctx context.Context, addr string) (net.Listener, error) {
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	return listener{ln}, nil
}

type listener struct{ net.Listener }

// Accept sets the limit on each connection: a multipath TCP listener, the
// default in Go, does not hand its own options on.
func (l listener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if tcp, ok := conn.(*net.TCPConn); ok {
		limitUnsent(tcp)
	}
	return conn, err
}
