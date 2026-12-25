package operations

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/WangYihang/Platypus/internal/alerts"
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

// HostCount counts hosts, those of them online, and their open alerts.
type HostCount struct {
	Hosts  int `json:"hosts"`
	Online int `json:"online"`
	// Alerts counts the open alerts of these hosts, of the kinds that the
	// caller may read. As in alerts_summary, a muted alert is open and an
	// acknowledged one is not.
	Alerts int `json:"alerts"`
	// WorstAlert is the highest severity among them; absent without any.
	WorstAlert string `json:"worst_alert,omitempty" enums:"critical,high,medium,low,info"`
}

// addAlerts counts open alerts of a host here.
func (c *HostCount) addAlerts(a storage.HostAlerts) {
	c.Alerts += a.Open
	if c.WorstAlert == "" || slices.Index(alerts.Severities, a.Severity) < slices.Index(alerts.Severities, c.WorstAlert) {
		c.WorstAlert = a.Severity
	}
}

// HostPlacesResult is where a project's hosts are.
type HostPlacesResult struct {
	// Places have the most hosts first.
	Places []HostPlace `json:"places"`
	// NoAddress counts the hosts without a public address, Unknown those
	// whose address the database does not place.
	NoAddress HostCount `json:"no_address"`
	Unknown   HostCount `json:"unknown"`
	// ThroughOthers counts the hosts of all of these that are connected through
	// another host, or were when they were last online.
	ThroughOthers int `json:"through_others"`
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
	placed, err := s.placeHosts(ctx, c, req.Project)
	if err != nil {
		return nil, err
	}
	haveV4, haveV6 := ipinfo.Available()
	out := &HostPlacesResult{Database: haveV4 || haveV6}
	if out.ThroughOthers, err = s.throughOthers(ctx, req.Project, placed.at); err != nil {
		return nil, err
	}
	out.sort(placed.places)
	return out, nil
}

// placedHosts are the hosts that a caller sees, at their places.
type placedHosts struct {
	places map[string]*HostPlace
	at     map[string]*HostPlace // by host id
	online []string
}

// projectHosts are the hosts of a project that a map or a count has: those that
// wait for approval are not in the host list either.
func projectHosts(project string) storage.HostListOpts {
	return storage.HostListOpts{
		ProjectIDs: []string{project},
		States:     []storage.HostState{storage.HostStateOnline, storage.HostStateOffline, storage.HostStateRejected},
	}
}

// placeHosts finds the places of a project's hosts, and what is open there.
func (s *Service) placeHosts(ctx context.Context, c *Call, project string) (*placedHosts, error) {
	hosts, err := s.db.Hosts().ListAddresses(ctx, c.visible(), projectHosts(project))
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list hosts", Err: err}
	}
	now := time.Now()
	out := &placedHosts{places: map[string]*HostPlace{}, at: make(map[string]*HostPlace, len(hosts))}
	for _, h := range hosts {
		id, p := hostPlace(h)
		there := out.places[id]
		if there == nil {
			there = &HostPlace{ID: id, Place: p}
			out.places[id] = there
		}
		out.at[h.ID] = there
		there.Hosts++
		if HostOnline(h, now) {
			there.Online++
			out.online = append(out.online, h.ID)
		}
	}
	return out, s.countAlertsAt(ctx, c, out.at)
}

// sort puts each place where it belongs in the answer.
func (out *HostPlacesResult) sort(places map[string]*HostPlace) {
	out.Places = make([]HostPlace, 0, len(places))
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
}

// countAlertsAt adds the open alerts to the places of their hosts. Those of
// hosts that are not in at, which the caller does not see, are left out.
func (s *Service) countAlertsAt(ctx context.Context, c *Call, at map[string]*HostPlace) error {
	kinds, err := s.visibleAlertKinds(ctx, c)
	if err != nil {
		return err
	}
	open, err := s.db.Alerts().OpenByHost(ctx, c.visible(), c.Resource.ProjectID, kinds)
	if err != nil {
		return &Error{Kind: apierror.CodeInternal, Msg: "count alerts", Err: err}
	}
	for _, a := range open {
		if there := at[a.HostID]; there != nil {
			there.addAlerts(a)
		}
	}
	return nil
}

// throughOthers counts the hosts of at that are connected through another one.
func (s *Service) throughOthers(ctx context.Context, project string, at map[string]*HostPlace) (int, error) {
	ways, err := s.db.Relay().Ways(ctx, project)
	if err != nil {
		return 0, &Error{Kind: apierror.CodeInternal, Msg: "read how hosts are connected", Err: err}
	}
	n := 0
	for _, w := range ways {
		if w.Next != "" && at[w.HostID] != nil {
			n++
		}
	}
	return n, nil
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
