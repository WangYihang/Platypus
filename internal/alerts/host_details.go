package alerts

import (
	"context"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
)

// HostDetails is what a message has about a host when its channel wants
// it. The names and values are those of the host in the API; a field that
// is not known is left out.
type HostDetails struct {
	OS              string    `json:"os,omitempty"`
	Platform        string    `json:"platform,omitempty"`
	PlatformVersion string    `json:"platform_version,omitempty"`
	Arch            string    `json:"arch,omitempty"`
	KernelVersion   string    `json:"kernel_version,omitempty"`
	CPUModel        string    `json:"cpu_model,omitempty"`
	NumCPU          int       `json:"num_cpu,omitempty"`
	MemTotalBytes   int64     `json:"mem_total_bytes,omitempty"`
	PrimaryIP       string    `json:"primary_ip,omitempty"`
	PublicIP        string    `json:"public_ip,omitempty"`
	PublicIPv4      string    `json:"public_ipv4,omitempty"`
	PublicIPv6      string    `json:"public_ipv6,omitempty"`
	PrimaryMAC      string    `json:"primary_mac,omitempty"`
	Tags            []HostTag `json:"tags,omitempty"`
	BuildVersion    string    `json:"build_version,omitempty"` // of the agent
	FirstSeenAt     time.Time `json:"first_seen_at"`
	LastSeenAt      time.Time `json:"last_seen_at"`
	*HostFacts
}

// HostTag is a tag of a host, without who set it.
type HostTag struct {
	Key   string `json:"key"`
	Value string `json:"value,omitempty"`
}

// NewHostDetails is what a message has about h.
func NewHostDetails(h *storage.Host, tags []storage.HostTag) *HostDetails {
	d := &HostDetails{
		OS: h.OS, Platform: h.Platform, PlatformVersion: h.PlatformVersion, Arch: h.Arch, KernelVersion: h.KernelVersion,
		CPUModel: h.CPUModel, NumCPU: h.NumCPU, MemTotalBytes: h.MemTotalBytes,
		PrimaryIP: h.PrimaryIP, PublicIP: h.PublicIP, PublicIPv4: h.PublicIPv4, PublicIPv6: h.PublicIPv6, PrimaryMAC: h.PrimaryMAC,
		BuildVersion: h.BuildVersion, FirstSeenAt: h.FirstSeenAt, LastSeenAt: h.LastSeenAt,
	}
	for _, t := range tags {
		d.Tags = append(d.Tags, HostTag{Key: t.Key, Value: t.Value})
	}
	return d
}

// hostDetails reads the details of the hosts of m as they are now, also for
// a message that is tried again.
func (w *Channels) hostDetails(ctx context.Context, settings storage.ChannelSettings, m message) (map[string]*HostDetails, error) {
	var ids []string
	for _, h := range m.hosts {
		ids = append(ids, h.ID)
	}
	for _, e := range m.events {
		if e.Host != nil && aboutNewHost(e) {
			ids = append(ids, e.Host.ID)
		}
	}
	hosts, err := w.db.Hosts().ByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	tags, err := w.db.HostAnnotations().TagsByHosts(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[string]*HostDetails, len(hosts))
	for _, h := range hosts {
		out[h.ID] = NewHostDetails(h, tags[h.ID])
	}
	if len(m.hosts) <= maxAbout {
		w.addFacts(ctx, settings, m.hosts, out)
	}
	return out, nil
}

func (w *Channels) addFacts(ctx context.Context, settings storage.ChannelSettings, hosts []storage.NoticedHost, details map[string]*HostDetails) {
	for _, h := range hosts {
		if d := details[h.ID]; d != nil && h.ChangedAt == 0 {
			if f := w.facts(ctx, h); f != nil {
				d.HostFacts = f.json(settings)
			}
		}
	}
}
