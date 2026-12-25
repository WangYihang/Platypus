// Package alerts is the alert rules engine (docs/design/alerts.md).
// It compares what the server stores about a host with what it knew
// before, its baseline, and opens an alert for what is new.
package alerts

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/hostmetrics"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Kind is one kind of rule.
type Kind struct {
	// Name is a storage.Alert* constant.
	Name string
	// Reads is the permission to read what the kind looks at. Without it
	// a caller sees neither its rules nor its alerts.
	Reads authz.Action
	// NoHost: its alerts are about no host, so its rules cover no hosts either.
	NoHost bool
	// Title, Severity, Enabled and Params are those of the built-in rule.
	// The alerts of a kind with a MinSeverity have that of their finding.
	Title    string
	Severity string
	Enabled  bool
	Params   Params
}

// Params are the parameters of a rule; each kind uses some of them.
type Params struct {
	// Failures within WindowMin minutes, for the login kinds.
	Failures  int `json:"failures,omitempty"`
	WindowMin int `json:"window_min,omitempty"`
	// MinSeverity is the least severity of a finding.
	MinSeverity string `json:"min_severity,omitempty" enums:"critical,high,medium,low,info"`
	// OfflineMin is how many minutes a host must be offline.
	OfflineMin int `json:"offline_min,omitempty"`
	// Metric (one of Metrics) at LimitPercent or more for HighMin minutes.
	Metric       string `json:"metric,omitempty" enums:"disk,memory,cpu,memory_pressure"`
	LimitPercent int    `json:"limit_percent,omitempty"`
	HighMin      int    `json:"high_min,omitempty"`
	// WithinDays is how many days ahead a disk must be full.
	WithinDays int `json:"within_days,omitempty"`
	// Items are the types of what is new, of Items.
	Items []string `json:"items,omitempty" enums:"entry,container,port,program"`
}

// JSON is p as storage.AlertRule has it.
func (p Params) JSON() string {
	b, _ := json.Marshal(p)
	return string(b)
}

func (p Params) window() time.Duration { return time.Duration(p.WindowMin) * time.Minute }

// defaultCooldown is how long after it finished an alert opens again
// instead of a new one.
const defaultCooldown = time.Hour

// Kinds are the kinds of rules, in the order of the built-in ones.
var Kinds = []Kind{
	{
		Name: storage.AlertSSHKeyAdded, Reads: authz.InventoryRead,
		Title: "New SSH key", Severity: storage.SeverityHigh, Enabled: true,
	},
	{
		Name: storage.AlertLoginAfterFailures, Reads: authz.InventoryHistory,
		Title: "Login after failed attempts", Severity: storage.SeverityCritical, Enabled: true,
		Params: Params{Failures: 10, WindowMin: 60},
	},
	{
		Name: storage.AlertFindingNew, Reads: authz.HostsRead,
		Title: "New security finding", Severity: storage.SeverityHigh, Enabled: true,
		Params: Params{MinSeverity: storage.SeverityHigh},
	},
	{
		Name: storage.AlertLoginFailures, Reads: authz.InventoryHistory,
		Title: "Many failed logins", Severity: storage.SeverityMedium,
		Params: Params{Failures: 50, WindowMin: 10},
	},
	{
		Name: storage.AlertHostOffline, Reads: authz.HostsRead,
		Title: "Host offline", Severity: storage.SeverityMedium,
		Params: Params{OfflineMin: 15},
	},
	{
		Name: storage.AlertHostIndirect, Reads: authz.HostsRead,
		Title: "Host connected through another", Severity: storage.SeverityLow,
	},
	{
		Name: storage.AlertUsageHigh, Reads: authz.HostsRead,
		// It was off before v2.3.0, and stays so in the projects of that time.
		Title: "High usage", Severity: storage.SeverityMedium, Enabled: true,
		Params: Params{Metric: MetricDisk, LimitPercent: 90, HighMin: 15},
	},
	{
		Name: storage.AlertDiskFilling, Reads: authz.HostsRead,
		Title: "Disk filling up", Severity: storage.SeverityMedium, Enabled: true,
		Params: Params{WithinDays: 7},
	},
	{
		Name: storage.AlertHostHealth, Reads: authz.InventoryRead,
		Title: "Host health", Severity: storage.SeverityHigh, Enabled: true,
		Params: Params{MinSeverity: storage.SeverityHigh},
	},
	{
		Name: storage.AlertServiceFailed, Reads: authz.InventoryRead,
		Title: "Failed service", Severity: storage.SeverityHigh, Enabled: true,
		// One that keeps restarting is medium.
		Params: Params{MinSeverity: storage.SeverityMedium},
	},
	{
		Name: storage.AlertBackupProblem, Reads: authz.InventoryRead,
		Title: "Backup problem", Severity: storage.SeverityHigh, Enabled: true,
		// One that is much smaller than before is medium.
		Params: Params{MinSeverity: storage.SeverityMedium},
	},
	{
		Name: storage.AlertVulnerabilityNew, Reads: authz.InventoryRead,
		Title: "New vulnerability", Severity: storage.SeverityHigh, Enabled: true,
		Params: Params{MinSeverity: storage.SeverityHigh},
	},
	{
		Name: storage.AlertOomKill, Reads: authz.HostsRead,
		Title: "Out of memory", Severity: storage.SeverityMedium,
		Enabled: true,
	},
	{
		Name: storage.AlertItemNew, Reads: authz.InventoryRead,
		Title: "New on a host", Severity: storage.SeverityMedium,
		// Programs are new after every update.
		Params: Params{Items: Items[:3]},
	},
	{
		Name: storage.AlertFileChanged, Reads: authz.InventoryRead,
		Title: "Watched file changed", Severity: storage.SeverityHigh, Enabled: true,
		Params: Params{MinSeverity: storage.SeverityHigh},
	},
	{
		Name: storage.AlertMachineChanged, Reads: authz.InventoryRead,
		Title: "Different machine", Severity: storage.SeverityMedium,
	},
	{
		Name: storage.AlertScriptFailed, Reads: authz.HostsExec, NoHost: true,
		Title: "Scheduled script failed", Severity: storage.SeverityMedium, Enabled: true,
	},
}

// KindOf returns the kind called name, nil when there is none.
func KindOf(name string) *Kind {
	i := slices.IndexFunc(Kinds, func(k Kind) bool { return k.Name == name })
	if i < 0 {
		return nil
	}
	return &Kinds[i]
}

// DefaultName says whether name is the one that kind gives a rule.
func DefaultName(kind, name string) bool {
	k := KindOf(kind)
	return k != nil && k.Title == name
}

// BuiltinRules are the rules every project has.
func BuiltinRules() []storage.AlertRule {
	out := make([]storage.AlertRule, len(Kinds))
	for i, k := range Kinds {
		out[i] = NewRule("", &k, k.Params, storage.AlertScope{})
	}
	return out
}

// RuleParams reads the parameters of r; what it does not set is as in the
// built-in rule of its kind.
func RuleParams(r *storage.AlertRule) (Params, error) {
	k := KindOf(r.Kind)
	if k == nil {
		return Params{}, fmt.Errorf("alert rule %s: unknown kind %q", r.ID, r.Kind)
	}
	p := k.Params
	p.Items = slices.Clone(p.Items) // Unmarshal writes into it
	if err := json.Unmarshal([]byte(r.Params), &p); err != nil {
		return p, fmt.Errorf("alert rule %s: params: %w", r.ID, err)
	}
	return p, nil
}

// paramRange bounds a number of minutes or failures.
type paramRange struct{ min, max int }

var (
	failuresRange = paramRange{1, 10_000}
	windowRange   = paramRange{1, 24 * 60}
	// An agent reports every few seconds, and a host seen within the
	// last minute is online.
	offlineRange = paramRange{2, 30 * 24 * 60}
	percentRange = paramRange{5, 100}
	withinRange  = paramRange{1, hostmetrics.ForecastWithin}
)

// orDefault is value, or def when it is 0, if the kind has the parameter
// and it is in range.
func (r paramRange) orDefault(name string, value, def int) (int, error) {
	switch {
	case value == 0:
		return def, nil
	case def == 0:
		return 0, fmt.Errorf("this kind of rule has no %s", name)
	case value < r.min || value > r.max:
		return 0, fmt.Errorf("%s must be %d to %d", name, r.min, r.max)
	}
	return value, nil
}

// Check returns p for a rule of kind k, with the built-in rule's value
// for what is not set. The error is for the user.
func (k *Kind) Check(p Params) (Params, error) {
	var err [9]error
	limit, high := k.usageLimit(p.Metric)
	p.Failures, err[0] = failuresRange.orDefault("failures", p.Failures, k.Params.Failures)
	p.WindowMin, err[1] = windowRange.orDefault("window_min", p.WindowMin, k.Params.WindowMin)
	p.OfflineMin, err[2] = offlineRange.orDefault("offline_min", p.OfflineMin, k.Params.OfflineMin)
	p.LimitPercent, err[4] = percentRange.orDefault("limit_percent", p.LimitPercent, limit)
	p.HighMin, err[5] = windowRange.orDefault("high_min", p.HighMin, high)
	p.Metric, err[6] = k.checkMetric(p.Metric)
	p.Items, err[7] = k.checkItems(p.Items)
	p.WithinDays, err[8] = withinRange.orDefault("within_days", p.WithinDays, k.Params.WithinDays)
	switch {
	case p.MinSeverity == "":
		p.MinSeverity = k.Params.MinSeverity
	case k.Params.MinSeverity == "":
		err[3] = errors.New("this kind of rule has no min_severity")
	case !slices.Contains(Severities, p.MinSeverity):
		err[3] = fmt.Errorf("min_severity %q is not one of %s", p.MinSeverity, strings.Join(Severities, ", "))
	}
	return p, errors.Join(err[:]...)
}

// Severities are the severities of alerts, the worst first.
var Severities = []string{
	storage.SeverityCritical, storage.SeverityHigh, storage.SeverityMedium, storage.SeverityLow, storage.SeverityInfo,
}

// NewRule is a rule of the project that is not stored yet. p is what
// Check returned.
func NewRule(projectID string, k *Kind, p Params, scope storage.AlertScope) storage.AlertRule {
	return storage.AlertRule{
		ProjectID: projectID, Kind: k.Name, Name: k.Title, Enabled: k.Enabled, Severity: k.Severity,
		Params: p.JSON(), Scope: scope, CooldownSec: int64(defaultCooldown / time.Second),
	}
}

// rule is a rule with its parameters read.
type rule struct {
	*storage.AlertRule
	Params
}
