package operations

import (
	"context"
	"math"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/hostmetrics"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
)

// metricsPoints bounds the points of one answer.
var metricsPoints = pageBounds{def: 500, max: 2000}

// HostMetricsRequest asks for what a host used over time.
type HostMetricsRequest struct {
	HostTarget
	Since int64 `json:"since,omitempty" jsonschema:"Unix time the series begins at. Default: an hour before until."`
	Until int64 `json:"until,omitempty" jsonschema:"Unix time the series ends at. Default: now."`
	Max   int   `json:"max,omitempty" jsonschema:"Points at most, default 500, up to 2000. A longer time gets longer steps."`
}

func (r *HostMetricsRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// HostMetrics is the usage of a host in steps of StepSeconds.
type HostMetrics struct {
	HostID      string `json:"host_id"`
	Since       int64  `json:"since"`
	Until       int64  `json:"until"`
	StepSeconds int64  `json:"step_seconds" jsonschema:"Time one point stands for. Points further apart have a gap between them: nothing was recorded."`
	// Supported: the host's agent can measure. Recording: it is asked to.
	Supported bool               `json:"supported" jsonschema:"False when the agent is too old to measure usage."`
	Recording bool               `json:"recording" jsonschema:"False when recording usage is switched off for the host."`
	Points    []HostMetricsPoint `json:"points"`
	OomKills  []OomKill          `json:"oom_kills" jsonschema:"Processes the kernel ended for lack of memory, the newest first, at most 100."`
	// DiskForecasts is about now, whatever since and until are.
	DiskForecasts []DiskForecast `json:"disk_forecasts" jsonschema:"The disks that will be full within 14 days, the first to be full first. Most disks have no estimate: they need 17 days of steady growth."`
}

// HostMetricsPoint is one step. What the host did not report is absent.
type HostMetricsPoint struct {
	At       int64         `json:"at" jsonschema:"Unix time the step begins at."`
	CPU      *MetricsValue `json:"cpu,omitempty" jsonschema:"Percent of all processors together."`
	Memory   *MetricsValue `json:"memory,omitempty" jsonschema:"Percent used."`
	Swap     *MetricsValue `json:"swap,omitempty" jsonschema:"Percent used; absent without swap."`
	Load     *MetricsValue `json:"load,omitempty" jsonschema:"Load average over 1 minute; absent on Windows."`
	Receive  *MetricsValue `json:"receive,omitempty" jsonschema:"Bytes a second received by all network cards."`
	Transmit *MetricsValue `json:"transmit,omitempty" jsonschema:"Bytes a second sent by all network cards."`
	// Disks is how full each file system was at most.
	Disks map[string]float64 `json:"disks,omitempty" jsonschema:"Percent used at most, by mount point."`
	// The pressures are absent when the kernel does not report them.
	CPUPressure    *MetricsValue `json:"cpu_pressure,omitempty" jsonschema:"Percent of the time in which something waited for a processor. Linux only."`
	MemoryPressure *MetricsValue `json:"memory_pressure,omitempty" jsonschema:"Percent of the time in which something waited for memory. Linux only."`
	IOPressure     *MetricsValue `json:"io_pressure,omitempty" jsonschema:"Percent of the time in which something waited for a disk. Linux only."`
	// Services is absent unless the host was busy, and for longer ranges.
	Services []ServiceUsage `json:"services,omitempty" jsonschema:"What used most of the CPU or memory. Only when the host was busy, and in ranges of up to 48 hours."`
}

// MetricsValue is the average and the maximum over a step.
type MetricsValue struct {
	Avg float64 `json:"avg"`
	Max float64 `json:"max"`
}

func (s *Service) registerHostMetrics() {
	s.HostMetrics = define(s, Spec{
		Name: "host_metrics", Action: authz.HostsRead, Reach: ReachHost,
		Audit: &AuditSpec{Category: storage.CategoryAgent, Action: "host.metrics.view", Reads: true, Target: TargetHost},
	}, s.hostMetrics)
}

// minuteWindow is the longest time read from the minutes; a longer one
// has more of them than a chart shows.
const minuteWindow = 48 * time.Hour

func (s *Service) hostMetrics(ctx context.Context, c *Call, req *HostMetricsRequest) (*HostMetrics, error) {
	now := s.now()
	until := now
	if req.Until != 0 {
		until = time.Unix(req.Until, 0)
	}
	since := until.Add(-time.Hour)
	if req.Since != 0 {
		since = time.Unix(req.Since, 0)
	}
	if !since.Before(until) || req.Since < 0 {
		return nil, Errorf(apierror.CodeInvalidArgument, "since must be before until")
	}
	every, err := s.metricsInterval(ctx, c.Host)
	if err != nil {
		return nil, err
	}
	table := storage.UsageHours
	if until.Sub(since) <= minuteWindow && s.hasMinutes(now, since) {
		table = storage.UsageMinutes
	}
	step := metricsStep(until.Sub(since), max(table.Step, every), boundedLimit(req.Max, metricsPoints))
	rows, err := s.db.HostUsage().List(ctx, table, c.Host.ID, since.Truncate(step), until)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load host metrics", Err: err}
	}
	kills, err := s.oomKills(ctx, c.Host.ID, since, until)
	if err != nil {
		return nil, err
	}
	forecasts, err := s.diskForecasts(ctx, c.Host.ID, now)
	if err != nil {
		return nil, err
	}
	out := &HostMetrics{
		HostID: c.Host.ID, Since: since.Unix(), Until: until.Unix(), StepSeconds: int64(step / time.Second),
		Supported: plugincompat.Resolve(c.Host.AgentSupport).HasFeature(plugincompat.FeatureHostMetrics),
		Recording: every > 0, Points: []HostMetricsPoint{}, OomKills: kills, DiskForecasts: forecasts,
	}
	for _, u := range storage.CondenseUsage(rows, step) {
		out.Points = append(out.Points, metricsPoint(u))
	}
	return out, nil
}

// metricsInterval is how often the host's usage is recorded, 0 for never.
func (s *Service) metricsInterval(ctx context.Context, host *storage.Host) (time.Duration, error) {
	policy, err := s.db.InventoryPolicies().Effective(ctx, host.ProjectID, host.ID)
	if err != nil {
		return 0, &Error{Kind: apierror.CodeInternal, Msg: "load inventory policy", Err: err}
	}
	return hostmetrics.Interval(policy, s.metricsEvery()), nil
}

// metricsEvery is the interval the settings ask for.
func (s *Service) metricsEvery() time.Duration {
	if s.settings == nil {
		return storage.UsageMinutes.Step
	}
	return s.settings.MetricsInterval()
}

// HostUsageNow is what a host used in the last minute recorded.
type HostUsageNow struct {
	At     int64    `json:"at" jsonschema:"Unix time of that minute."`
	CPU    *float64 `json:"cpu,omitempty" jsonschema:"Percent of all processors together."`
	Memory *float64 `json:"memory,omitempty" jsonschema:"Percent used."`
	Disk   *float64 `json:"disk,omitempty" jsonschema:"Percent used of the fullest file system."`
	Mount  string   `json:"disk_mount,omitempty" jsonschema:"Mount point of the fullest file system. Untrusted text from the host."`
}

// currentUsage is the last usage of hosts, by host id. A host whose last
// record is older than two intervals and a minute has none, rather than an
// old one shown as current.
func (s *Service) currentUsage(ctx context.Context, hostIDs []string, now time.Time) (map[string]*HostUsageNow, error) {
	last, err := s.db.HostUsage().Latest(ctx, hostIDs, now.Add(-2*s.metricsEvery()-time.Minute))
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "load host usage", Err: err}
	}
	out := make(map[string]*HostUsageNow, len(last))
	for id, u := range last {
		out[id] = usageNow(u)
	}
	return out, nil
}

func usageNow(u storage.HostUsage) *HostUsageNow {
	out := &HostUsageNow{At: u.At.Unix()}
	if v := u.Values[storage.UsageCPU]; v != nil {
		out.CPU = &v.Avg
	}
	if v := u.Values[storage.UsageMemory]; v != nil {
		out.Memory = &v.Avg
	}
	for mount, used := range u.Disks {
		if out.Disk == nil || used > *out.Disk || used == *out.Disk && mount < out.Mount {
			out.Disk, out.Mount = &used, mount
		}
	}
	return out
}

// hasMinutes reports whether the minutes since then are still kept.
func (s *Service) hasMinutes(now, since time.Time) bool {
	if s.settings == nil {
		return true
	}
	days := s.settings.MetricsMinutesRetentionDays()
	return days <= 0 || !since.Before(now.AddDate(0, 0, -days))
}

// metricsSteps are the times a point may stand for. Each is a multiple of
// a minute, and from an hour on of an hour.
var metricsSteps = []time.Duration{
	time.Minute, 2 * time.Minute, 5 * time.Minute, 10 * time.Minute, 15 * time.Minute, 30 * time.Minute,
	time.Hour, 2 * time.Hour, 3 * time.Hour, 6 * time.Hour, 12 * time.Hour, 24 * time.Hour,
}

// metricsStep is the shortest step of at least shortest with which window
// has at most points steps.
func metricsStep(window, shortest time.Duration, points int) time.Duration {
	// One more: the first and the last step may both be cut.
	fits := func(step time.Duration) bool { return step >= shortest && int(window/step)+1 <= points }
	for _, step := range metricsSteps {
		if fits(step) {
			return step
		}
	}
	const day = 24 * time.Hour
	return day * (window/day/time.Duration(max(points-1, 1)) + 1)
}

func metricsPoint(u storage.HostUsage) HostMetricsPoint {
	value := func(kind storage.UsageKind) *MetricsValue {
		v := u.Values[kind]
		if v == nil {
			return nil
		}
		return &MetricsValue{Avg: math.Round(v.Avg*100) / 100, Max: v.Max}
	}
	return HostMetricsPoint{
		At: u.At.Unix(), CPU: value(storage.UsageCPU), Memory: value(storage.UsageMemory), Swap: value(storage.UsageSwap),
		Load: value(storage.UsageLoad), Receive: value(storage.UsageReceive), Transmit: value(storage.UsageTransmit),
		Disks: u.Disks, CPUPressure: value(storage.UsageCPUPressure), MemoryPressure: value(storage.UsageMemoryPressure),
		IOPressure: value(storage.UsageIOPressure), Services: servicesView(u.Services),
	}
}
