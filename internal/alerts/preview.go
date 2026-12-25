package alerts

import (
	"context"
	"slices"
	"time"

	"github.com/WangYihang/Platypus/internal/sentence"
	"github.com/WangYihang/Platypus/internal/storage"
)

const (
	// previewSpan is how far back the preview of what happened goes.
	previewSpan = 7 * 24 * time.Hour
	// previewExamples are shown at most.
	previewExamples = 20
)

// previewEvents is how many login attempts a preview reads at most.
var previewEvents = 200_000

// Preview is what a rule finds in the data that is stored now. What is
// counted depends on the kind: see Found.
type Preview struct {
	// Found counts the alerts a login rule would have opened since
	// FromMs, the services that ran out of memory since then, the hosts that are offline that long now, what is above
	// the limit that long now, the disks that will be full that soon, the findings that are severe enough now, or the SSH keys that are known now. The last
	// two are the baseline: only later ones open alerts.
	Found int `json:"found"`
	// Hosts is how many hosts these are on, HostsInScope how many the rule
	// covers. Both are 0 for script_failed, which is about no host: Found
	// counts the scripts that are not well now.
	Hosts        int `json:"hosts"`
	HostsInScope int `json:"hosts_in_scope"`
	// Examples are up to 20 of them; none for SSH keys.
	Examples []PreviewExample `json:"examples"`
	// FromMs is set for the login kinds and oom_kill.
	FromMs int64 `json:"from_ms,omitempty"`
	// Truncated: there was too much to read, and only HostsChecked hosts
	// were looked at in full.
	Truncated    bool `json:"truncated,omitempty"`
	HostsChecked int  `json:"hosts_checked"`
}

// PreviewExample is one thing a preview found.
type PreviewExample struct {
	HostID   string `json:"host_id"`
	Hostname string `json:"hostname"`
	Title    string `json:"title"`
	Detail   string `json:"detail,omitempty"`
	// Texts are title and detail by code, for the web UI.
	Texts storage.AlertTexts `json:"texts"`
}

func example(hostID, hostname string, title, detail sentence.Text) PreviewExample {
	return PreviewExample{
		HostID: hostID, Hostname: hostname, Title: title.String(), Detail: detail.String(),
		Texts: storage.AlertTexts{Title: title, Detail: detail},
	}
}

// add counts what was found on one host.
func (p *Preview) add(found ...storage.AlertRaise) {
	if len(found) == 0 {
		return
	}
	p.Hosts++
	p.Found += len(found)
	for _, f := range found[:min(len(found), previewExamples-len(p.Examples))] {
		p.Examples = append(p.Examples, example(f.HostID, f.Hostname, f.Texts.Title, f.Texts.Detail))
	}
}

// addAll counts what was found on some hosts. That of a host follows each other.
func (p *Preview) addAll(found []storage.AlertRaise) error {
	for len(found) > 0 {
		n := slices.IndexFunc(found, func(a storage.AlertRaise) bool { return a.HostID != found[0].HostID })
		if n < 0 {
			n = len(found)
		}
		p.add(found[:n]...)
		found = found[n:]
	}
	return nil
}

// PreviewRule runs a rule, which need not be stored, on what is stored.
// Usage is recorded once every usageEvery, 0 for never.
func PreviewRule(ctx context.Context, db *storage.DB, stored storage.AlertRule, now time.Time, usageEvery time.Duration) (*Preview, error) {
	params, err := RuleParams(&stored)
	if err != nil {
		return nil, err
	}
	r := rule{&stored, params}
	out := &Preview{Examples: []PreviewExample{}}
	if out.HostsInScope, err = db.Alerts().CountScope(ctx, storage.AllHosts(), r.ProjectID, r.Scope); err != nil {
		return nil, err
	}
	out.HostsChecked = out.HostsInScope
	return out, previewKind(ctx, db, r, now, usageEvery, out)
}

func previewKind(ctx context.Context, db *storage.DB, r rule, now time.Time, usageEvery time.Duration, out *Preview) (err error) {
	switch r.Kind {
	case storage.AlertSSHKeyAdded:
		out.Found, out.Hosts, err = db.Alerts().CountScopeKeys(ctx, r.ProjectID, r.Scope)
	case storage.AlertFindingNew:
		err = previewFindings(ctx, db, r, out)
	case storage.AlertHostHealth, storage.AlertServiceFailed, storage.AlertBackupProblem:
		err = previewProblems(ctx, db, r, out)
	case storage.AlertVulnerabilityNew:
		err = previewVulnerabilities(ctx, db, r, out)
	case storage.AlertHostOffline:
		err = previewOffline(ctx, db, r, now, out)
	case storage.AlertHostIndirect:
		err = previewIndirect(ctx, db, r, now, out)
	case storage.AlertUsageHigh:
		if usageEvery > 0 {
			err = previewUsage(ctx, usageReader{db: db, now: now, every: usageEvery}, r, out)
		}
	case storage.AlertDiskFilling:
		err = previewFilling(ctx, db, r, now, out)
	case storage.AlertItemNew:
		err = previewChanges(ctx, db, r, now, storage.ChangeAdded, r.Items, out)
	case storage.AlertMachineChanged:
		err = previewChanges(ctx, db, r, now, storage.ChangeChanged, []string{storage.ChangeItemMachine}, out)
	case storage.AlertOomKill:
		err = previewOom(ctx, db, r, now, out)
	case storage.AlertFileChanged:
		err = previewFiles(ctx, db, r, out)
	case storage.AlertScriptFailed:
		err = previewScripts(ctx, db, r, out)
	default:
		err = previewLogins(ctx, db, r, now, out)
	}
	return err
}

// severities are those that a rule with a MinSeverity wants.
func (r rule) severities() []string {
	return slices.DeleteFunc(slices.Clone(Severities), func(s string) bool { return !r.wants(s) })
}

func previewFindings(ctx context.Context, db *storage.DB, r rule, out *Preview) error {
	found, total, hosts, err := db.SecurityScans().FindingsInScope(ctx, r.ProjectID, r.Scope, r.severities(), previewExamples)
	if err != nil {
		return err
	}
	out.Found, out.Hosts = total, hosts
	for _, f := range found {
		out.Examples = append(out.Examples, example(f.HostID, f.Hostname, sentence.Finding(f.FindingID, f.Title), sentence.Of("severity", "%s", "severity", f.Severity)))
	}
	return nil
}

func previewChanges(ctx context.Context, db *storage.DB, r rule, now time.Time, change string, items []string, out *Preview) error {
	from := now.Add(-previewSpan)
	out.FromMs = from.UnixMilli()
	found, total, hosts, err := db.InventoryChanges().ChangedInScope(ctx, r.ProjectID, r.Scope, change, items, from.Unix(), previewExamples)
	if err != nil {
		return err
	}
	out.Found, out.Hosts = total, hosts
	for _, c := range found {
		var e PreviewExample
		if change == storage.ChangeAdded {
			e = example(c.HostID, c.Hostname, nil, itemSeen(&c))
			e.Title = c.Title
		} else {
			e = example(c.HostID, c.Hostname, machineTitle(), machineSeen(&c))
		}
		out.Examples = append(out.Examples, e)
	}
	return nil
}

func previewOffline(ctx context.Context, db *storage.DB, r rule, now time.Time, out *Preview) error {
	before := now.Add(-time.Duration(r.OfflineMin) * time.Minute)
	lost, err := lostBehind(ctx, db, r, now)
	if err != nil {
		return err
	}
	for after := ""; ; {
		hosts, err := db.Alerts().OfflineHosts(ctx, r.AlertRule, time.Time{}, before, after, batch)
		if err != nil || len(hosts) == 0 {
			return err
		}
		for _, h := range hosts {
			if lost.with[h.ID] == "" {
				out.add(r.offline(h, lost.count[h.ID]))
			}
		}
		after = hosts[len(hosts)-1].ID
	}
}

func previewUsage(ctx context.Context, u usageReader, r rule, out *Preview) error {
	return u.found(ctx, r, time.Time{}, nil, out.addAll)
}

func previewLogins(ctx context.Context, db *storage.DB, r rule, now time.Time, out *Preview) error {
	from := now.Add(-previewSpan)
	out.FromMs, out.HostsChecked = from.UnixMilli(), 0
	left := previewEvents
	for after := ""; ; {
		hosts, err := db.Alerts().ScopeHosts(ctx, storage.AllHosts(), r.ProjectID, r.Scope, after, batch)
		if err != nil || len(hosts) == 0 {
			return err
		}
		for _, h := range hosts {
			attempts, err := db.AuthEvents().LoginAttempts(ctx, h.ID, from.Add(-r.window()).UnixMicro(), now.UnixMicro(), left+1)
			if err != nil {
				return err
			}
			in := &input{host: &storage.Host{ID: h.ID, Hostname: h.Name}, now: now}
			look := in.failedLogins
			if r.Kind == storage.AlertLoginAfterFailures {
				look = in.loginsAfterFailures
			}
			out.add(look(r, attempts, from.UnixMicro(), map[string]int64{})...)
			if left -= len(attempts); left < 0 {
				out.Truncated = true
				return nil
			}
			out.HostsChecked++
		}
		after = hosts[len(hosts)-1].ID
	}
}
