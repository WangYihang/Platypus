package forward

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"sync/atomic"
	"syscall"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/ipranges"
	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Codes of a refusal (TcpConnectResponse.reject_code).
const (
	CodeUnsupported       = "unsupported_type"
	CodeMalformed         = "malformed_metadata"
	CodeBusy              = "resource_exhausted"
	CodeNotAllowed        = "not_allowed"
	CodeUnresolved        = "unresolved"
	CodeConnectionRefused = "connection_refused"
	CodeUnreachable       = "unreachable"
	CodeTimeout           = "timeout"
)

// Refusal is why there is no connection to a target.
type Refusal struct{ Code, Message string }

func (r *Refusal) Error() string { return r.Message }

const (
	defaultTimeout = 10 * time.Second
	maxTimeout     = 30 * time.Second
	// maxOpen is how many connections an agent has at a time, whatever
	// the server asks for.
	maxOpen = 1024
)

// Connector is the agent's side of one link: it connects to targets.
type Connector struct {
	open   atomic.Int64
	budget *budget

	// Replaced in tests.
	lookup func(ctx context.Context, host string) ([]netip.Addr, error)
	own    func() ([]netip.Addr, error)
}

// NewConnector returns the Connector for a new link.
func NewConnector() *Connector { return &Connector{budget: newBudget()} }

// Serve answers one STREAM_TYPE_TCP_CONNECT stream and carries its
// connection until it ends or ctx does.
func (c *Connector) Serve(ctx context.Context, stream io.ReadWriteCloser, metadata []byte) error {
	defer func() { _ = stream.Close() }()
	conn, err := c.connect(ctx, metadata)
	defer c.open.Add(-1)
	if err != nil {
		var r *Refusal
		if !errors.As(err, &r) {
			r = &Refusal{CodeUnreachable, err.Error()}
		}
		return link.WriteFrame(stream, &v2pb.TcpConnectResponse{RejectCode: r.Code, RejectMessage: r.Message})
	}
	if err := link.WriteFrame(stream, &v2pb.TcpConnectResponse{Address: conn.RemoteAddr().String()}); err != nil {
		tcpEnd{conn}.Abort()
		return err
	}
	_, _, err = Relay(ctx, tcpEnd{conn}, newConn(stream, c.budget))
	return err
}

// connect counts one more open connection, also when it fails.
func (c *Connector) connect(ctx context.Context, metadata []byte) (*net.TCPConn, error) {
	if c.open.Add(1) > maxOpen {
		return nil, &Refusal{CodeBusy, "the agent has too many forwarded connections"}
	}
	var req v2pb.TcpConnectRequest
	if err := proto.Unmarshal(metadata, &req); err != nil {
		return nil, &Refusal{CodeMalformed, "the request cannot be read"}
	}
	host, err := NormalHost(req.Host)
	if err != nil || req.Port == 0 || req.Port > 65535 {
		return nil, &Refusal{CodeMalformed, "the target is not a host and a port"}
	}
	g := Grant{Named: req.Named, ThisHost: req.ThisHost}
	for _, s := range req.Networks {
		p, err := netip.ParsePrefix(s)
		if err != nil {
			return nil, &Refusal{CodeMalformed, "an allowed network cannot be read"}
		}
		g.Networks = append(g.Networks, p)
	}
	timeout := defaultTimeout
	if req.TimeoutMs > 0 {
		timeout = min(time.Duration(req.TimeoutMs)*time.Millisecond, maxTimeout)
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return c.dial(ctx, host, uint16(req.Port), g)
}

// dial connects to the first address of host that g allows and that
// answers. It dials the addresses it judged, never the name: that may
// lead elsewhere a moment later.
func (c *Connector) dial(ctx context.Context, host string, port uint16, g Grant) (*net.TCPConn, error) {
	ips, err := c.resolve(ctx, host)
	if err != nil {
		return nil, err
	}
	own, err := c.ownAddrs()
	if err != nil {
		return nil, fmt.Errorf("the host's own addresses cannot be read: %w", err)
	}
	var allowed []netip.Addr
	for _, ip := range ips {
		if g.allows(ip, own) {
			allowed = append(allowed, ip.WithZone(""))
		}
	}
	if len(allowed) == 0 {
		return nil, notAllowed(host, ips[0])
	}
	for i, ip := range allowed {
		var conn *net.TCPConn
		if conn, err = dialAddr(ctx, netip.AddrPortFrom(ip, port), len(allowed)-i); err != nil {
			continue
		}
		if !g.ThisHost && reachedItself(conn) {
			tcpEnd{conn}.Abort()
			return nil, notAllowed(host, ip)
		}
		return conn, nil
	}
	return nil, dialRefusal(err)
}

func notAllowed(host string, ip netip.Addr) error {
	if host == ip.String() {
		return &Refusal{CodeNotAllowed, "the project does not allow " + host + " with this port"}
	}
	return &Refusal{CodeNotAllowed, fmt.Sprintf("%s leads to %s, which the project does not allow with this port", host, ip)}
}

// resolve returns at least one address of host.
func (c *Connector) resolve(ctx context.Context, host string) ([]netip.Addr, error) {
	if ip, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{ip}, nil
	}
	lookup := c.lookup
	if lookup == nil {
		lookup = func(ctx context.Context, host string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		}
	}
	ips, err := lookup(ctx, host)
	if err != nil && ctx.Err() != nil {
		return nil, &Refusal{CodeTimeout, "the name was not resolved in time"}
	}
	if err != nil || len(ips) == 0 {
		return nil, &Refusal{CodeUnresolved, "the host cannot resolve " + host}
	}
	return ips, nil
}

func (c *Connector) ownAddrs() ([]netip.Addr, error) {
	if c.own != nil {
		return c.own()
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil, err
	}
	var out []netip.Addr
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok {
			if ip, ok := netip.AddrFromSlice(n.IP); ok {
				out = append(out, ipranges.Plain(ip))
			}
		}
	}
	return out, nil
}

// dialAddr connects to one address, the first of n that share the time
// left.
func dialAddr(ctx context.Context, to netip.AddrPort, n int) (*net.TCPConn, error) {
	if deadline, ok := ctx.Deadline(); ok && n > 1 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Until(deadline)/time.Duration(n))
		defer cancel()
	}
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", to.String())
	if err != nil {
		return nil, err
	}
	return conn.(*net.TCPConn), nil
}

// reachedItself notices a connection that never left the machine though
// no interface has its address, such as one of a local route.
func reachedItself(conn *net.TCPConn) bool {
	local, ok1 := conn.LocalAddr().(*net.TCPAddr)
	remote, ok2 := conn.RemoteAddr().(*net.TCPAddr)
	return ok1 && ok2 && ipranges.Plain(local.AddrPort().Addr()) == ipranges.Plain(remote.AddrPort().Addr())
}

// wsaRefused is what Windows says; syscall.ECONNREFUSED is another number
// there.
const wsaRefused = syscall.Errno(10061)

func dialRefusal(err error) error {
	var timeout net.Error
	switch {
	case errors.Is(err, syscall.ECONNREFUSED), errors.Is(err, wsaRefused):
		return &Refusal{CodeConnectionRefused, "the target refused the connection"}
	case errors.As(err, &timeout) && timeout.Timeout():
		return &Refusal{CodeTimeout, "the target did not answer in time"}
	}
	return &Refusal{CodeUnreachable, "the target cannot be reached"}
}
