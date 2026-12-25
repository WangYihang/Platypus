package operations

import (
	"context"
	"net/netip"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// sysInfoRequest asks an agent for its system information, and tells it how to
// find its public address. seen is for a new link only: the address it comes
// from, "" if that is not the host's own.
func (s *Service) sysInfoRequest(ctx context.Context, seen *string) *v2pb.RpcRequest {
	here := core.AnswersSTUN()
	from := &v2pb.PublicAddressSources{Seen: seen, Stun: here.On, StunPort: uint32(here.Port)}
	if s.settings != nil {
		p, err := s.settings.PublicAddress(ctx)
		if err != nil {
			log.L.Warn("public_address.settings_unread", "error", err.Error())
		}
		from.StunServers, from.NoWebsites = p.STUNServers, !p.Websites
	}
	return &v2pb.RpcRequest{Payload: &v2pb.RpcRequest_SysInfo{SysInfo: &v2pb.SysInfoRequest{PublicAddress: from}}}
}

// maxPublicAddresses is more than an agent finds.
const maxPublicAddresses = 16

// reportedAddresses are the public addresses that an agent says it found.
func reportedAddresses(l []*v2pb.PublicAddress) []storage.PublicAddress {
	var out []storage.PublicAddress
	for _, a := range l[:min(len(l), maxPublicAddresses)] {
		ip, err := netip.ParseAddr(a.GetIp())
		if err != nil || len(a.GetBy()) > 255 {
			continue
		}
		switch a.GetSource() {
		case "link", "stun", "website":
			out = append(out, storage.PublicAddress{IP: ip.WithZone("").String(), Source: a.GetSource(), By: a.GetBy()})
		}
	}
	return out
}
