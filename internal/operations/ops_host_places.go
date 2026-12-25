package operations

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/geoplace"
	"github.com/WangYihang/Platypus/internal/ipinfo"
	"github.com/WangYihang/Platypus/internal/storage"
)

// HostPlace is a place with the number of hosts there.
type HostPlace struct {
	// ID is what ListHostsRequest.Place takes.
	ID string `json:"id"`
	geoplace.Place
	HostCount
}

// HostCount counts hosts, and those of them online.
type HostCount struct {
	Hosts  int `json:"hosts"`
	Online int `json:"online"`
}

// HostPlacesResult is where a project's hosts are.
type HostPlacesResult struct {
	// Places have the most hosts first.
	Places []HostPlace `json:"places"`
	// NoAddress counts the hosts without a public address, Unknown those
	// whose address the database does not place.
	NoAddress HostCount `json:"no_address"`
	Unknown   HostCount `json:"unknown"`
	// Database is false when the server has no location database, and so
	// knows no places.
	Database bool `json:"database"`
}

// Place ids of the hosts that are at no place.
const (
	PlaceNoAddress = "no_address"
	PlaceUnknown   = "unknown"
)

// hostPlace is where a host is, and the id of that.
func hostPlace(h *storage.Host) (string, geoplace.Place) {
	addr, info := ipinfo.Public(h.PublicIPv4, h.PublicIPv6, h.PublicIP, h.EgressIP)
	if addr == "" {
		return PlaceNoAddress, geoplace.Place{}
	}
	p, ok := geoplace.Locate(info)
	if !ok {
		return PlaceUnknown, p
	}
	return p.ID(), p
}

func (s *Service) hostPlaces(ctx context.Context, c *Call, req *ProjectRequest) (*HostPlacesResult, error) {
	hosts, err := s.db.Hosts().ListAddresses(ctx, c.visible(), storage.HostListOpts{
		ProjectIDs: []string{req.Project},
		// Hosts waiting for approval are not in the host list either.
		States: []storage.HostState{storage.HostStateOnline, storage.HostStateOffline, storage.HostStateRejected},
	})
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list hosts", Err: err}
	}
	now := time.Now()
	haveV4, haveV6 := ipinfo.Available()
	places := map[string]*HostPlace{}
	for _, h := range hosts {
		id, p := hostPlace(h)
		at := places[id]
		if at == nil {
			at = &HostPlace{ID: id, Place: p}
			places[id] = at
		}
		at.Hosts++
		if HostOnline(h, now) {
			at.Online++
		}
	}
	out := &HostPlacesResult{Places: make([]HostPlace, 0, len(places)), Database: haveV4 || haveV6}
	for _, p := range places {
		switch p.ID {
		case PlaceNoAddress:
			out.NoAddress = p.HostCount
		case PlaceUnknown:
			out.Unknown = p.HostCount
		default:
			out.Places = append(out.Places, *p)
		}
	}
	slices.SortFunc(out.Places, func(a, b HostPlace) int {
		return cmp.Or(cmp.Compare(b.Hosts, a.Hosts), cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}

// hostsAt are the ids of the hosts matching o that are at a place.
func (s *Service) hostsAt(ctx context.Context, c *Call, o storage.HostListOpts, place string) ([]string, error) {
	hosts, err := s.db.Hosts().ListAddresses(ctx, c.visible(), o)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list hosts", Err: err}
	}
	ids := []string{}
	for _, h := range hosts {
		if id, _ := hostPlace(h); id == place {
			ids = append(ids, h.ID)
		}
	}
	if len(ids) > storage.MaxHostListIDs {
		return nil, Errorf(apierror.CodeInvalidArgument, "more than %d hosts are at this place; narrow the list with another filter", storage.MaxHostListIDs)
	}
	return ids, nil
}
