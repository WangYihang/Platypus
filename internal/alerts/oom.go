package alerts

import (
	"context"
	"slices"
	"time"

	"github.com/WangYihang/Platypus/internal/sentence"
	"github.com/WangYihang/Platypus/internal/storage"
)

// oomQuiet is how long after the last kill an alert about it ends. A kill
// the server hears of later than that opens none.
const oomQuiet = 24 * time.Hour

// maxOomSubjects is how many services and containers of a host may have an
// alert within oomQuiet: the names come from the host.
const maxOomSubjects = 50

// oomBaseline is the baseline of the kills.
type oomBaseline struct {
	// Seen are the ids of the kills within oomQuiet that were looked at.
	Seen []string `json:"seen"`
}

func (e *Engine) oomKills(ctx context.Context, in *input, base *oomBaseline, out *storage.AlertChanges) error {
	// What a new host came with is not new.
	from := in.now.Add(-oomQuiet)
	if in.host.FirstSeenAt.After(from) {
		from = in.host.FirstSeenAt
	}
	byHost, err := e.db.OomKills().Since(ctx, []string{in.host.ID}, from)
	if err != nil {
		return err
	}
	var fresh []storage.OomKill
	seen, subjects := []string{}, map[string]bool{}
	for _, k := range byHost[in.host.ID] {
		seen = append(seen, k.ID)
		if key := oomSubject(k); len(subjects) < maxOomSubjects {
			subjects[key] = true
		} else if !subjects[key] {
			continue
		}
		if !slices.Contains(base.Seen, k.ID) {
			fresh = append(fresh, k)
		}
	}
	base.Seen = seen
	for _, r := range in.of(storage.AlertOomKill) {
		out.Raise = append(out.Raise, in.outOfMemory(r, fresh)...)
	}
	return nil
}

// outOfMemory are the alerts about kills, which are in the order of time:
// one for each subject.
func (in *input) outOfMemory(r rule, kills []storage.OomKill) []storage.AlertRaise {
	last, count := map[string]storage.OomKill{}, map[string]int64{}
	var keys []string
	for _, k := range kills {
		if k.At.UnixMilli() < r.ActiveFrom {
			continue
		}
		key := oomSubject(k)
		if count[key] == 0 {
			keys = append(keys, key)
		}
		last[key] = k
		count[key] += max(k.Kills, 1)
	}
	var out []storage.AlertRaise
	for _, key := range keys {
		title, detail := oomText(last[key])
		if n := count[key]; n > 1 && last[key].Process != "" {
			detail = detail.And(sentence.Of("last_of", "It is the last of %d.", "count", n))
		}
		a := in.raise(r, key, r.Severity, title, detail)
		a.Count = count[key]
		out = append(out, a)
	}
	return out
}

// oomSubject is what an alert is about: a service, or a program in a
// container. Kubernetes restarts a program in a new container, and that
// must not be a new alert each time.
func oomSubject(k storage.OomKill) string {
	if k.Container {
		return "container " + k.Process
	}
	return k.Service
}

func oomText(k storage.OomKill) (title, detail sentence.Text) {
	if k.Process == "" {
		return sentence.Of("oom_processes", "Processes were ended for lack of memory"),
			sentence.Of("oom_no_names", "The agent may not read the kernel's log, which has their names. Seen at %s.", "time", utc(k.At))
	}
	switch {
	case k.Service == "":
		title = sentence.Of("oom_process", "%s was ended for lack of memory", "process", k.Process)
	case k.Container:
		title = sentence.Of("oom_in_container", "%s ran out of memory in container %s", "process", k.Process, "container", k.Service)
	default:
		title = sentence.Of("oom_in_service", "%s ran out of memory in service %s", "process", k.Process, "service", k.Service)
	}
	cause := sentence.Of("oom_host", "The host was out of memory.")
	if k.ServiceLimit {
		cause = sentence.Of("oom_service_limit", "It was at the memory limit of the service.")
		if k.Container {
			cause = sentence.Of("oom_container_limit", "It was at the memory limit of the container.")
		}
	}
	return title, sentence.Of("oom_when", "The kernel ended it at %s, when it used %d MB.", "time", utc(k.At), "mb", k.MemoryBytes>>20).And(cause)
}

// oomOver resolves the alerts of r after a day without another kill.
func (e *Engine) oomOver(ctx context.Context, r rule) error {
	now := e.now()
	quiet, err := e.db.Alerts().QuietSubjects(ctx, r.ID, now.Add(-oomQuiet))
	if err != nil {
		return err
	}
	var changes storage.AlertChanges
	for _, s := range quiet {
		changes.Resolve = append(changes.Resolve, r.over(s, sentence.Of("oom_quiet", "Not again for 24 hours.")))
	}
	return e.noteChange(r.ProjectID, changes, e.db.Alerts().Apply(ctx, changes, now))
}

// previewOom counts each service once, however often it ran out.
func previewOom(ctx context.Context, db *storage.DB, r rule, now time.Time, out *Preview) error {
	from := now.Add(-previewSpan)
	out.FromMs = from.UnixMilli()
	r.AlertRule = &storage.AlertRule{Severity: r.Severity, ProjectID: r.ProjectID, Scope: r.Scope} // since ever
	for after := ""; ; {
		hosts, err := db.Alerts().ScopeHosts(ctx, storage.AllHosts(), r.ProjectID, r.Scope, after, batch)
		if err != nil || len(hosts) == 0 {
			return err
		}
		ids := make([]string, len(hosts))
		for i, h := range hosts {
			ids[i] = h.ID
		}
		kills, err := db.OomKills().Since(ctx, ids, from)
		if err != nil {
			return err
		}
		for _, h := range hosts {
			in := &input{host: &storage.Host{ID: h.ID, Hostname: h.Name}, now: now}
			out.add(in.outOfMemory(r, kills[h.ID])...)
		}
		after = hosts[len(hosts)-1].ID
	}
}
