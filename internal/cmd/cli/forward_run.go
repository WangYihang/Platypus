package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/WangYihang/Platypus/internal/forward"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/vpn"
	"github.com/WangYihang/Platypus/sdk/go/v2/api"
)

const (
	// Between two tries to open a tunnel again; it doubles each time.
	minForwardPause = 500 * time.Millisecond
	maxForwardPause = 30 * time.Second
	// tunnelConflictWait is how long a refusal may come from the tunnel
	// that broke: the server counts it until it notices.
	tunnelConflictWait = 2 * time.Minute
	socksHandshakeTime = 30 * time.Second
	// sameRefusalPause is how long a refusal is not said again.
	sameRefusalPause = time.Minute
)

// forwarder listens on this machine and carries what connects through a
// tunnel, and through a new one if that breaks.
type forwarder struct {
	api         *tunnelAPI
	listeners   []*forwardListener
	card        *vpn.Card // nil without --vpn
	password    string    // of the SOCKS proxy; "" asks for none
	out, errOut io.Writer

	tunnel atomic.Pointer[link.Session] // nil while there is none
	conns  sync.WaitGroup

	mu   sync.Mutex
	said map[string]time.Time // refusals
}

type forwardListener struct {
	net.Listener
	forwardSpec
}

func (f *forwarder) close() {
	for _, l := range f.listeners {
		_ = l.Close()
	}
}

// run keeps a tunnel open until ctx ends, which is no error, or until a new
// one would not help.
func (f *forwarder) run(ctx context.Context) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer func() {
		f.close()
		cancel(nil)
		f.conns.Wait() // so that they end as cut, not as finished
	}()
	var lost time.Time // when the last tunnel ended
	pause, last := minForwardPause, ""
	for {
		l, err := f.api.open(ctx)
		if err == nil {
			started := time.Now()
			err = f.serve(ctx, l, lost.IsZero(), cancel)
			lost, last = time.Now(), ""
			if lost.Sub(started) > maxForwardPause {
				pause = minForwardPause
			}
		}
		if conflict, ok := errors.AsType[*vpn.Conflict](err); ok {
			return conflict // without the request it stopped: the server is reachable
		}
		switch {
		case ctx.Err() != nil:
			return cardError(ctx)
		case !worthRetry(err, lost):
			return err
		case f.api.host == "":
			return fmt.Errorf("%w. Get a new code in the web UI and start again", err)
		}
		if why := explain(err); why != last {
			f.say("%s. Trying to connect again.", why)
			last = why
		}
		select {
		case <-ctx.Done():
			return cardError(ctx)
		case <-time.After(pause):
		}
		pause = min(2*pause, maxForwardPause)
	}
}

// worthRetry reports whether a new tunnel may work after err. The first one
// is tried once: whoever started the command is there to read why.
func worthRetry(err error, lost time.Time) bool {
	if lost.IsZero() {
		return false
	}
	if ended, ok := errors.AsType[*tunnelEnded](err); ok {
		return ended.code != tunnelFinal
	}
	refused, ok := errors.AsType[*api.Error](err)
	if !ok {
		return true // the network
	}
	switch refused.Code {
	case "": // a proxy before the server
		return true
	case api.CodeOffline, api.CodeRateLimited, api.CodeRequestTimeout:
		return true
	case api.CodeConflict:
		return time.Since(lost) < tunnelConflictWait
	case api.CodeUnsupported, api.CodeNotConfigured:
		return false
	}
	return refused.Status >= http.StatusInternalServerError
}

// connected says where to connect to. The first time it starts to accept.
func (f *forwarder) connected(ctx context.Context, first bool, fail context.CancelCauseFunc) {
	if !first {
		f.say("Connected again.")
		return
	}
	for _, l := range f.listeners {
		_, _ = fmt.Fprintln(f.out, f.describe(l))
		if !l.local() && !l.socks {
			f.say("%s asks for no password: whoever reaches it can use it.", l.Addr())
		}
	}
	for _, l := range f.listeners {
		f.conns.Go(func() { f.accept(ctx, l) })
	}
	if f.card != nil {
		for _, n := range f.card.Networks() {
			_, _ = fmt.Fprintf(f.out, "Forwarding TCP connections to %s, through the network card %s\n", n, f.card.Name())
		}
		f.conns.Go(func() { f.acceptCard(ctx, fail) })
	}
}

func (f *forwarder) describe(l *forwardListener) string {
	if !l.socks {
		return fmt.Sprintf("Forwarding %s to %s", l.Addr(), target(l.host, l.port))
	}
	u := url.URL{Scheme: "socks5h", Host: l.Addr().String()}
	if f.password != "" {
		u.User = url.UserPassword(socksUser, f.password)
	}
	return "SOCKS proxy at " + u.String()
}

// serve lets connections use the tunnel until it ends, and returns why.
func (f *forwarder) serve(ctx context.Context, l *tunnelLink, first bool, fail context.CancelCauseFunc) error {
	sess, err := link.NewLimitedClientSession(l, forward.MaxWaiting)
	if err != nil {
		_ = l.Close()
		return err
	}
	defer context.AfterFunc(ctx, func() { _ = sess.Close() })()
	f.tunnel.Store(sess)
	defer f.tunnel.Store(nil)
	f.connected(ctx, first, fail) // not before: who reads the address connects at once
	for {
		stream, err := sess.AcceptRaw()
		if err != nil {
			_ = sess.Close()
			return l.end()
		}
		_ = stream.Close() // the server opens none
	}
}

func (f *forwarder) accept(ctx context.Context, l *forwardListener) {
	for {
		c, err := l.Accept()
		switch {
		case err == nil:
			f.conns.Go(func() { f.carry(ctx, l, c.(*net.TCPConn)) })
		case ctx.Err() != nil || errors.Is(err, net.ErrClosed):
			return
		default: // such as too many open files
			time.Sleep(100 * time.Millisecond)
		}
	}
}

// carry connects one client to its target.
func (f *forwarder) carry(ctx context.Context, l *forwardListener, c *net.TCPConn) {
	host, port := l.host, l.port
	if l.socks {
		defer context.AfterFunc(ctx, func() { _ = c.Close() })()
		_ = c.SetDeadline(time.Now().Add(socksHandshakeTime))
		var err error
		if host, port, err = socksRequest(c, f.password); err != nil {
			_ = c.Close()
			f.refused("SOCKS client", err)
			return
		}
		_ = c.SetDeadline(time.Time{})
	}
	conn, err := f.connect(ctx, host, port)
	if err != nil {
		f.refused(target(host, port), err)
	}
	if l.socks {
		if answer := socksAnswer(c, socksCode(err)); err == nil && answer != nil {
			conn.Abort()
			err = answer
		}
	}
	switch {
	case err == nil:
		_, _, _ = forward.Relay(ctx, forward.TCP{TCPConn: c}, conn)
	case l.socks:
		_ = c.Close() // not as cut: the answer has to arrive
	default:
		forward.TCP{TCPConn: c}.Abort()
	}
}

func (f *forwarder) connect(ctx context.Context, host string, port uint16) (*forward.Conn, error) {
	sess := f.tunnel.Load()
	if sess == nil {
		return nil, errors.New("there is no tunnel at the moment")
	}
	conn, _, err := forward.Open(ctx, sess, host, port, forward.Grant{}, "")
	return conn, err
}

func target(host string, port uint16) string { return net.JoinHostPort(host, strconv.Itoa(int(port))) }

// refused says why a connection failed; the same not again for a minute.
func (f *forwarder) refused(what string, err error) {
	if errors.Is(err, io.EOF) || errors.Is(err, context.Canceled) {
		return
	}
	line := what + ": " + err.Error()
	f.mu.Lock()
	again := time.Since(f.said[line]) < sameRefusalPause
	if !again {
		if f.said == nil || len(f.said) > 1000 {
			f.said = map[string]time.Time{}
		}
		f.said[line] = time.Now()
	}
	f.mu.Unlock()
	if !again {
		f.say("%s", line)
	}
}

// say tells something beside the addresses. Parts of it come from the host:
// nothing in them may control the terminal.
func (f *forwarder) say(format string, args ...any) {
	_, _ = fmt.Fprintln(f.errOut, printable(fmt.Sprintf(format, args...)))
}

func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return '?'
	}, strings.ReplaceAll(s, "\n", ": "))
}
