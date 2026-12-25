package inventory

import (
	"cmp"
	"context"
	"errors"
	"time"

	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
)

// recent reports whether what is stored of kind is as good as a new
// collection: a host that only found another way to the server is the same. A
// restarted host, or another version of the collector, is not.
func recent(ctx context.Context, db *storage.DB, s ScheduleSettings, host *storage.Host, kind string, now time.Time) (bool, error) {
	statuses, err := db.InventoryStatuses().ListByHost(ctx, host.ID)
	if err != nil {
		return false, err
	}
	st := statuses[kind]
	if st == nil || st.ConsecutiveFailures > 0 || st.LastSuccessUnix < host.BootTimeUnix ||
		now.Sub(time.Unix(st.LastSuccessUnix, 0)) >= cmp.Or(Interval(s, kind), usualInterval(kind)) {
		return false, nil
	}
	collector, _, err := db.InventoryStatuses().Collector(ctx, host.ID, kind)
	if err != nil {
		return false, err
	}
	plugin, err := db.HostPlugins().Get(ctx, host.ID, PluginFor(kind, host.OS))
	if errors.Is(err, storage.ErrNotFound) {
		return collector == "", nil
	}
	return err == nil && plugin.Version == collector, err
}

// usualInterval is for a kind that is collected on connect only.
func usualInterval(kind string) time.Duration {
	switch k := kindSpec(kind); {
	case k != nil && k.Frequent:
		return settings.DefaultInventoryServicesIntervalMinutes * time.Minute
	case k != nil && k.Access:
		return settings.DefaultInventoryAccessIntervalHours * time.Hour
	}
	return settings.DefaultInventoryScheduleIntervalHours * time.Hour
}
