// Package neighbours holds the machines a host knows on its networks as the
// server keeps them (#490). The agent reads them from its kernel and sends
// nothing into the network. Collecting is internal/inventory's job.
package neighbours

import (
	"net"
	"net/netip"
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Type is the only type of these items.
const Type = "neighbour"

// Neighbour is a machine as one host sees it through one of its cards.
type Neighbour struct {
	MAC       string `json:"mac"`
	Interface string `json:"interface" jsonschema:"The host's own network interface it is behind."`
	// Addresses, the last answered first.
	Addresses []Address `json:"addresses"`
	// Router: a route of the host goes through it, or it says that it passes
	// packets on.
	Router       bool  `json:"router,omitempty"`
	LastSeenUnix int64 `json:"last_seen_unix" jsonschema:"When it last answered the host."`
	Known
}

// Address is an IP address that a neighbour answered for.
type Address struct {
	Address      string `json:"address"`
	LastSeenUnix int64  `json:"last_seen_unix"`
}

// Known is what the project knows of a MAC when it is read; it is not stored.
type Known struct {
	// MadeUp: software chose the MAC, not the maker of a card, as virtual
	// machines, containers and phones do. It may have another one tomorrow.
	MadeUp bool `json:"made_up,omitempty" jsonschema:"Software chose the MAC: a virtual machine, a container, or a phone that hides its own."`
	// State is one of storage.MachineStates, or empty for a machine that the
	// project no longer keeps.
	State string `json:"state,omitempty" enums:"agent,expected,on_server,router,host_address,no_agent" jsonschema:"The first that applies: agent (a host of the project), expected (someone marked it), on_server (the server knows it as a host, but not in this project), router, host_address (a host has its IP address but another MAC), no_agent."`
	// HostID and HostName are the host with its MAC or, for host_address, with
	// its address.
	HostID   string `json:"host_id,omitempty"`
	HostName string `json:"host_name,omitempty"`
	Note     string `json:"note,omitempty" jsonschema:"What someone wrote when marking it as expected."`
}

// MadeUp says whether software chose the MAC.
func MadeUp(mac string) bool {
	hw, err := net.ParseMAC(mac)
	return err == nil && hw[0]&2 != 0
}

// Items groups what the agent sent by MAC and interface, in its order. What
// is not a MAC or an IP address is left out and counted.
func Items(list []*v2pb.Neighbour, collectedAtUnix int64) (items []*storage.AuditItem, invalid int) {
	type key struct{ mac, card string }
	found := map[key]*Neighbour{}
	var order []*Neighbour
	for _, n := range list {
		mac, address := parse(n)
		if mac == "" {
			invalid++
			continue
		}
		seen := collectedAtUnix - int64(n.GetAgeSeconds())
		m := found[key{mac, n.GetInterface()}]
		if m == nil {
			m = &Neighbour{MAC: mac, Interface: n.GetInterface(), LastSeenUnix: seen}
			found[key{mac, n.GetInterface()}] = m
			order = append(order, m)
		}
		m.Router = m.Router || n.GetRouter()
		m.LastSeenUnix = max(m.LastSeenUnix, seen)
		m.Addresses = append(m.Addresses, Address{Address: address, LastSeenUnix: seen})
	}
	for _, m := range order {
		names := []string{m.MAC}
		for _, a := range m.Addresses {
			names = append(names, a.Address)
		}
		items = append(items, &storage.AuditItem{Type: Type, Name: strings.Join(names, " "), Item: m})
	}
	return items, invalid
}

func parse(n *v2pb.Neighbour) (mac, address string) {
	hw, err := net.ParseMAC(n.GetMac())
	ip, ipErr := netip.ParseAddr(n.GetAddress())
	if err != nil || ipErr != nil || len(hw) != 6 {
		return "", ""
	}
	return hw.String(), ip.Unmap().WithZone("").String()
}

// Seen merges the items of a host by MAC, for the project's list.
func Seen(items []*storage.AuditItem) []storage.SeenMachine {
	at := map[string]int{}
	var out []storage.SeenMachine
	for _, it := range items {
		n := it.Item.(*Neighbour)
		i, ok := at[n.MAC]
		if !ok {
			i = len(out)
			at[n.MAC] = i
			out = append(out, storage.SeenMachine{MAC: n.MAC})
		}
		m := &out[i]
		m.Router, m.SeenUnix = m.Router || n.Router, max(m.SeenUnix, n.LastSeenUnix)
		for _, a := range n.Addresses {
			if j := slices.IndexFunc(m.Addresses, func(b storage.MachineAddress) bool { return b.Address == a.Address }); j >= 0 {
				m.Addresses[j].LastSeenUnix = max(m.Addresses[j].LastSeenUnix, a.LastSeenUnix)
				continue
			}
			m.Addresses = append(m.Addresses, storage.MachineAddress{Address: a.Address, LastSeenUnix: a.LastSeenUnix})
		}
	}
	return out
}

// OwnAddresses are the MACs and IP addresses by which others see a host. Those
// that every machine may have, on each of its links, are left out.
func OwnAddresses(interfaces []*v2pb.NetworkInterface) []string {
	var out []string
	for _, i := range interfaces {
		if !i.GetOutside() {
			continue
		}
		if hw, err := net.ParseMAC(i.GetMac()); err == nil && len(hw) == 6 {
			out = append(out, hw.String())
		}
		for _, cidr := range i.GetAddrs() {
			if p, err := netip.ParsePrefix(cidr); err == nil && !p.Addr().IsLinkLocalUnicast() {
				out = append(out, p.Addr().Unmap().String())
			}
		}
	}
	return out
}
