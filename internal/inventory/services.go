package inventory

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/WangYihang/Platypus/internal/hostfacts/hostservices"
	"github.com/WangYihang/Platypus/internal/storage"
)

// ServicesPluginID collects the services and timers, on Linux only.
const ServicesPluginID = "com.platypus.sys-systemd-linux"

var hostServices = &auditKind{
	kind: storage.InventoryKindServices, plugins: map[string]string{"": ServicesPluginID}, method: "collect_services",
	what: "services", view: "Services",
	limits:       auditLimits{gatherLimits: defaultGatherLimits, items: 20_000},
	rulesVersion: hostservices.RulesVersion,
	// The collector returns nothing else, so its items do not say what they are.
	items:    map[string]func(json.RawMessage) (*storage.AuditItem, error){"": hostservices.Item},
	evaluate: hostservices.Evaluate,
	problems: hostservices.Problems,
	frequent: true,
	page:     serviceManagerRuns,
	carried:  hostservices.Types,
	merge: func(old *storage.HostSnapshot, stored, items []*storage.AuditItem) ([]*storage.AuditItem, error) {
		return items, hostservices.Compare(items, stored, old.CollectedAtUnix, time.Now().Unix())
	},
}

// serviceManagerRuns fails for a host where nothing manages services, such as a
// container: that none has failed there is no good news.
func serviceManagerRuns(raw json.RawMessage) error {
	var page struct {
		Manager     string `json:"manager"`
		Unavailable string `json:"unavailable"`
	}
	if err := json.Unmarshal(raw, &page); err != nil || page.Manager != "" {
		return err
	}
	return errors.New("not_available: " + page.Unavailable)
}
