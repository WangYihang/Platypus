package api

import (
	"context"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
)

// fleetHandlerForAuthzTest is a fleet upgrade handler without a
// distributor.
func fleetHandlerForAuthzTest(db *storage.DB, svc *core.AgentLinkService) *FleetUpgradesHandler {
	h := NewFleetUpgradesHandler(db, svc)
	h.upg.Latest = func(context.Context) operations.AgentRelease { return operations.AgentRelease{} }
	return h
}
