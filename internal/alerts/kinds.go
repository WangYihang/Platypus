// Package alerts is the alert rules engine (#467, docs/design/alerts.md).
// It compares what the server stores about a host with what it knew
// before, its baseline, and opens an alert for what is new.
package alerts

import (
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Kind is one kind of rule.
type Kind struct {
	// Name is a storage.Alert* constant.
	Name string
	// Reads is the permission to read what the kind looks at. Without it
	// a caller sees neither its rules nor its alerts.
	Reads authz.Action
	// Title, Severity, Enabled and Params are those of the built-in rule.
	// The alerts of finding_new have the severity of their finding.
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
	MinSeverity string `json:"min_severity,omitempty"`
	// OfflineMin is how many minutes a host must be offline.
	OfflineMin int `json:"offline_min,omitempty"`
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
}

// KindOf returns the kind called name, nil when there is none.
func KindOf(name string) *Kind {
	i := slices.IndexFunc(Kinds, func(k Kind) bool { return k.Name == name })
	if i < 0 {
		return nil
	}
	return &Kinds[i]
}

// BuiltinRules are the rules every project has.
func BuiltinRules() []storage.AlertRule {
	out := make([]storage.AlertRule, len(Kinds))
	for i, k := range Kinds {
		params, _ := json.Marshal(k.Params)
		out[i] = storage.AlertRule{
			Kind: k.Name, Name: k.Title, Enabled: k.Enabled, Severity: k.Severity, Params: string(params),
			CooldownSec: int64(defaultCooldown / time.Second),
		}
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
	if err := json.Unmarshal([]byte(r.Params), &p); err != nil {
		return p, fmt.Errorf("alert rule %s: params: %w", r.ID, err)
	}
	return p, nil
}

// rule is a rule with its parameters read.
type rule struct {
	*storage.AlertRule
	Params
}
