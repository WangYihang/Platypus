package api

import (
	"time"

	"github.com/WangYihang/Platypus/internal/ipinfo"
	"github.com/WangYihang/Platypus/internal/storage"
)

// HostOnlineNotifyEvent is the /notify event type pushed when an
// approved host transitions from offline to online. Its data is a
// HostOnlinePayload with enough host detail for a browser notification
// without fetching the whole fleet list.
const HostOnlineNotifyEvent = "host.online"

// HostOnlinePayload is the /notify data for HostOnlineNotifyEvent. It
// mirrors the subset of hostResponse the Web UI needs to describe a
// host in a desktop notification: identity, OS, user, IPs, and their
// geo/ISP enrichment.
type HostOnlinePayload struct {
	ProjectID string `json:"project_id"`
	HostID    string `json:"host_id"`
	Hostname  string `json:"hostname,omitempty"`
	// PrimaryAlias is included so a future UI can show the operator's
	// label without a second lookup.
	PrimaryAlias string `json:"primary_alias,omitempty"`

	OS              string `json:"os,omitempty"`
	Arch            string `json:"arch,omitempty"`
	Platform        string `json:"platform,omitempty"`
	PlatformVersion string `json:"platform_version,omitempty"`
	KernelVersion   string `json:"kernel_version,omitempty"`
	CurrentUser     string `json:"current_user,omitempty"`
	Timezone        string `json:"timezone,omitempty"`

	PrimaryIP     string       `json:"primary_ip,omitempty"`
	PrimaryIPInfo *ipinfo.Info `json:"primary_ip_info,omitempty"`

	EgressIP     string       `json:"egress_ip,omitempty"`
	EgressIPInfo *ipinfo.Info `json:"egress_ip_info,omitempty"`

	PublicIP       string       `json:"public_ip,omitempty"`
	PublicIPInfo   *ipinfo.Info `json:"public_ip_info,omitempty"`
	PublicIPv4     string       `json:"public_ipv4,omitempty"`
	PublicIPv4Info *ipinfo.Info `json:"public_ipv4_info,omitempty"`
	PublicIPv6     string       `json:"public_ipv6,omitempty"`
	PublicIPv6Info *ipinfo.Info `json:"public_ipv6_info,omitempty"`

	OnlineAt time.Time `json:"online_at"`
}

// hostOnlinePayload builds the notification payload from a host row.
// It uses toHostResponse so IP enrichment (geo / ISP / private class)
// stays identical to GET /projects/:pid/hosts.
func hostOnlinePayload(h *storage.Host, at time.Time) HostOnlinePayload {
	r := toHostResponse(h)
	return HostOnlinePayload{
		ProjectID:       r.ProjectID,
		HostID:          r.ID,
		Hostname:        r.Hostname,
		PrimaryAlias:    r.PrimaryAlias,
		OS:              r.OS,
		Arch:            r.Arch,
		Platform:        r.Platform,
		PlatformVersion: r.PlatformVersion,
		KernelVersion:   r.KernelVersion,
		CurrentUser:     r.CurrentUser,
		Timezone:        r.Timezone,
		PrimaryIP:       r.PrimaryIP,
		PrimaryIPInfo:   r.PrimaryIPInfo,
		EgressIP:        r.EgressIP,
		EgressIPInfo:    r.EgressIPInfo,
		PublicIP:        r.PublicIP,
		PublicIPInfo:    r.PublicIPInfo,
		PublicIPv4:      r.PublicIPv4,
		PublicIPv4Info:  r.PublicIPv4Info,
		PublicIPv6:      r.PublicIPv6,
		PublicIPv6Info:  r.PublicIPv6Info,
		OnlineAt:        at.UTC(),
	}
}

// publishHostOnline sends HostOnlineNotifyEvent for one host to this
// replica's eligible /notify connections. Every replica runs its own
// HostListNotifier, so the event stays local to avoid duplicates (#425).
func publishHostOnline(hub *NotifyHub, projectID string, host *storage.Host, at time.Time) {
	hub.PublishLocal(ProjectScope(projectID), HostOnlineNotifyEvent, hostOnlinePayload(host, at))
}
