package stun

import (
	"context"
	"encoding/hex"
	"net"
	"net/netip"
	"runtime"
	"testing"
	"time"
)

func TestAnswer(t *testing.T) {
	id := ID{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}
	for _, from := range []string{"198.51.100.7:4711", "[2001:db8::7]:4711", "[::ffff:198.51.100.7]:4711"} {
		addr := netip.MustParseAddrPort(from)
		q := request(id)
		a := answer(q, addr)
		if a == nil || len(a) > len(q) {
			t.Fatalf("%s: answer of %d bytes to %d", from, len(a), len(q))
		}
		got, err := parseAnswer(a, id)
		if want := netip.AddrPortFrom(addr.Addr().Unmap(), addr.Port()); err != nil || got != want {
			t.Errorf("%s: got %v, %v", from, got, err)
		}
		if _, err := parseAnswer(a, ID{9}); err == nil {
			t.Errorf("%s: the answer to another question was taken", from)
		}
	}
}

// RFC 5769, 2.2 and 2.3: how others write an answer.
func TestParseAnswerOfOthers(t *testing.T) {
	const id = "b7e7a701bc34d686fa87dfae"
	for want, packet := range map[string]string{
		"192.0.2.1:32853": "0101003c2112a442" + id + "8022000b7465737420766563746f7220" +
			"002000080001a147e112a643" + "000800142b91f599fd9e90c38c7489f92af9ba53f06be7d7" + "80280004c07d4c96",
		"[2001:db8:1234:5678:11:2233:4455:6677]:32853": "010100482112a442" + id + "8022000b7465737420766563746f7220" +
			"002000140002a1470113a9faa5d3f179bc25f4b5bed2b9d9" + "00080014a382954e4be67bf11784c97c8292c275bfe3ed41" + "80280004c8fb0b4c",
	} {
		b, err := hex.DecodeString(packet)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := hex.DecodeString(id)
		if got, err := parseAnswer(b, ID(raw)); err != nil || got.String() != want {
			t.Errorf("got %v, %v; want %s", got, err, want)
		}
	}
}

// Nothing goes out that is longer than what came in, nor to other packets.
func TestNoAnswer(t *testing.T) {
	from := netip.MustParseAddrPort("198.51.100.7:1")
	short := header(bindingRequest, 0, ID{})
	wrong := request(ID{})
	wrong[4]++
	long := append(request(ID{}), 0, 0, 0, 0)
	for name, b := range map[string][]byte{
		"empty": nil, "too short for the answer": short, "no cookie": wrong, "false length": long,
		"an answer": answer(request(ID{}), from),
	} {
		if a := answer(b, from); a != nil {
			t.Errorf("%s: answered with %d bytes", name, len(a))
		}
	}
}

func TestLimit(t *testing.T) {
	var l limit
	now := time.Unix(1000, 0)
	count := func(ip string) (n int) {
		for range 2 * perSecond {
			if l.ok(netip.MustParseAddr(ip), now) {
				n++
			}
		}
		return n
	}
	if got := count("198.51.100.7") + count("2001:db8::1") + count("2001:db8::2"); got != 2*perSecond {
		t.Errorf("%d answers for an IPv4 address and one /64; want %d", got, 2*perSecond)
	}
	now = now.Add(time.Second)
	if got := count("198.51.100.7"); got != perSecond {
		t.Errorf("%d in the next second; want %d", got, perSecond)
	}
	for i := range 2 * maxAddresses {
		l.ok(netip.AddrFrom4([4]byte{11, 0, byte(i >> 8), byte(i)}), now)
	}
	if len(l.sent) != maxAddresses {
		t.Errorf("%d addresses counted; want %d", len(l.sent), maxAddresses)
	}
}

func TestAskServer(t *testing.T) {
	for _, listen := range []string{"127.0.0.1:0", "0.0.0.0:0", ":0"} {
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		s, err := Listen(ctx, listen)
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan struct{})
		go func() { s.Serve(ctx); close(done) }()
		_, port, _ := net.SplitHostPort(s.Addr().String())
		// On Linux 127.0.0.2 is an address of the host as well: the answer comes from it.
		ips := []string{"127.0.0.1"}
		if runtime.GOOS == "linux" && listen != "127.0.0.1:0" {
			ips = append(ips, "127.0.0.2")
		}
		for _, ip := range ips {
			got, err := Ask(ctx, "udp4", net.JoinHostPort(ip, port))
			if err != nil || !got.Addr().IsLoopback() {
				t.Errorf("%s by %s: %v, %v", listen, ip, got, err)
			}
		}
		cancel()
		<-done
	}
}
