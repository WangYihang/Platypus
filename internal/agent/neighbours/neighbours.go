// Package neighbours reads which machines this host knows on the networks of
// its cards (#490, docs/design/network-discovery.md), from the neighbour table
// of the Linux kernel. Reading it sends nothing into the network.
package neighbours

import (
	"cmp"
	"context"
	"math"
	"net"
	"slices"
	"strings"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// maxNeighbours keep an answer far below the size of a frame. The table of a
// kernel holds 1,024 unless it is told otherwise.
const maxNeighbours = 4096

// Handle answers a NeighboursRequest.
func Handle(context.Context, *v2pb.NeighboursRequest) *v2pb.NeighboursResponse {
	resp := &v2pb.NeighboursResponse{}
	cards := map[int]string{}
	all, err := net.Interfaces()
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	for _, i := range all {
		if i.Flags&net.FlagLoopback == 0 && onCard(i.Name) {
			cards[i.Index] = i.Name
		}
	}
	if resp.NoCard = len(cards) == 0; resp.NoCard {
		return resp
	}
	list, err := table()
	if err != nil {
		resp.Error = err.Error()
		return resp
	}
	resp.Neighbours, resp.LeftOut = onCards(list, cards, gateways())
	return resp
}

// neighbour is an entry of the table that answered at some time.
type neighbour struct {
	index   int
	address net.IP
	mac     net.HardwareAddr
	// age is how many seconds ago it last answered.
	age    uint32
	router bool
}

// onCards are the neighbours behind the cards, who answered last first, and how
// many are left out.
func onCards(list []neighbour, cards map[int]string, gateways map[string]bool) ([]*v2pb.Neighbour, uint32) {
	out := []*v2pb.Neighbour{}
	for _, n := range list {
		if card, ok := cards[n.index]; ok {
			address := n.address.String()
			out = append(out, &v2pb.Neighbour{
				Mac: n.mac.String(), Address: address, Interface: card, AgeSeconds: n.age, Router: n.router || gateways[address],
			})
		}
	}
	slices.SortFunc(out, func(a, b *v2pb.Neighbour) int {
		return cmp.Or(cmp.Compare(a.AgeSeconds, b.AgeSeconds), strings.Compare(a.Mac, b.Mac), strings.Compare(a.Address, b.Address))
	})
	if len(out) <= maxNeighbours {
		return out, 0
	}
	return out[:maxNeighbours], uint32(min(len(out)-maxNeighbours, math.MaxUint32))
}

// Outside says whether others on the network can see an interface: see
// NetworkInterface.outside.
func Outside(name string) bool { return onCard(name) || onDefaultRoute(name) }
