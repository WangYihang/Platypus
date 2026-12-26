package inspections

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/hostfacts/networksecurity"
	"github.com/WangYihang/Platypus/internal/hostfacts/packageaudit"
	"github.com/WangYihang/Platypus/internal/inventory"
	"github.com/WangYihang/Platypus/internal/logfwd"
	"github.com/WangYihang/Platypus/internal/sentence"
	"github.com/WangYihang/Platypus/internal/storage"
)

// maxFindings is how many findings a result keeps; it counts all.
const maxFindings = 5

// maxText is how much of a reason or of the title of a finding is kept: a
// run has them of every host, and hosts choose some of them.
const maxText = 500

func cut(s string) string {
	if short, more := logfwd.Truncate(s, maxText); more {
		return short + "..."
	}
	return s
}

// judge judges the hosts of one run.
type judge struct {
	run      *storage.InspectionRun
	policies storage.InventoryPolicies
	now      time.Time
}

// needs is the data that the checks of the run read.
func (j *judge) needs() storage.InspectionNeeds {
	n := storage.InspectionNeeds{Items: map[string]string{}}
	for _, p := range j.run.Checks {
		c := CheckOf(p.Check)
		if c == nil {
			continue
		}
		if c.items != "" {
			n.Items[c.items] = c.Kind
		}
		switch {
		case c.Kind == storage.PolicyKindMetrics:
			n.UsageSince = j.now.Add(-maxAge(p))
		case !slices.Contains(n.Kinds, c.Kind):
			n.Kinds = append(n.Kinds, c.Kind)
		}
	}
	return n
}

func maxAge(p storage.InspectionCheck) time.Duration {
	return time.Duration(p.MaxAgeHours) * time.Hour
}

func (j *judge) host(h *storage.InspectedHost) storage.InspectionHost {
	out := storage.InspectionHost{HostID: h.ID, Hostname: h.Hostname, Collected: map[string]int64{}}
	policy := j.policies.Effective(j.run.ProjectID, h.ID)
	for _, p := range j.run.Checks {
		c := CheckOf(p.Check)
		if c == nil {
			// Another server, newer than this one, stored it.
			out.Results = append(out.Results, unknown(p.Check, sentence.Of("check_unknown", "This server does not know the check.")))
			continue
		}
		at := collectedAt(c.Kind, h)
		if at > 0 {
			out.Collected[c.Kind] = at
		}
		r := j.check(c, p, h, policy, at)
		r.Check, r.Reason, r.ReasonText = p.Check, cut(r.Reason), r.ReasonText.Cut(cut)
		for i := range r.Findings {
			f := &r.Findings[i]
			f.ID, f.Title, f.TitleText = cut(f.ID), cut(f.Title), f.TitleText.Cut(cut)
		}
		out.Results = append(out.Results, r)
	}
	return out
}

func unknown(check string, reason sentence.Text) storage.InspectionResult {
	return storage.InspectionResult{Check: check, Result: storage.InspectionUnknown, Reason: reason.String(), ReasonText: reason}
}

func collectedAt(kind string, h *storage.InspectedHost) int64 {
	if kind == storage.PolicyKindMetrics {
		if h.Usage == nil {
			return 0
		}
		return h.Usage.At.Unix()
	}
	if k := h.Kinds[kind]; k != nil {
		return k.CollectedAtUnix
	}
	return 0
}

// check judges h. What was found fails also when the data is old or
// incomplete; what was not found then says nothing.
func (j *judge) check(c *Check, p storage.InspectionCheck, h *storage.InspectedHost, policy *storage.InventoryPolicy, at int64) storage.InspectionResult {
	metrics := c.Kind == storage.PolicyKindMetrics
	if !metrics && !inventory.Collects(c.Kind, h.OS) {
		reason := sentence.Of("os_not_collected", "Not collected on this operating system.")
		return storage.InspectionResult{Result: storage.InspectionNotApplicable, Reason: reason.String(), ReasonText: reason}
	}
	var off sentence.Text
	if !policy.AutoCollects(c.Kind) {
		off = sentence.Of("collection_off", "Automatic collection is switched off for this host.")
	}
	if at == 0 {
		return unknown(p.Check, neverCollected(h.Kinds[c.Kind], metrics, p).And(off))
	}
	var doubt sentence.Text
	if c.ID == ChangedFiles {
		doubt = j.filesDoubt(h.Items[c.items], p)
	} else {
		doubt = j.doubt(h.Kinds[c.Kind], p, at, off)
	}
	if doubt == nil && c.ID == Updates {
		doubt = updatesDoubt(h.Items[c.items])
	}
	found, fails, err := c.find(p, h)
	if err != nil {
		return unknown(p.Check, sentence.Of("error", "%s", "error", err))
	}
	r := storage.InspectionResult{Result: storage.InspectionPassed, Reason: doubt.String(), ReasonText: doubt, Findings: found[:min(len(found), maxFindings)], Total: len(found)}
	switch {
	case fails:
		r.Result = storage.InspectionFailed
	case doubt != nil:
		r.Result = storage.InspectionUnknown
	case len(found) > 0:
		r.Result = storage.InspectionWarning
	}
	return r
}

func neverCollected(k *storage.InspectedKind, metrics bool, p storage.InspectionCheck) sentence.Text {
	switch {
	case metrics:
		return sentence.Of("no_usage", "No usage was recorded in the last %d hours.", "hours", p.MaxAgeHours)
	case k != nil && k.LastError != "":
		return sentence.Of("never_collected_why", "Never collected: %s", "error", k.LastError)
	}
	return sentence.Of("never_collected", "Never collected.")
}

// doubt says why data that was collected at may not tell everything, nil when
// it does.
func (j *judge) doubt(k *storage.InspectedKind, p storage.InspectionCheck, at int64, off sentence.Text) sentence.Text {
	if age := j.now.Sub(time.Unix(at, 0)); age > maxAge(p) {
		why := sentence.Of("too_old", "Collected %d hours ago, the check allows %d.", "hours", int(age.Hours()), "limit", p.MaxAgeHours)
		if k != nil && k.LastError != "" {
			why = why.And(sentence.Of("last_attempt", "Last attempt: %s", "error", k.LastError))
		}
		return why.And(off)
	}
	if k != nil && k.Incomplete {
		if k.Reason == "" {
			return sentence.Of("incomplete", "The last collection was incomplete")
		}
		return sentence.Of("incomplete_why", "The last collection was incomplete: %s", "reason", k.Reason)
	}
	return nil
}

// updatesDoubt says why no finding about security updates does not mean that
// there are none, nil when it does.
func updatesDoubt(items []json.RawMessage) sentence.Text {
	if len(items) == 0 {
		return sentence.Of("updates_missing", "There is no data on the number of updates.")
	}
	var it packageaudit.Item
	if err := json.Unmarshal(items[0], &it); err != nil || it.Updates == nil {
		return sentence.Of("updates_unread", "The stored numbers of updates cannot be read.")
	}
	switch u := it.Updates; {
	case u.SecurityTotal == nil:
		if why := cmp.Or(u.SecurityReason, u.Unknown); why != "" {
			return sentence.Of("updates_kind_unknown_why", "It is not known which updates fix a security flaw: %s", "reason", why)
		}
		return sentence.Of("updates_kind_unknown", "It is not known which updates fix a security flaw")
	case u.NotMarked > 0:
		return sentence.Of("updates_not_marked", "Of %d pending updates it is not known whether they fix a security flaw.", "count", u.NotMarked)
	case u.RefreshedUnix == 0:
		return sentence.Of("updates_when_unknown", "It is not known when the host last looked for updates.")
	}
	return nil
}

// filesDoubt says why no finding about changed files does not mean that there
// are none, nil when it does. Collections do not check the files, so how old or
// complete the last one is does not matter.
func (j *judge) filesDoubt(items []json.RawMessage, p storage.InspectionCheck) sentence.Text {
	if len(items) == 0 {
		return sentence.Of("files_never_checked", "Nobody has asked for a check of the files yet.")
	}
	var it packageaudit.Item
	if err := json.Unmarshal(items[0], &it); err != nil || it.FileCheck == nil {
		return sentence.Of("files_unread", "The stored check of the files cannot be read.")
	}
	if age := j.now.Sub(time.Unix(it.FileCheck.CheckedUnix, 0)); age > maxAge(p) {
		return sentence.Of("files_too_old", "The files were checked %d hours ago, the check allows %d.", "hours", int(age.Hours()), "limit", p.MaxAgeHours)
	}
	if n := it.FileCheck.NotRead; n > 0 {
		return sentence.Of("files_not_read", "Programs or libraries that the agent could not read: %d.", "count", n)
	}
	return nil
}

// find returns what the check is about on h, the worst first, and whether
// that is enough to fail.
func (c *Check) find(p storage.InspectionCheck, h *storage.InspectedHost) (found []storage.InspectionFinding, fails bool, err error) {
	switch c.ID {
	case AllowedPorts:
		found, err = otherPorts(p, h.Items[c.items])
		return found, len(found) > 0, err
	case Disk:
		found = fullDisks(p, h.Usage.Disks)
		return found, len(found) > 0, nil
	}
	for _, f := range h.Findings[c.Kind] {
		if c.covers(f.ID) {
			found = append(found, f)
			fails = fails || storage.CompareSeverity(f.Severity, p.Severity) >= 0
		}
	}
	return found, fails, nil
}

// otherPorts are the listeners another host can reach whose port is not
// allowed, each port and protocol once.
func otherPorts(p storage.InspectionCheck, listeners []json.RawMessage) ([]storage.InspectionFinding, error) {
	allowed, err := parsePorts(p.Ports)
	if err != nil {
		return nil, err
	}
	var found []storage.InspectionFinding
	seen := map[string]bool{}
	for _, raw := range listeners {
		var it networksecurity.Item
		if err := json.Unmarshal(raw, &it); err != nil || it.Listener == nil {
			return nil, fmt.Errorf("the stored listeners cannot be read")
		}
		l := it.Listener
		proto := strings.TrimSuffix(l.Proto, "6")
		id := fmt.Sprintf("%d/%s", l.Port, proto)
		if !l.Waits() || seen[id] || slices.ContainsFunc(allowed, func(a ports) bool { return a.has(proto, l.Port) }) {
			continue
		}
		seen[id] = true
		title := fmt.Sprintf("%s %s", proto, l.At())
		if len(l.Programs) > 0 {
			title += ", " + l.Programs[0].Name
		}
		found = append(found, storage.InspectionFinding{ID: id, Title: title})
	}
	return found, nil
}

func fullDisks(p storage.InspectionCheck, disks map[string]float64) []storage.InspectionFinding {
	var found []storage.InspectionFinding
	for mount, percent := range disks {
		if percent >= float64(p.Percent) {
			title := sentence.Of("mount_full", "%s is %s%% full", "mount", mount, "percent", fmt.Sprintf("%.0f", percent))
			found = append(found, storage.InspectionFinding{ID: mount, Title: title.String(), TitleText: title})
		}
	}
	slices.SortFunc(found, func(a, b storage.InspectionFinding) int {
		return cmp.Or(cmp.Compare(disks[b.ID], disks[a.ID]), cmp.Compare(a.ID, b.ID))
	})
	return found
}
