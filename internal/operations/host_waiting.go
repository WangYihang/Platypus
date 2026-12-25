package operations

import (
	"context"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

// A host is not offline because the server stopped: it waits to connect again.
// This says so for whatever shows hosts. HostOnline comes first, and alerts do
// not ask: they go by when a host was last seen.

// backWithin is how long a host may take to connect again after a stop, from
// when the first one is back, or from the start of the server if none is. The
// web has the same time for the past (past/stops.ts).
const backWithin = time.Minute

// waitingHosts are the hosts in reach, by id, that wait at now.
func (s *Service) waitingHosts(ctx context.Context, reach storage.HostReach, project string, now time.Time) (map[string]bool, error) {
	since, err := s.db.Sessions().WaitingSince(ctx, reach, project)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for id, back := range since {
		if back == nil {
			back = &s.started
		}
		if now.Sub(*back) < backWithin {
			out[id] = true
		}
	}
	return out, nil
}

// waitingOf is waitingHosts for the projects of hosts, if any of hosts is not
// online.
func (s *Service) waitingOf(ctx context.Context, reach storage.HostReach, hosts []*storage.Host, now time.Time) (map[string]bool, error) {
	asked, out := map[string]bool{}, map[string]bool{}
	for _, h := range hosts {
		if asked[h.ProjectID] || HostOnline(h, now) {
			continue
		}
		asked[h.ProjectID] = true
		of, err := s.waitingHosts(ctx, reach, h.ProjectID, now)
		if err != nil {
			return nil, err
		}
		for id := range of {
			out[id] = true
		}
	}
	return out, nil
}
