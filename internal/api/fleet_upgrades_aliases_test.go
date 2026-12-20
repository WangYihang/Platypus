package api

import (
	"github.com/WangYihang/Platypus/internal/operations"
)

// The fleet upgrade types moved to the operation layer; the tests keep
// their names.
type (
	fleetUpgradeSummaryJSON = operations.UpgradeSummary
	upgradeBatchJSON        = operations.UpgradeBatch
	upgradeBatchItemJSON    = operations.UpgradeBatchItem
	fleetUpgradeHostJSON    = operations.UpgradeSummaryHost
)

const (
	upgradeItemQueued         = operations.UpgradeItemQueued
	upgradeItemRunning        = operations.UpgradeItemRunning
	upgradeItemExited         = operations.UpgradeItemExited
	upgradeItemFailed         = operations.UpgradeItemFailed
	upgradeItemSkippedOffline = operations.UpgradeItemSkippedOffline
	upgradeItemSkippedBusy    = operations.UpgradeItemSkippedBusy
)

var agentVersionOlder = operations.AgentVersionOlder
