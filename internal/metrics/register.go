package metrics

import (
	"context"
	"os"
	"runtime"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"

	"github.com/WangYihang/Platypus/internal/ops"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Deps are the live sources the scrape-time collectors read.
// Every field is optional; a nil source drops its families.
type Deps struct {
	// Version is the server build version (platypus_build_info).
	Version string
	// DB is the server store: pool stats, schema version, enrolled
	// agents and resumable jobs are read from it at scrape time.
	DB *storage.DB
	// DBPath is the SQLite file whose size is reported.
	DBPath string
	// ConnectedAgents returns the number of live agent links.
	ConnectedAgents func() int
	// More are the collectors of an edition.
	More []prometheus.Collector
}

// Register builds a private registry carrying the Go runtime and
// process collectors, every platypus_* family, and the scrape-time
// collectors over deps.
func Register(deps Deps) *prometheus.Registry {
	reg := ops.NewRegistry()
	reg.MustRegister(staticCollectors()...)
	reg.MustRegister(buildInfo(deps.Version))
	reg.MustRegister(deps.More...)
	if deps.ConnectedAgents != nil {
		reg.MustRegister(prometheus.NewGaugeFunc(prometheus.GaugeOpts{
			Namespace: namespace, Name: "agents_connected",
			Help: "Agents with a live link to this server.",
		}, func() float64 { return float64(deps.ConnectedAgents()) }))
	}
	if deps.DB != nil {
		reg.MustRegister(
			&storeCollector{db: deps.DB},
		)
		reg.MustRegister(poolCollectors(deps.DB.PoolStats())...)
	}
	if deps.DBPath != "" {
		reg.MustRegister(&fileSizeCollector{path: deps.DBPath})
	}
	return reg
}

// poolCollectors tell of the write transactions, which have a connection of
// their own with PostgreSQL.
func poolCollectors(s storage.PoolStats) []prometheus.Collector {
	all := []prometheus.Collector{
		collectors.NewDBStatsCollector(s.Connections, namespace),
		prometheus.NewGaugeFunc(prometheus.GaugeOpts{
			Namespace: namespace, Name: "db_writers_waiting",
			Help: "Write transactions that wait to begin: for others of this server, or for the write lock of another server.",
		}, func() float64 { return float64(s.Waiting()) }),
	}
	if s.Writer != nil {
		all = append(all, collectors.NewDBStatsCollector(s.Writer, namespace+"_writer"))
	}
	return all
}

func buildInfo(version string) prometheus.Collector {
	g := prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: namespace, Name: "build_info",
		Help: "Always 1; labels carry the server build version and Go version.",
	}, []string{"version", "go_version"})
	g.WithLabelValues(version, runtime.Version()).Set(1)
	return g
}

// ObserveDBQuery records the latency of one of the server's own
// probe / metrics queries. query is a fixed name.
func ObserveDBQuery(query string, start time.Time) {
	dbQueryDuration.WithLabelValues(query).Observe(time.Since(start).Seconds())
}

// TimedPinger wraps a database ping so readiness probes feed
// platypus_db_query_duration_seconds{query="ping"}.
type TimedPinger struct{ P ops.Pinger }

// PingContext pings and records the latency.
func (t TimedPinger) PingContext(ctx context.Context) error {
	start := time.Now()
	err := t.P.PingContext(ctx)
	ObserveDBQuery("ping", start)
	return err
}

// fileSizeCollector reports the SQLite main file and WAL sizes.
type fileSizeCollector struct{ path string }

var dbFileSizeDesc = prometheus.NewDesc(namespace+"_db_file_size_bytes",
	"Size of the SQLite database files on disk, by file (db, wal).", []string{"file"}, nil)

func (c *fileSizeCollector) Describe(ch chan<- *prometheus.Desc) { ch <- dbFileSizeDesc }

func (c *fileSizeCollector) Collect(ch chan<- prometheus.Metric) {
	for file, path := range map[string]string{"db": c.path, "wal": c.path + "-wal"} {
		st, err := os.Stat(path)
		if err != nil {
			continue
		}
		ch <- prometheus.MustNewConstMetric(dbFileSizeDesc, prometheus.GaugeValue, float64(st.Size()), file)
	}
}
