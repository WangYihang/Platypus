package api

import (
	"context"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/storage"
)

// fleetHandlerForAuthzTest is a fleet upgrade handler without a
// distributor.
func fleetHandlerForAuthzTest(db *storage.DB, svc *core.AgentLinkService) *FleetUpgradesHandler {
	h := NewFleetUpgradesHandler(db, svc)
	h.upg.LatestVersion = func(context.Context) string { return "" }
	return h
}
