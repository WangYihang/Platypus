package metrics

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// Host inventory storage families (#465). Values come from the
// inventory GC, which runs on the leader only, so a follower replica
// reports zeros until it is elected.
var (
	inventoryRows = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: namespace, Subsystem: "inventory", Name: "stored_rows",
		Help: "Host inventory rows stored, by kind (env_snapshot, command_history, ssh_audit, ssh_key, auth_event, autostart_entry, container, container_image, credential_files, network_security, package_audit, hardware, developer_tools, git_repositories, file_version, file_content, neighbours, services, backups, backup_file), as of the last GC sweep.",
	}, []string{"kind"})
	inventoryBytes = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: namespace, Subsystem: "inventory", Name: "stored_bytes",
		Help: "Bytes of host inventory payload stored, by kind (env_snapshot, env_snapshot_raw, command_history, ssh_audit, ssh_key, auth_event, autostart_entry, container, container_image, credential_files, network_security, package_audit, hardware, developer_tools, git_repositories, file_version, file_content, neighbours, services, backups, backup_file), as of the last GC sweep.",
	}, []string{"kind"})
	inventoryGCDuration = prometheus.NewHistogram(prometheus.HistogramOpts{
		Namespace: namespace, Subsystem: "inventory", Name: "gc_duration_seconds",
		Help:    "Duration of one host inventory GC sweep.",
		Buckets: []float64{.01, .05, .1, .25, .5, 1, 2.5, 5, 10, 30, 60},
	})
	inventoryGCDeleted = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: namespace, Subsystem: "inventory", Name: "gc_deleted_total",
		Help: "Rows the inventory GC deleted, by reason (retention, per_host_cap, unused).",
	}, []string{"reason"})
)

func inventoryCollectors() []prometheus.Collector {
	return []prometheus.Collector{inventoryRows, inventoryBytes, inventoryGCDuration, inventoryGCDeleted}
}

func init() {
	for _, r := range []string{"retention", "per_host_cap", "unused"} {
		inventoryGCDeleted.WithLabelValues(r)
	}
}

// InventoryStored records stored row and byte counts for one kind.
// rows < 0 leaves the row gauge alone (for byte-only kinds).
func InventoryStored(kind string, rows, bytes int64) {
	if rows >= 0 {
		inventoryRows.WithLabelValues(kind).Set(float64(rows))
	}
	inventoryBytes.WithLabelValues(kind).Set(float64(bytes))
}

// InventoryGC records one GC sweep's duration.
func InventoryGC(d time.Duration) { inventoryGCDuration.Observe(d.Seconds()) }

// InventoryGCDeleted counts rows the GC deleted for reason.
func InventoryGCDeleted(reason string, n int64) {
	if n > 0 {
		inventoryGCDeleted.WithLabelValues(reason).Add(float64(n))
	}
}
