package alerts

import (
	"math"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

// HostFacts are what else the details have when a message is about one or two
// hosts that went online or offline. What is not known is left out.
type HostFacts struct {
	// OfflineFrom is the last contact before a host that is back.
	OfflineFrom *time.Time `json:"offline_from,omitempty"`
	// RestartedAt is when it booted, if that was since OfflineFrom.
	RestartedAt *time.Time      `json:"restarted_at,omitempty"`
	Usage       *JSONUsage      `json:"usage,omitempty"`
	OOMKills    int             `json:"oom_kills,omitempty"`
	Services    []FailedService `json:"failed_services,omitempty"`
	OpenAlerts  []JSONOpen      `json:"open_alerts,omitempty"`
	Changes     []JSONChange    `json:"changes,omitempty"`
	Before      []JSONStep      `json:"done_before,omitempty"`
	Containers  *JSONContainers `json:"containers,omitempty"`
	// SecurityUpdates are those that are not installed.
	SecurityUpdates int    `json:"security_updates,omitempty"`
	Note            string `json:"note,omitempty"`
}

// JSONUsage is in percent of what the host has.
type JSONUsage struct {
	At     time.Time          `json:"at"`
	CPU    *float64           `json:"cpu_percent,omitempty"`
	Load   *float64           `json:"load1,omitempty"`
	Memory *float64           `json:"memory_percent,omitempty"`
	Swap   *float64           `json:"swap_percent,omitempty"`
	Disks  map[string]float64 `json:"file_systems_percent,omitempty"`
}

// FailedService is a service that failed, or is restarted again and again.
type FailedService struct {
	Name       string    `json:"name"`
	Restarting bool      `json:"restarting,omitempty"`
	SeenAt     time.Time `json:"seen_at"`
}

// JSONOpen counts the open alerts of a severity.
type JSONOpen struct {
	Severity string `json:"severity"`
	Count    int    `json:"count"`
	Taken    bool   `json:"taken,omitempty"`
	TakenBy  string `json:"taken_by,omitempty"`
}

// JSONChange is a field of the details that was another before.
type JSONChange struct {
	Field  string `json:"field"`
	Before any    `json:"before"`
	Now    any    `json:"now"`
}

// JSONStep is what was done through Platypus before the host went.
type JSONStep struct {
	At        time.Time `json:"at"`
	Kind      string    `json:"kind"` // terminal, desktop, task, stop or upgrade
	Task      string    `json:"task,omitempty"`
	Automatic bool      `json:"automatic,omitempty"`
	User      string    `json:"user,omitempty"`
	Script    string    `json:"script,omitempty"`
}

// JSONContainers are counted at ReadAt.
type JSONContainers struct {
	Running int       `json:"running"`
	ReadAt  time.Time `json:"read_at"`
}

func (f *hostFacts) json(settings storage.ChannelSettings) *HostFacts {
	people := settings[SettingPeople] != ""
	out := &HostFacts{OOMKills: f.oomKills, SecurityUpdates: f.updates, Usage: f.usage.json()}
	if b := f.before; b != nil {
		from := b.LastSeenAt.UTC()
		out.OfflineFrom, out.Changes = &from, f.jsonChanges()
		if f.restarted() {
			at := time.Unix(f.host.BootTimeUnix, 0).UTC()
			out.RestartedAt = &at
		}
	}
	for _, p := range f.services {
		out.Services = append(out.Services, FailedService{p.Name, looping(p), time.Unix(p.SeenAt, 0).UTC()})
	}
	for _, o := range f.open {
		if !people {
			o.TakenByName = ""
		}
		out.OpenAlerts = append(out.OpenAlerts, JSONOpen{o.Severity, o.N, o.Taken, o.TakenByName})
	}
	for _, s := range f.steps {
		if !people {
			s.Username, s.Script = "", ""
		}
		out.Before = append(out.Before, JSONStep{s.At.UTC(), s.Kind, s.TaskKind, s.Automatic, s.Username, s.Script})
	}
	if f.running > 0 {
		out.Containers = &JSONContainers{f.running, f.readAt.UTC()}
	}
	if settings[SettingNote] != "" {
		out.Note = f.note
	}
	return out
}

func (f *hostFacts) jsonChanges() []JSONChange {
	var out []JSONChange
	add := func(field string, before, now any, known bool) {
		if known && before != now {
			out = append(out, JSONChange{field, before, now})
		}
	}
	text := func(field, before, now string) { add(field, before, now, before != "" && now != "") }
	was, is := f.before, f.host
	text("platform", was.Platform, is.Platform)
	text("platform_version", was.PlatformVersion, is.PlatformVersion)
	text("kernel_version", was.KernelVersion, is.KernelVersion)
	text("build_version", was.BuildVersion, is.BuildVersion)
	text("primary_ip", was.PrimaryIP, is.PrimaryIP)
	text("public_ipv4", was.PublicIPv4, is.PublicIPv4)
	add("num_cpu", was.NumCPU, is.NumCPU, was.NumCPU > 0 && is.NumCPU > 0)
	add("mem_total_bytes", was.MemTotalBytes, is.MemTotalBytes, f.otherMemory())
	return out
}

func (u *hostUsage) json() *JSONUsage {
	if u == nil {
		return nil
	}
	known := func(v float64) *float64 {
		if math.IsNaN(v) {
			return nil
		}
		v = math.Round(v*10) / 10
		return &v
	}
	return &JSONUsage{u.at.UTC(), known(u.cpu), known(u.load), known(u.memory), known(u.swap), u.disks}
}
