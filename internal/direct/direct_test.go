package direct_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"io"
	"net/netip"
	"reflect"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/direct"
	"github.com/WangYihang/Platypus/internal/stun"
)

type side struct {
	conn *direct.Conn
	err  error
}

// meet connects two ends of this machine by way of loopback, which stands for
// what a STUN server saw.
func meet(t *testing.T, change func(client, host *direct.Meeting)) (client, host side) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), direct.Patience)
	defer cancel()
	c, h := end(t), end(t)
	secret := make([]byte, direct.SecretSize)
	_, _ = rand.Read(secret)
	mc := direct.Meeting{Secret: secret, Key: h.Key(), Peer: h.Addresses(ctx, nil)}
	mh := direct.Meeting{Secret: secret, Key: c.Key(), Peer: c.Addresses(ctx, nil)}
	if len(mc.Peer.Own) == 0 {
		t.Skip("this machine has no address but loopback")
	}
	if change != nil {
		change(&mc, &mh)
	}
	hosts := make(chan side, 1)
	go func() {
		conn, err := h.Connect(ctx, direct.Host, mh)
		hosts <- side{conn, err}
	}()
	client.conn, client.err = c.Connect(ctx, direct.Client, mc)
	if client.err != nil {
		cancel()
	}
	return client, <-hosts
}

func end(t *testing.T) *direct.End {
	t.Helper()
	e, err := direct.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	return e
}

func TestConnect(t *testing.T) {
	client, host := meet(t, nil)
	if client.err != nil || host.err != nil {
		t.Fatal(client.err, host.err)
	}
	go func() {
		s, err := host.conn.AcceptStream(t.Context())
		if err == nil {
			_, _ = io.Copy(s, s)
			_ = s.Close()
		}
	}()
	s, err := client.conn.OpenStream()
	if err != nil {
		t.Fatal(err)
	}
	go func() { // while it reads: else both sides may wait for room
		_, _ = s.Write(file[:mib])
		_ = s.Close()
	}()
	if got, err := io.ReadAll(s); err != nil || !bytes.Equal(got, file[:mib]) {
		t.Errorf("%d bytes, %v", len(got), err)
	}
	client.conn.Close(true)
	<-host.conn.Context().Done()
	if err := context.Cause(host.conn.Context()); !direct.Done(err) {
		t.Errorf("the host sees %v", err)
	}
	host.conn.Close(false)
}

// A key that the server did not name, and a secret that is another.
func TestConnectRefuses(t *testing.T) {
	stranger := end(t).Key()
	for name, change := range map[string]func(c, h *direct.Meeting){
		"key of the client": func(_, h *direct.Meeting) { h.Key = stranger },
		"key of the host":   func(c, _ *direct.Meeting) { c.Key = stranger },
		"secret":            func(c, _ *direct.Meeting) { c.Secret = make([]byte, direct.SecretSize) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			client, host := meet(t, change)
			if client.err == nil { // TLS 1.3: the client learns of a refusal with the first answer
				select {
				case <-client.conn.Context().Done():
				case <-time.After(5 * time.Second):
					t.Error("the client is connected")
				}
			}
			if host.err == nil {
				select {
				case <-host.conn.Context().Done():
				case <-time.After(5 * time.Second):
					t.Error("the host is connected")
				}
			}
		})
	}
}

func TestAddressesAskSTUN(t *testing.T) {
	srv, err := stun.Listen(t.Context(), "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go srv.Serve(t.Context())
	// Loopback is no address for others, so nothing is seen, but the answer
	// ends the waiting at once.
	begin := time.Now()
	a := end(t).Addresses(t.Context(), []string{srv.Addr().String()})
	if took := time.Since(begin); len(a.Seen) != 0 || took > 400*time.Millisecond {
		t.Errorf("%v after %s", a, took)
	}
}

func TestAddressesFor(t *testing.T) {
	parse := func(seen, own []string) direct.Addresses {
		a, err := direct.ParseAddresses(seen, own)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	host := parse([]string{"192.0.2.1:5000"}, []string{"10.0.0.2:5000", "100.64.0.2:5000", "[2001:db8::1]:5000", "[fd00::1]:5000"})
	public := parse([]string{"192.0.2.1:5000"}, []string{"[2001:db8::1]:5000"})
	other := parse([]string{"203.0.113.9:6000"}, nil)
	neighbour := parse([]string{"192.0.2.1:6000"}, nil)
	from := netip.MustParseAddr("192.0.2.1")
	if got := host.For(other, from); !reflect.DeepEqual(got, public) {
		t.Errorf("a stranger learns %v", got)
	}
	if got := host.For(neighbour, from); !reflect.DeepEqual(got, host) {
		t.Errorf("one behind the same address learns %v", got)
	}
	inside := parse([]string{"10.0.0.2:5000"}, nil)
	if got := inside.For(other, from); len(got.Seen) != 0 {
		t.Errorf("said to be seen inside, and was not: %v", got)
	}
	if got := inside.For(other, netip.MustParseAddr("::ffff:10.0.0.2")); len(got.Seen) != 1 {
		t.Error("the server is in the same network, and its hosts cannot be reached")
	}
	for _, bad := range []string{"127.0.0.1:5000", "10.0.0.1:22", "224.0.0.1:5000", "169.254.169.254:8000", "[fe80::1%eth0]:5000", "0.0.0.0:5000", "x"} {
		if _, err := direct.ParseAddresses([]string{bad}, nil); err == nil {
			t.Errorf("%s was taken", bad)
		}
	}
}
