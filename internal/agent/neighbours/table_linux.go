package neighbours

import (
	"encoding/binary"
	"encoding/hex"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

// Where the kernel tells about interfaces and routes; replaced in tests.
var (
	sysClassNet = "/sys/class/net"
	ipv4Routes  = "/proc/net/route"
)

// onCard says whether an interface is a network card or on top of one: a
// bridge, bond, VLAN or macvlan. Its "lower_" links name what it is on.
func onCard(name string) bool { return onCardWithin(name, 8) }

func onCardWithin(name string, levels int) bool {
	dir := filepath.Join(sysClassNet, filepath.Base(name))
	if _, err := os.Stat(filepath.Join(dir, "device")); err == nil {
		return true
	}
	if levels == 0 {
		return false
	}
	below, _ := filepath.Glob(filepath.Join(dir, "lower_*"))
	return slices.ContainsFunc(below, func(path string) bool {
		return onCardWithin(strings.TrimPrefix(filepath.Base(path), "lower_"), levels-1)
	})
}

type route struct{ card, destination, gateway string }

// routes are those of IPv4. An IPv6 router says itself that it is one.
func routes() []route {
	data, _ := os.ReadFile(ipv4Routes)
	var out []route
	for line := range strings.Lines(string(data)) {
		if f := strings.Fields(line); len(f) > 7 && f[0] != "Iface" {
			out = append(out, route{card: f[0], destination: f[1] + "/" + f[7], gateway: f[2]})
		}
	}
	return out
}

func onDefaultRoute(name string) bool {
	return slices.ContainsFunc(routes(), func(r route) bool { return r.card == name && r.destination == "00000000/00000000" })
}

// gateways are the addresses that routes go through.
func gateways() map[string]bool {
	out := map[string]bool{}
	for _, r := range routes() {
		// The file has the four bytes as a number of this machine.
		if b, err := hex.DecodeString(r.gateway); err == nil && len(b) == net.IPv4len && r.gateway != "00000000" {
			ip := make(net.IP, net.IPv4len)
			binary.NativeEndian.PutUint32(ip, binary.BigEndian.Uint32(b))
			out[ip.String()] = true
		}
	}
	return out
}

// table reads the neighbours of IPv4 and IPv6. /proc/net/arp has only those of
// IPv4, and does not say when one last answered: the kernel keeps a machine that
// is gone for as long as the table is short.
func table() ([]neighbour, error) {
	var out []neighbour
	for _, family := range []int{unix.AF_INET, unix.AF_INET6} {
		data, err := syscall.NetlinkRIB(unix.RTM_GETNEIGH, family)
		if err != nil {
			// A kernel without IPv6 does not know its family.
			if family == unix.AF_INET6 {
				break
			}
			return nil, os.NewSyscallError("netlink", err)
		}
		messages, err := syscall.ParseNetlinkMessage(data)
		if err != nil {
			return nil, os.NewSyscallError("netlink", err)
		}
		for _, m := range messages {
			if n, ok := parse(m.Data); ok && m.Header.Type == unix.RTM_NEWNEIGH {
				out = append(out, n)
			}
		}
	}
	return out, nil
}

// answered are the states of an entry whose card answered. Left out: who is
// being asked or never answered, and what someone or the kernel entered.
const answered = unix.NUD_REACHABLE | unix.NUD_STALE | unix.NUD_DELAY | unix.NUD_PROBE

// userHz is what the kernel counts its times to programs in, on every machine.
const userHz = 100

// parse reads a message: struct ndmsg, then attributes.
func parse(data []byte) (n neighbour, ok bool) {
	if len(data) < unix.SizeofNdMsg {
		return n, false
	}
	n.index = int(int32(binary.NativeEndian.Uint32(data[4:])))
	if binary.NativeEndian.Uint16(data[8:])&answered == 0 || data[10]&unix.NTF_PROXY != 0 {
		return n, false
	}
	n.router = data[10]&unix.NTF_ROUTER != 0
	for rest := data[unix.SizeofNdMsg:]; len(rest) >= unix.SizeofRtAttr; {
		size := int(binary.NativeEndian.Uint16(rest))
		if size < unix.SizeofRtAttr || size > len(rest) {
			break
		}
		value := rest[unix.SizeofRtAttr:size]
		switch binary.NativeEndian.Uint16(rest[2:]) {
		case unix.NDA_DST:
			n.address = value
		case unix.NDA_LLADDR:
			n.mac = value
		case unix.NDA_CACHEINFO:
			// The first number is when it last confirmed that it is there. The
			// others also change when the kernel only looks after the entry.
			if len(value) >= 4 {
				n.age = binary.NativeEndian.Uint32(value) / userHz
			}
		}
		rest = rest[min(len(rest), (size+3)&^3):]
	}
	return n, isMachine(n.mac) && (len(n.address) == net.IPv4len || len(n.address) == net.IPv6len)
}

// isMachine leaves out the addresses of groups and all zeros.
func isMachine(mac net.HardwareAddr) bool {
	return len(mac) == 6 && mac[0]&1 == 0 && slices.ContainsFunc(mac, func(b byte) bool { return b != 0 })
}
