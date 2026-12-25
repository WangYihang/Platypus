package alerts

import (
	"cmp"
	"context"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/translate"
)

// HostPreview is what a channel would say of a host.
type HostPreview struct {
	Title string `json:"title"`
	// Top is the line below the title, with the project.
	Top  string `json:"top"`
	Text string `json:"text"`
	// Problem is why the template cannot be used; then there is no text.
	Problem *TemplateProblem `json:"problem,omitempty"`
	// Fields are those that a template may have with these settings.
	Fields []string `json:"fields" enums:"AgentText,ArchText,AtText,Bad,Before,CPUSummary,CPUText,Changes,DiskSummary,Host,Hostname,ISP,KernelVersion,LastSeenText,Location,MemorySummary,MemoryText,MetricsTimeText,Note,OSText,OfflineFor,Online,PrimaryIP,PrimaryIPText,Project,PublicAddress,PublicAddressText,SystemText,URL,UptimeText"`
	// Default is the built-in template in the language of the channel.
	Default storage.HostTemplate `json:"default"`
}

// PreviewHost is what ch, which need not be stored, would say of h, or of an example
// for nil.
func (w *Channels) PreviewHost(ctx context.Context, ch *storage.AlertChannel, settings storage.ChannelSettings, h *storage.Host, online bool) (*HostPreview, error) {
	has := func(name string) bool { return settings[name] != "" }
	out := &HostPreview{Default: DefaultTemplate(ch.Language), Fields: fieldsWith(has)}
	m := message{now: w.now(), language: ch.Language, zone: zoneOf(ch)}
	if ch.HostTemplate != (storage.HostTemplate{}) {
		if m.template, out.Problem = compileTemplate(ch.HostTemplate, has); out.Problem != nil {
			return out, nil
		}
	}
	f := w.previewFacts(ctx, h, m.now, online)
	if f == nil {
		return nil, storage.ErrNotFound
	}
	m.hosts = []storage.NoticedHost{f.NoticedHost}
	if err := w.place(ctx, ch, &m); err != nil {
		return nil, err
	}
	if h == nil && ch.ProjectID == "" {
		m.project = &storage.Project{Name: exampleProject.In(ch.Language)}
	}
	about := m.about(m.newClock(), f, settings)
	m.hostsAbout = []hostMessage{about}
	out.Title, out.Top = about.title, about.top
	out.Text = strings.TrimPrefix(strings.TrimPrefix(m.text(math.MaxInt, plain), about.top), "\n\n")
	return out, nil
}

func fieldsWith(has func(setting string) bool) []string {
	names := slices.Sorted(maps.Keys(templateFields))
	return slices.DeleteFunc(names, func(name string) bool {
		needs := templateFields[name].needs
		return needs != "" && !has(needs)
	})
}

// previewFacts are as if h changed just now, or was last seen offline.
func (w *Channels) previewFacts(ctx context.Context, h *storage.Host, now time.Time, online bool) *hostFacts {
	if h == nil {
		return exampleHost(now, online)
	}
	at := h.LastSeenAt
	if online {
		at = now
	}
	return w.readFacts(ctx, storage.NoticedHost{ID: h.ID, ProjectID: h.ProjectID, Name: cmp.Or(h.PrimaryAlias, h.Hostname), Online: online, At: at.UnixMilli()})
}

var exampleProject = translate.Both("Example project", "示例项目")

// exampleHost has something in most fields.
func exampleHost(now time.Time, online bool) *hostFacts {
	gone := now.Add(-2 * time.Minute)
	f := &hostFacts{
		NoticedHost: storage.NoticedHost{ID: "example", Name: "web-01", Online: online, At: gone.UnixMilli()},
		host: &storage.Host{
			ID: "example", Hostname: "web-01", OS: "linux", Platform: "ubuntu", PlatformVersion: "24.04", Arch: "x86_64", KernelVersion: "6.8.0-51-generic",
			MachineType: "vm", ProductVendor: "Amazon EC2", ProductName: "c5.xlarge", CPUModel: "Intel Xeon Platinum 8275CL", NumCPU: 4, MemTotalBytes: 8 << 30,
			BuildVersion: "v2.3.0", BootTimeUnix: gone.Add(-41 * 24 * time.Hour).Unix(), PrimaryIP: "10.0.3.21", PublicIPv4: "203.0.113.8",
		},
		usage: &hostUsage{
			at: gone, cpu: 23, load: 1.8, memory: 97, swap: math.NaN(), disks: map[string]float64{"/": 41, "/var": 96}, memoryUsed: 97 * (8 << 30) / 100, memoryInstalled: 8 << 30,
		},
		steps: []storage.HostStep{{At: gone.Add(-4 * time.Minute), Kind: storage.WorkTerminal, Username: "alice"}},
		tags:  []storage.HostTag{{Key: "env", Value: "prod"}},
		note:  "When it is down, move the traffic to web-02 first.",
	}
	if online {
		f.At = now.UnixMilli()
		f.host.BootTimeUnix = now.Add(-time.Minute).Unix()
		f.before = &storage.HostBefore{
			LastSeenAt: gone, BootTimeUnix: gone.Add(-41 * 24 * time.Hour).Unix(), OS: "linux", Platform: "ubuntu", PlatformVersion: "24.04",
			KernelVersion: "6.8.0-49-generic", BuildVersion: "v2.3.0", NumCPU: 4, MemTotalBytes: 8 << 30,
		}
	}
	return f
}
