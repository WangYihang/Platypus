package direct

import (
	"context"
	"net"
	"net/netip"
	"testing"
	"time"
)

// A signed packet from an address that the server could not have named gets no
// answer and becomes no target.
func TestPunchIgnoresSources(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	e, err := New()
	if err != nil {
		t.Fatal(err)
	}
	own := e.Addresses(ctx, nil).Own
	if len(own) == 0 || !own[0].Addr().Is4() {
		t.Skip("this machine has no IPv4 address but loopback")
	}
	secret := make([]byte, SecretSize)
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		_, _ = e.Connect(ctx, Host, Meeting{Secret: secret, Key: make([]byte, 32)})
	}()
	// ask pings the host from an address, and says whether anything came back.
	ask := func(from string, wait time.Duration) bool {
		t.Helper()
		s, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(netip.AddrPortFrom(netip.MustParseAddr(from), 0)))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = s.Close() }()
		to := netip.AddrPortFrom(netip.MustParseAddr(from), own[0].Port())
		if _, err := s.WriteToUDPAddrPort(packet(ping, Client, secret), to); err != nil {
			t.Fatal(err)
		}
		_ = s.SetReadDeadline(time.Now().Add(wait))
		_, err = s.Read(make([]byte, 1500))
		return err == nil
	}
	if !ask(own[0].Addr().String(), 5*time.Second) {
		t.Fatal("no answer to an address that is allowed")
	}
	if ask("127.0.0.1", 200*time.Millisecond) {
		t.Error("an answer to loopback")
	}
	cancel()
	<-ended
}
