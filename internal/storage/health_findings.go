package storage

// healthKinds are the inventory kinds whose findings say how healthy a host
// is, not how secure: they are not among the project's security findings,
// nor in their counts. What is wrong is a Problem for each thing, with an alert.
var healthKinds = map[string]bool{InventoryKindHardware: true, InventoryKindServices: true, InventoryKindBackups: true}

// IsHealthKind says whether the findings of an inventory kind are about the
// host's health.
func IsHealthKind(kind string) bool { return healthKinds[kind] }
