package metrics

import (
	"context"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/storage"
)

// storeScrapeTimeout bounds the scrape-time store queries.
const storeScrapeTimeout = 2 * time.Second

// maxLabelValues caps the distinct os and agent_version values of
// platypus_agents_enrolled; the least common fold into "other".
const maxLabelValues = 16

// labelValuePattern admits short, plain os / version strings.
var labelValuePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._+-]{0,47}$`)

// resumableStates is the fixed state set of platypus_resumable_jobs.
var resumableStates = []string{
	storage.ResumableStateRunning, storage.ResumableStatePaused, storage.ResumableStateDone,
	storage.ResumableStateFailed, storage.ResumableStateCancelled,
}

var (
	schemaVersionDesc = prometheus.NewDesc(namespace+"_db_schema_version",
		"Schema migration version the database is at.", nil, nil)
	enrolledDesc = prometheus.NewDesc(namespace+"_agents_enrolled",
		"Enrolled (non-archived) agents by operating system and agent build version.",
		[]string{"os", "agent_version"}, nil)
	jobsDesc = prometheus.NewDesc(namespace+"_resumable_jobs",
		"Resumable plugin jobs by state.", []string{"state"}, nil)
	lastBackupDesc = prometheus.NewDesc(namespace+"_last_backup_timestamp_seconds",
		"When platypus-server backup last wrote an encrypted backup. Absent before the first one.", nil, nil)
)

// storeCollector reads gauges from the store at scrape time. A failed
// query drops its family from that scrape (and logs at debug) rather
// than failing the whole scrape.
type storeCollector struct{ db *storage.DB }

func (c *storeCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- schemaVersionDesc
	ch <- enrolledDesc
	ch <- jobsDesc
	ch <- lastBackupDesc
}

func (c *storeCollector) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), storeScrapeTimeout)
	defer cancel()
	c.collectSchema(ctx, ch)
	c.collectEnrolled(ctx, ch)
	c.collectJobs(ctx, ch)
	c.collectBackup(ctx, ch)
}

func (c *storeCollector) collectBackup(ctx context.Context, ch chan<- prometheus.Metric) {
	start := time.Now()
	var last storage.LastBackup
	ok, err := c.db.State(ctx, storage.StateLastBackup, &last)
	ObserveDBQuery("last_backup", start)
	if err != nil {
		log.L.Debug("metrics.last_backup_failed", "error", err.Error())
		return
	}
	if ok {
		ch <- prometheus.MustNewConstMetric(lastBackupDesc, prometheus.GaugeValue, float64(last.At.Unix()))
	}
}

func (c *storeCollector) collectSchema(ctx context.Context, ch chan<- prometheus.Metric) {
	start := time.Now()
	v, err := c.db.SchemaVersion(ctx)
	ObserveDBQuery("schema_version", start)
	if err != nil {
		log.L.Debug("metrics.schema_version_failed", "error", err.Error())
		return
	}
	ch <- prometheus.MustNewConstMetric(schemaVersionDesc, prometheus.GaugeValue, float64(v))
}

func (c *storeCollector) collectEnrolled(ctx context.Context, ch chan<- prometheus.Metric) {
	start := time.Now()
	rows, err := c.db.EnrolledAgentsByOSVersion(ctx)
	ObserveDBQuery("agents_enrolled", start)
	if err != nil {
		log.L.Debug("metrics.agents_enrolled_failed", "error", err.Error())
		return
	}
	for k, n := range boundEnrolled(rows) {
		ch <- prometheus.MustNewConstMetric(enrolledDesc, prometheus.GaugeValue, float64(n), k[0], k[1])
	}
}

func (c *storeCollector) collectJobs(ctx context.Context, ch chan<- prometheus.Metric) {
	start := time.Now()
	rows, err := c.db.ResumableJobsByState(ctx)
	ObserveDBQuery("resumable_jobs", start)
	if err != nil {
		log.L.Debug("metrics.resumable_jobs_failed", "error", err.Error())
		return
	}
	counts := make(map[string]int64, len(resumableStates)+1)
	for _, s := range resumableStates {
		counts[s] = 0
	}
	for _, r := range rows {
		state := r.Labels[0]
		if _, ok := counts[state]; !ok {
			state = labelOther
		}
		counts[state] += r.Count
	}
	for s, n := range counts {
		ch <- prometheus.MustNewConstMetric(jobsDesc, prometheus.GaugeValue, float64(n), s)
	}
}

// boundEnrolled folds (os, version) counts onto bounded label values:
// each value is normalised, and only the maxLabelValues most common
// of each dimension keep their own label.
func boundEnrolled(rows []storage.LabelCount) map[[2]string]int64 {
	norm := make([]storage.LabelCount, len(rows))
	osTotals, verTotals := map[string]int64{}, map[string]int64{}
	for i, r := range rows {
		o, v := normaliseLabel(r.Labels[0]), normaliseLabel(r.Labels[1])
		norm[i] = storage.LabelCount{Labels: []string{o, v}, Count: r.Count}
		osTotals[o] += r.Count
		verTotals[v] += r.Count
	}
	keepOS, keepVer := topN(osTotals, maxLabelValues), topN(verTotals, maxLabelValues)
	out := map[[2]string]int64{}
	for _, r := range norm {
		k := [2]string{keepOr(keepOS, r.Labels[0]), keepOr(keepVer, r.Labels[1])}
		out[k] += r.Count
	}
	return out
}

func normaliseLabel(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if !labelValuePattern.MatchString(s) {
		return labelOther
	}
	return s
}

func keepOr(keep map[string]bool, v string) string {
	if keep[v] {
		return v
	}
	return labelOther
}

// topN returns the n keys with the highest totals (ties by name).
func topN(totals map[string]int64, n int) map[string]bool {
	keys := make([]string, 0, len(totals))
	for k := range totals {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if totals[keys[i]] != totals[keys[j]] {
			return totals[keys[i]] > totals[keys[j]]
		}
		return keys[i] < keys[j]
	})
	keep := make(map[string]bool, n)
	for i := 0; i < len(keys) && i < n; i++ {
		keep[keys[i]] = true
	}
	return keep
}
