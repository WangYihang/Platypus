package operations

import (
	"context"
	"slices"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/storage"
)

// notUpdated reports whether the host is set to look only and does not provide
// kind, an inventory kind or a host list, so that what is stored of it stays as
// it was.
func notUpdated(h *storage.Host, kind string) bool {
	return lookOnly(h.AgentSupport) && inventory.RefusedByLookOnly(kind, h.OS)
}

// StoppedInventoryRequest asks which hosts of a project no longer provide what
// is stored of them.
type StoppedInventoryRequest struct {
	Project string `json:"-"`
	// Kinds are the inventory kinds that matter, all if empty.
	Kinds []string `json:"kinds,omitempty"`
}

func (r *StoppedInventoryRequest) scope() Scope { return Scope{Project: r.Project} }

// StoppedInventoryHost is a look-only host with data that is no longer updated.
type StoppedInventoryHost struct {
	HostID   string `json:"host_id"`
	Hostname string `json:"hostname"`
	// CollectedAtUnix is when the newest of it was collected.
	CollectedAtUnix int64 `json:"collected_at_unix"`
}

// StoppedInventory lists those hosts by name.
type StoppedInventory struct {
	Hosts []StoppedInventoryHost `json:"hosts"`
}

func (s *Service) registerStoppedInventory() {
	s.ListStoppedInventory = define(s, Spec{
		Name: "list_stopped_inventory", Action: authz.InventoryRead, Reach: ReachFiltered,
		// The pages that show the data ask for it as well.
		Audit: &AuditSpec{Category: storage.CategoryProject, Action: "inventory.stopped.view", Reads: true, Target: TargetProject},
	}, s.listStoppedInventory)
}

func (s *Service) listStoppedInventory(ctx context.Context, c *Call, req *StoppedInventoryRequest) (*StoppedInventory, error) {
	for _, kind := range req.Kinds {
		if !slices.Contains(inventory.Kinds, kind) {
			return nil, Errorf(apierror.CodeInvalidArgument, "%q is not a kind of inventory", kind)
		}
	}
	kinds, err := s.db.InventoryStatuses().OnLookOnlyHosts(ctx, c.visible(), c.Resource.ProjectID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list the look-only hosts", Err: err}
	}
	out := &StoppedInventory{Hosts: []StoppedInventoryHost{}}
	for _, k := range kinds { // a host's are together
		if len(req.Kinds) > 0 && !slices.Contains(req.Kinds, k.Kind) || !inventory.RefusedByLookOnly(k.Kind, k.OS) {
			continue
		}
		if n := len(out.Hosts); n > 0 && out.Hosts[n-1].HostID == k.HostID {
			out.Hosts[n-1].CollectedAtUnix = max(out.Hosts[n-1].CollectedAtUnix, k.CollectedAtUnix)
			continue
		}
		out.Hosts = append(out.Hosts, StoppedInventoryHost{HostID: k.HostID, Hostname: k.Hostname, CollectedAtUnix: k.CollectedAtUnix})
	}
	return out, nil
}
