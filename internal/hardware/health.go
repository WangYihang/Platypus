package hardware

import (
	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/storage"
)

// oldRulesVersion is what a collector before 1.1.0 can be judged by. What a
// newer one finds the first time is then no news for alerts.
const oldRulesVersion = 1

// Health is what a disk measures about itself.
type Health struct {
	// Missing is why there are no values.
	Missing          string `json:"missing,omitempty" jsonschema:"Why there are no values: old_plugin."`
	Temperature      *int   `json:"temperature_c,omitempty"`
	TemperatureLimit *int   `json:"temperature_limit_c,omitempty" jsonschema:"Above it the disk calls itself too hot."`
}

// missingOldPlugin: the collector is older than Health.
const missingOldPlugin = "old_plugin"

// complete says so when the collector is too old to return the health.
func (d *Disk) complete() {
	if d.Kind == "disk" && d.Health == nil {
		d.Health = &Health{Missing: missingOldPlugin}
	}
}

// NoteOldCollector says in the audit what an older collector does not
// collect: that nothing was found there must not look like good news.
func NoteOldCollector(audit *hostaudit.Audit, items []*storage.AuditItem) {
	for _, it := range items {
		if d := it.Item.(*Part).Disk; d != nil && d.Health != nil && d.Health.Missing == missingOldPlugin {
			audit.RulesVersion = oldRulesVersion
			audit.Warnings = append(audit.Warnings, hostaudit.Warning{
				Code:    "plugin_too_old",
				Message: "the temperature of disks, Btrfs and ZFS pools and the progress of a rebuild are not known: the plugin on this host is older than 1.1.0",
			})
			return
		}
	}
}

func (d *Disk) judgeHealth(h hits) {
	if t, limit := d.Health.Temperature, d.Health.TemperatureLimit; t != nil && limit != nil && *t > *limit {
		h.Add("disk_hot", low, certain, "%s: %d °C, its limit is %d °C", d.label(), *t, *limit)
	}
}
