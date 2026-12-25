package inventory

import (
	"context"
	"errors"
	"fmt"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/hostfacts/neighbours"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// The machines on a host's networks. The agent reads them itself: the
// kernel tells about IPv6, and when one last answered, only over netlink, which
// a plugin cannot use.
var hostNeighbours = &auditKind{
	kind: storage.InventoryKindNeighbours, view: "Neighbours",
	fetch:    fetchNeighbours,
	evaluate: func([]*storage.AuditItem) []*storage.AuditFinding { return nil },
	also:     recordMachines,
}

// Why a host cannot be asked by its agent alone.
var (
	ErrLinuxOnly         = errors.New("this is collected on Linux only")
	ErrNotOnWindows      = errors.New("no files are watched on Windows")
	ErrNeedsAgentUpgrade = errors.New("the agent is too old to collect this; upgrade the agent")
)

func fetchNeighbours(ctx context.Context, svc *core.AgentLinkService, _ *storage.DB, host *storage.Host, s *auditState) error {
	if host.OS != "" && host.OS != "linux" {
		return ErrLinuxOnly
	}
	if !plugincompat.Resolve(host.AgentSupport).HasFeature(plugincompat.FeatureNeighbours) {
		return ErrNeedsAgentUpgrade
	}
	resp, err := core.CallAgentRPC(ctx, svc, authz.AsAgent(), host.AgentID, &v2pb.RpcRequest{
		Payload: &v2pb.RpcRequest_Neighbours{Neighbours: &v2pb.NeighboursRequest{}},
	})
	if err != nil {
		return err
	}
	if msg := resp.GetError() + resp.GetNeighbours().GetError(); msg != "" {
		return errors.New(msg)
	}
	got := resp.GetNeighbours()
	if got == nil {
		return errors.New("the agent returned no neighbours response")
	}
	if got.GetNoCard() {
		s.audit.Missing("the agent sees no network card, as in a container: it cannot tell which machines are on the host's networks")
	}
	if n := got.GetLeftOut(); n > 0 {
		s.audit.Missing(fmt.Sprintf("%d addresses left out, those that answered longest ago", n))
	}
	var invalid int
	if s.list, invalid = neighbours.Items(got.GetNeighbours(), s.audit.CollectedAtUnix); invalid > 0 {
		s.audit.Missing(fmt.Sprintf("%d entries left out, which are no address", invalid))
	}
	return nil
}

func recordMachines(ctx context.Context, db *storage.DB, host *storage.Host, audit *auditState) error {
	leftOut, err := db.NetworkMachines().Record(ctx, host.ProjectID, host.ID, neighbours.Seen(audit.list))
	if leftOut > 0 {
		audit.audit.Missing(fmt.Sprintf("%d new machines not added to the project's list, which has %d", leftOut, storage.MaxNetworkMachines))
	}
	return err
}
