package operations

import (
	"context"
	"encoding/json"
	"net/netip"
	"slices"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/storage"
)

// TopologyHistoryRequest asks for the links of a project's hosts in a time
// (docs/design/relay-history.md).
type TopologyHistoryRequest struct {
	Project  string
	From, To time.Time
}

func (r *TopologyHistoryRequest) scope() Scope { return Scope{Project: r.Project} }

// PastLink is a link of a host.
type PastLink struct {
	storage.WayRow
	// ThroughAnother: Via is a host that the caller does not see, or that is not
	// in the project any more, and is left out.
	ThroughAnother bool
}

// TopologyHistoryResult is what the topology of the past is built from.
type TopologyHistoryResult struct {
	// Networks are those of the hosts now, by host id, as far as one can tell.
	Networks map[string]string
	// Links are the last one that each host had begun before From, and those that
	// began until To, by host and then by time. None ends after the next begins.
	Links []PastLink
	// Counts is set if there were more than MaxPastLinks: how many links began in
	// each of 300 parts of the time. Links has only those from before.
	Counts []int
	// Cut are the hosts that began more than storage.MaxWaysOfHost links: Links
	// has only the newest of them, and nothing of these hosts from before.
	Cut []string
}

// MaxPastLinks is how many links are told one by one.
const MaxPastLinks = 5000

const pastSteps = 300

// maxPast is the longest time that one can ask for: a year, and some more.
const maxPast = 400 * 24 * time.Hour

func (r *TopologyHistoryRequest) check() error {
	switch {
	case !r.From.Before(r.To):
		return Errorf(apierror.CodeInvalidArgument, "from must be before to")
	case r.From.UTC().Year() < 1970 || r.To.UTC().Year() > 9999:
		return Errorf(apierror.CodeInvalidArgument, "from and to must be in the years 1970 to 9999")
	case r.To.Sub(r.From) > maxPast:
		return Errorf(apierror.CodeInvalidArgument, "from and to must be at most 400 days apart")
	}
	return nil
}

func (s *Service) topologyHistory(ctx context.Context, c *Call, req *TopologyHistoryRequest) (*TopologyHistoryResult, error) {
	if err := req.check(); err != nil {
		return nil, err
	}
	failed := func(err error) (*TopologyHistoryResult, error) {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read how hosts were connected", Err: err}
	}
	reach, sessions := c.visible(), s.db.Sessions()
	hosts, err := s.db.Hosts().ListByProject(ctx, reach, req.Project)
	if err != nil {
		return failed(err)
	}
	addrs, err := s.db.Relay().Addresses(ctx, req.Project)
	if err != nil {
		return failed(err)
	}
	out := &TopologyHistoryResult{Networks: map[string]string{}}
	seen := map[string]bool{}
	for _, h := range hosts {
		seen[h.ID] = true
		if n := networkOf(addrs[h.ID], h.PrimaryIP); n != "" {
			out.Networks[h.ID] = n
		}
	}
	rows, err := sessions.WaysAt(ctx, reach, req.Project, req.From)
	if err != nil {
		return failed(err)
	}
	began, err := sessions.WaysBetween(ctx, reach, req.Project, req.From, req.To, MaxPastLinks+1)
	if err != nil {
		return failed(err)
	}
	if len(began) > MaxPastLinks {
		began = nil
		if out.Counts, err = sessions.CountWays(ctx, reach, req.Project, req.From, req.To, pastSteps); err != nil {
			return failed(err)
		}
	}
	rows, out.Cut = cutWays(rows, began)
	for _, w := range inOrder(rows) {
		l := PastLink{WayRow: w}
		if w.Via != nil && *w.Via != "" && !seen[*w.Via] {
			l.Via, l.ThroughAnother = nil, true
		}
		out.Links = append(out.Links, l)
	}
	return out, nil
}

// cutWays adds began, which is sorted by time, to the last link of each host
// from before. A host with too many keeps the newest ones only: with an older
// one it would seem to have had no link in between.
func cutWays(before, began []storage.WayRow) (rows []storage.WayRow, cut []string) {
	count := map[string]int{}
	for _, w := range began {
		count[w.HostID]++
	}
	for id, n := range count {
		if n > storage.MaxWaysOfHost {
			cut = append(cut, id)
		}
	}
	slices.Sort(cut)
	for _, w := range before {
		if count[w.HostID] <= storage.MaxWaysOfHost {
			rows = append(rows, w)
		}
	}
	for _, w := range began {
		if count[w.HostID] <= storage.MaxWaysOfHost {
			rows = append(rows, w)
		}
		count[w.HostID]-- // what is left are the newest
	}
	return rows, cut
}

// inOrder sorts links by host and time. A host has one at a time: where the
// clocks of two servers make them overlap, the first ends when the next begins.
func inOrder(rows []storage.WayRow) []storage.WayRow {
	slices.SortStableFunc(rows, func(a, b storage.WayRow) int {
		if a.HostID != b.HostID {
			if a.HostID < b.HostID {
				return -1
			}
			return 1
		}
		return a.Start.Compare(b.Start)
	})
	for i := range rows[:max(len(rows)-1, 0)] {
		w, next := &rows[i], rows[i+1]
		if w.HostID == next.HostID && (w.End == nil || w.End.After(next.Start)) {
			w.End = &next.Start
		}
	}
	return rows
}

// networkOf is the network of the first of addresses, a JSON array of
// host:port, or else of ip. "" if there is none.
func networkOf(addresses, ip string) string {
	var list []string
	_ = json.Unmarshal([]byte(addresses), &list)
	if a, err := netip.ParseAddr(ip); err == nil {
		list = append(list, netip.AddrPortFrom(a.Unmap(), 0).String())
	}
	for _, n := range relayNets(list) {
		return n.String()
	}
	return ""
}
