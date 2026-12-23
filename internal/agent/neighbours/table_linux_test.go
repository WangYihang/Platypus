package neighbours

import (
	"encoding/binary"
	"math"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// message is an entry as the kernel sends it.
func message(index int, state uint16, flags byte, address, mac []byte, confirmed uint32) []byte {
	out := make([]byte, unix.SizeofNdMsg)
	binary.NativeEndian.PutUint32(out[4:], uint32(index))
	binary.NativeEndian.PutUint16(out[8:], state)
	out[10] = flags
	attribute := func(kind uint16, value []byte) {
		head := make([]byte, unix.SizeofRtAttr)
		binary.NativeEndian.PutUint16(head, uint16(len(head)+len(value)))
		binary.NativeEndian.PutUint16(head[2:], kind)
		out = append(append(out, head...), value...)
		for len(out)%4 != 0 {
			out = append(out, 0)
		}
	}
	attribute(unix.NDA_DST, address)
	if mac != nil {
		attribute(unix.NDA_LLADDR, mac)
	}
	times := make([]byte, 16)
	binary.NativeEndian.PutUint32(times, confirmed)
	attribute(unix.NDA_CACHEINFO, times)
	return out
}

func TestParse(t *testing.T) {
	mac := net.HardwareAddr{0x52, 0x54, 0, 1, 2, 3}
	v4, v6 := net.IPv4(192, 0, 2, 7).To4(), net.ParseIP("fe80::1")
	n, ok := parse(message(3, unix.NUD_STALE, 0, v4, mac, 24_100))
	if !ok || n.index != 3 || n.address.String() != "192.0.2.7" || n.mac.String() != "52:54:00:01:02:03" || n.age != 241 || n.router {
		t.Errorf("stale: %+v %v", n, ok)
	}
	if n, ok := parse(message(3, unix.NUD_REACHABLE, unix.NTF_ROUTER, v6, mac, 0)); !ok || !n.router || n.address.String() != "fe80::1" {
		t.Errorf("router: %+v %v", n, ok)
	}
	for name, data := range map[string][]byte{
		"nobody answered":  message(3, unix.NUD_FAILED, 0, v4, nil, 0),
		"being asked":      message(3, unix.NUD_INCOMPLETE, 0, v4, nil, 0),
		"entered by hand":  message(3, unix.NUD_PERMANENT, 0, v4, mac, 0),
		"a group":          message(3, unix.NUD_REACHABLE, 0, v4, net.HardwareAddr{0x33, 0x33, 0, 0, 0, 1}, 0),
		"everyone":         message(3, unix.NUD_REACHABLE, 0, v4, net.HardwareAddr{255, 255, 255, 255, 255, 255}, 0),
		"no card":          message(3, unix.NUD_REACHABLE, 0, v4, make([]byte, 6), 0),
		"answered for one": message(3, unix.NUD_REACHABLE, unix.NTF_PROXY, v4, mac, 0),
		"cut":              message(3, unix.NUD_REACHABLE, 0, v4, mac, 0)[:20],
		"empty":            nil,
	} {
		if n, ok := parse(data); ok {
			t.Errorf("%s: %+v", name, n)
		}
	}
}

// The kernel of the test answers, whatever it knows.
func TestTableOfThisMachine(t *testing.T) {
	list, err := table()
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range list {
		if n.index <= 0 || !isMachine(n.mac) {
			t.Errorf("%+v", n)
		}
	}
	if resp := Handle(t.Context(), nil); resp.GetError() != "" {
		t.Error(resp.GetError())
	}
}

func TestOnCard(t *testing.T) {
	sysClassNet, ipv4Routes = t.TempDir(), filepath.Join(t.TempDir(), "route")
	t.Cleanup(func() { sysClassNet, ipv4Routes = "/sys/class/net", "/proc/net/route" })
	for _, path := range []string{
		"eth0/device", "bond0/lower_eth0", "bond0.7/lower_bond0", "br0/lower_bond0.7", "br0/lower_vnet0", "vnet0",
		"docker0/lower_veth1", "veth1", "wg0", "loop0/lower_loop0",
	} {
		if err := os.MkdirAll(filepath.Join(sysClassNet, path), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	routes := "Iface\tDestination\tGateway\tFlags\tRefCnt\tUse\tMetric\tMask\tMTU\n" +
		"wg0\t00000000\t" + routeAddress(t, "192.0.2.1") + "\t0003\t0\t0\t0\t00000000\t0\n" +
		"eth0\t000200C0\t00000000\t0001\t0\t0\t0\t00FFFFFF\t0\n"
	if err := os.WriteFile(ipv4Routes, []byte(routes), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{
		"eth0": true, "bond0": true, "bond0.7": true, "br0": true,
		"vnet0": false, "docker0": false, "veth1": false, "wg0": false, "loop0": false, "gone": false,
	} {
		if onCard(name) != want {
			t.Errorf("onCard(%s) = %v", name, !want)
		}
	}
	if !Outside("wg0") || Outside("docker0") {
		t.Error("the default route leads outside, a bridge of containers does not")
	}
	if g := gateways(); len(g) != 1 || !g["192.0.2.1"] {
		t.Errorf("gateways = %v", g)
	}
}

// routeAddress writes an address as /proc/net/route does.
func routeAddress(t *testing.T, address string) string {
	t.Helper()
	const digits = "0123456789ABCDEF"
	number := binary.NativeEndian.Uint32(net.ParseIP(address).To4())
	out := make([]byte, 8)
	for i := range out {
		out[7-i] = digits[number>>(4*i)&15]
	}
	return string(out)
}

func TestOnCards(t *testing.T) {
	mac := net.HardwareAddr{0x52, 0x54, 0, 1, 2, 3}
	list := []neighbour{
		{index: 2, address: net.IPv4(192, 0, 2, 9), mac: mac, age: 90},
		{index: 2, address: net.IPv4(192, 0, 2, 1), mac: mac, age: 5},
		{index: 9, address: net.IPv4(172, 17, 0, 2), mac: mac},
	}
	got, left := onCards(list, map[int]string{2: "eth0"}, map[string]bool{"192.0.2.1": true})
	if len(got) != 2 || left != 0 || got[0].GetAddress() != "192.0.2.1" || !got[0].GetRouter() || got[1].GetRouter() || got[1].GetInterface() != "eth0" {
		t.Errorf("got %v, %d left out", got, left)
	}
	if got, left = onCards(slices.Repeat(list[:1], maxNeighbours+3), map[int]string{2: "eth0"}, nil); len(got) != maxNeighbours || left != 3 {
		t.Errorf("%d kept, %d left out", len(got), left)
	}
}

// TestAnswerFitsAFrame: the largest answer leaves half of a frame free.
func TestAnswerFitsAFrame(t *testing.T) {
	entry := neighbour{index: 2, address: net.ParseIP("2001:db8:1234:5678:9abc:def1:2345:6789"), mac: net.HardwareAddr{0x52, 0x54, 0, 1, 2, 3}, age: math.MaxUint32, router: true}
	list, left := onCards(slices.Repeat([]neighbour{entry}, 2*maxNeighbours), map[int]string{2: strings.Repeat("e", 15)}, nil)
	if size := proto.Size(&v2pb.NeighboursResponse{Neighbours: list, LeftOut: left}); size > link.FrameMaxBytes/2 {
		t.Errorf("%d bytes", size)
	}
}
