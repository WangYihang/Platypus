package notify

import (
	"bytes"
	"fmt"
	"math"
	"net/url"
	"strings"
	"text/template"
	"time"

	"github.com/WangYihang/Platypus/internal/ipinfo"
	"github.com/WangYihang/Platypus/internal/storage"
)

const (
	defaultPresenceTitleTemplate = `{{if .Online}}[Platypus] 主机上线{{else}}[Platypus] 主机下线{{end}}`

	defaultPresenceBodyTemplate = `**主机**: {{.Host}}{{if .Project}}
**项目**: {{.Project}}{{end}}{{if .SystemText}}
**系统**: {{.SystemText}}{{if .KernelVersion}} · {{.KernelVersion}}{{end}}{{end}}{{if .CPUSummary}}
**CPU**: {{.CPUSummary}}{{end}}{{if .MemorySummary}}
**内存**: {{.MemorySummary}}{{end}}{{if .DiskSummary}}
**磁盘**: {{.DiskSummary}}{{end}}{{if .MetricsTimeText}}
**资源快照**: {{.MetricsTimeText}}{{end}}{{if .AgentText}}
**Agent**: {{.AgentText}}{{end}}{{if .CurrentUser}}
**用户**: {{.CurrentUser}}{{end}}{{if .PrimaryIP}}
**IP**: {{.PrimaryIPText}}{{end}}{{if and .PublicAddress (ne .PublicAddress .PrimaryIP)}}
**公网 IP**: {{.PublicAddressText}}{{end}}{{if and .Online .UptimeText}}
**已运行**: {{.UptimeText}}{{end}}{{if and (not .Online) .LastSeenText}}
**最后在线**: {{.LastSeenText}}{{end}}
**时间**: {{.AtText}}`
)

// HostPresenceConfig customizes host online/offline notifications.
// Empty template fields use the built-in Chinese defaults; an empty
// WebURL disables the host link.
type HostPresenceConfig struct {
	WebURL        string
	TitleTemplate string
	BodyTemplate  string
}

// HostPresenceTemplateData is the data passed to the title and body
// text/templates. Raw fields mirror the host row; Host, Project,
// System, PublicAddress and the *Text fields are pre-formatted for
// convenient templates.
type HostPresenceTemplateData struct {
	Event  string
	Online bool

	Host         string
	HostID       string
	Hostname     string
	PrimaryAlias string

	Project     string
	ProjectID   string
	ProjectName string
	ProjectSlug string

	System               string
	SystemText           string
	OS                   string
	OSEmoji              string
	OSText               string
	Arch                 string
	ArchText             string
	Platform             string
	PlatformVersion      string
	KernelVersion        string
	CPUModel             string
	NumCPU               int
	MemTotalBytes        int64
	BootTimeUnix         int64
	BuildVersion         string
	BuildCommit          string
	BuildDate            string
	CPUText              string
	MemoryText           string
	CPUPercent           float64
	MemUsedBytes         int64
	DiskUsedBytes        int64
	DiskTotalBytes       int64
	MetricsSampledAtUnix int64
	CPUUsageText         string
	MemoryUsageText      string
	DiskUsageText        string
	CPUUsageBar          string
	MemoryUsageBar       string
	DiskUsageBar         string
	CPUSummary           string
	MemorySummary        string
	DiskSummary          string
	MetricsTimeText      string
	UptimeText           string
	AgentText            string
	CurrentUser          string

	PrimaryIP     string
	EgressIP      string
	PublicIP      string
	PublicIPv4    string
	PublicIPv6    string
	PublicAddress string

	PrimaryIPLocation     string
	PrimaryIPISP          string
	PublicAddressLocation string
	PublicAddressISP      string
	Location              string
	ISP                   string
	PrimaryIPText         string
	PublicAddressText     string

	At           time.Time
	AtText       string
	LastSeenAt   time.Time
	LastSeenText string

	URL string
}

// presenceTemplates holds the parsed title/body templates for host
// presence notifications.
type presenceTemplates struct {
	title *template.Template
	body  *template.Template
}

// ValidatePresenceTemplates checks that both templates parse and can
// render for an online and an offline host, so unknown fields and bad
// syntax fail at configuration time rather than when a host changes.
func ValidatePresenceTemplates(titleSrc, bodySrc string) error {
	_, err := parsePresenceTemplates(titleSrc, bodySrc)
	return err
}

func parsePresenceTemplates(titleSrc, bodySrc string) (*presenceTemplates, error) {
	titleSrc = strings.TrimSpace(titleSrc)
	if titleSrc == "" {
		titleSrc = defaultPresenceTitleTemplate
	}
	bodySrc = strings.TrimSpace(bodySrc)
	if bodySrc == "" {
		bodySrc = defaultPresenceBodyTemplate
	}
	title, err := template.New("title").Option("missingkey=error").Parse(titleSrc)
	if err != nil {
		return nil, fmt.Errorf("title template: %w", err)
	}
	body, err := template.New("body").Option("missingkey=error").Parse(bodySrc)
	if err != nil {
		return nil, fmt.Errorf("body template: %w", err)
	}
	tmpls := &presenceTemplates{title: title, body: body}
	for _, online := range []bool{true, false} {
		if _, _, err := tmpls.renderData(samplePresenceData(online)); err != nil {
			return nil, err
		}
	}
	return tmpls, nil
}

func (t *presenceTemplates) renderData(data HostPresenceTemplateData) (string, string, error) {
	var title, body bytes.Buffer
	if err := t.title.Execute(&title, data); err != nil {
		return "", "", fmt.Errorf("title template: %w", err)
	}
	if err := t.body.Execute(&body, data); err != nil {
		return "", "", fmt.Errorf("body template: %w", err)
	}
	return strings.TrimSpace(title.String()), strings.TrimSpace(body.String()), nil
}

func (t *presenceTemplates) render(h storage.HostPresence, online bool, now time.Time, webURL string) (Notification, error) {
	data := buildHostPresenceTemplateData(h, online, now)
	data.URL = hostPresenceURL(webURL, h.ProjectSlug, h.ID)
	title, body, err := t.renderData(data)
	if err != nil {
		return Notification{}, err
	}
	if title == "" {
		title = hostPresenceDefaultTitle(online)
	}
	event := EventHostOffline
	if online {
		event = EventHostOnline
	}
	return Notification{
		Event: event,
		Title: title,
		Body:  body,
		URL:   data.URL,
		At:    now.UTC(),
	}, nil
}

func hostPresenceDefaultTitle(online bool) string {
	if online {
		return "[Platypus] 主机上线"
	}
	return "[Platypus] 主机下线"
}

func buildHostPresenceTemplateData(h storage.HostPresence, online bool, now time.Time) HostPresenceTemplateData {
	event := EventHostOffline
	if online {
		event = EventHostOnline
	}
	lastSeenText := ""
	if !h.LastSeenAt.IsZero() {
		lastSeenText = formatNotifyTime(h.LastSeenAt)
	}
	publicAddress := hostPresencePublicIP(h)
	primaryInfo := lookupIPInfo(h.PrimaryIP)
	publicInfo := lookupIPInfo(publicAddress)
	location, isp := ipInfoLocation(publicInfo), publicInfo.ISP
	if location == "" && isp == "" {
		location, isp = ipInfoLocation(primaryInfo), primaryInfo.ISP
	}
	return HostPresenceTemplateData{
		Event:                 event,
		Online:                online,
		Host:                  hostPresenceName(h),
		HostID:                h.ID,
		Hostname:              h.Hostname,
		PrimaryAlias:          h.PrimaryAlias,
		Project:               hostPresenceProject(h),
		ProjectID:             h.ProjectID,
		ProjectName:           h.ProjectName,
		ProjectSlug:           h.ProjectSlug,
		System:                hostPresenceSystem(h),
		SystemText:            formatSystemText(h),
		OS:                    h.OS,
		OSEmoji:               osEmoji(h.OS, h.Platform),
		OSText:                formatOSText(h),
		Arch:                  h.Arch,
		ArchText:              formatArch(h.Arch),
		Platform:              h.Platform,
		PlatformVersion:       h.PlatformVersion,
		KernelVersion:         h.KernelVersion,
		CPUModel:              h.CPUModel,
		NumCPU:                h.NumCPU,
		MemTotalBytes:         h.MemTotalBytes,
		BootTimeUnix:          h.BootTimeUnix,
		BuildVersion:          h.BuildVersion,
		BuildCommit:           h.BuildCommit,
		BuildDate:             h.BuildDate,
		CPUText:               formatCPU(h.CPUModel, h.NumCPU),
		MemoryText:            formatBytes(h.MemTotalBytes),
		CPUPercent:            h.CPUPercent,
		MemUsedBytes:          h.MemUsedBytes,
		DiskUsedBytes:         h.DiskUsedBytes,
		DiskTotalBytes:        h.DiskTotalBytes,
		MetricsSampledAtUnix:  h.MetricsSampledAtUnix,
		CPUUsageText:          snapshotCPUUsage(h),
		MemoryUsageText:       snapshotMemoryUsage(h),
		DiskUsageText:         snapshotDiskUsage(h),
		CPUUsageBar:           snapshotCPUUsageBar(h),
		MemoryUsageBar:        snapshotMemoryUsageBar(h),
		DiskUsageBar:          snapshotDiskUsageBar(h),
		CPUSummary:            snapshotCPUSummary(h),
		MemorySummary:         snapshotMemorySummary(h),
		DiskSummary:           snapshotDiskSummary(h),
		MetricsTimeText:       snapshotTimeText(h.MetricsSampledAtUnix),
		UptimeText:            formatUptime(h.BootTimeUnix, now),
		AgentText:             formatAgent(h.BuildVersion, h.BuildCommit),
		CurrentUser:           h.CurrentUser,
		PrimaryIP:             h.PrimaryIP,
		EgressIP:              h.EgressIP,
		PublicIP:              h.PublicIP,
		PublicIPv4:            h.PublicIPv4,
		PublicIPv6:            h.PublicIPv6,
		PublicAddress:         publicAddress,
		PrimaryIPLocation:     ipInfoLocation(primaryInfo),
		PrimaryIPISP:          primaryInfo.ISP,
		PublicAddressLocation: ipInfoLocation(publicInfo),
		PublicAddressISP:      publicInfo.ISP,
		Location:              location,
		ISP:                   isp,
		PrimaryIPText:         withIPAttribution(h.PrimaryIP, primaryInfo),
		PublicAddressText:     withIPAttribution(publicAddress, publicInfo),
		At:                    now.UTC(),
		AtText:                formatNotifyTime(now),
		LastSeenAt:            h.LastSeenAt,
		LastSeenText:          lastSeenText,
	}
}

func samplePresenceData(online bool) HostPresenceTemplateData {
	at := time.Unix(1700000000, 0).UTC()
	event := EventHostOffline
	if online {
		event = EventHostOnline
	}
	return HostPresenceTemplateData{
		Event:                 event,
		Online:                online,
		Host:                  "prod-web (web-01)",
		HostID:                "host-1",
		Hostname:              "web-01",
		PrimaryAlias:          "prod-web",
		Project:               "Default (default)",
		ProjectID:             "default",
		ProjectName:           "Default",
		ProjectSlug:           "default",
		System:                "ubuntu 24.04 / amd64",
		SystemText:            "🐧 ubuntu 24.04 · x86_64",
		OS:                    "linux",
		OSEmoji:               "🐧",
		OSText:                "🐧 ubuntu 24.04",
		Arch:                  "amd64",
		ArchText:              "x86_64",
		Platform:              "ubuntu",
		PlatformVersion:       "24.04",
		KernelVersion:         "6.8.0-45-generic",
		CPUModel:              "Intel Xeon",
		NumCPU:                8,
		MemTotalBytes:         16 << 30,
		BootTimeUnix:          at.Add(-26 * time.Hour).Unix(),
		BuildVersion:          "v2.0.0-rc.10",
		BuildCommit:           "4c6859bf1991",
		BuildDate:             "2026-12-19T09:00:00Z",
		CPUText:               "Intel Xeon · 8 vCPU",
		MemoryText:            "16.0 GiB",
		CPUPercent:            12.5,
		MemUsedBytes:          4 << 30,
		DiskUsedBytes:         100 << 30,
		DiskTotalBytes:        200 << 30,
		MetricsSampledAtUnix:  at.Unix(),
		CPUUsageText:          "12.5%",
		MemoryUsageText:       "4.0 GiB / 16.0 GiB (25.0%)",
		DiskUsageText:         "100.0 GiB / 200.0 GiB (50.0%)",
		CPUUsageBar:           usageBar(12.5),
		MemoryUsageBar:        usageBar(25),
		DiskUsageBar:          usageBar(50),
		CPUSummary:            joinNonEmpty(" · ", "Intel Xeon · 8 vCPU", usageVisual(12.5, "")),
		MemorySummary:         usageVisual(25, "(4.0 GiB / 16.0 GiB)"),
		DiskSummary:           usageVisual(50, "(100.0 GiB / 200.0 GiB)"),
		MetricsTimeText:       formatNotifyTime(at),
		UptimeText:            "1d 2h",
		AgentText:             "v2.0.0-rc.10 (4c6859bf)",
		CurrentUser:           "root",
		PrimaryIP:             "192.168.1.10",
		EgressIP:              "198.51.100.4",
		PublicIP:              "203.0.113.8",
		PublicIPv4:            "203.0.113.8",
		PublicIPv6:            "2001:db8::8",
		PublicAddress:         "203.0.113.8",
		PrimaryIPLocation:     "",
		PrimaryIPISP:          "",
		PublicAddressLocation: "中国 · 广东 · 深圳",
		PublicAddressISP:      "电信",
		Location:              "中国 · 广东 · 深圳",
		ISP:                   "电信",
		PrimaryIPText:         "192.168.1.10",
		PublicAddressText:     "203.0.113.8 (中国 · 广东 · 深圳 · 电信)",
		At:                    at,
		AtText:                formatNotifyTime(at),
		LastSeenAt:            at,
		LastSeenText:          formatNotifyTime(at),
		URL:                   "https://platypus.example.com/projects/default/hosts/host-1/files",
	}
}

func hostPresenceURL(base, projectSlug, hostID string) string {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" || projectSlug == "" || hostID == "" {
		return ""
	}
	return base + "/projects/" + url.PathEscape(projectSlug) + "/hosts/" + url.PathEscape(hostID) + "/files"
}

func hostPresenceName(h storage.HostPresence) string {
	switch {
	case h.PrimaryAlias != "" && h.Hostname != "" && h.PrimaryAlias != h.Hostname:
		return h.PrimaryAlias + " (" + h.Hostname + ")"
	case h.Hostname != "":
		return h.Hostname
	case h.PrimaryAlias != "":
		return h.PrimaryAlias
	default:
		return h.ID
	}
}

func hostPresenceProject(h storage.HostPresence) string {
	switch {
	case h.ProjectName != "" && h.ProjectSlug != "" && h.ProjectName != h.ProjectSlug:
		return h.ProjectName + " (" + h.ProjectSlug + ")"
	case h.ProjectSlug != "":
		return h.ProjectSlug
	case h.ProjectName != "":
		return h.ProjectName
	default:
		return h.ProjectID
	}
}

func hostPresenceSystem(h storage.HostPresence) string {
	base := h.Platform
	if base == "" {
		base = h.OS
	}
	if h.PlatformVersion != "" {
		base = strings.TrimSpace(base + " " + h.PlatformVersion)
	}
	if h.Arch != "" {
		if base != "" {
			base += " / " + h.Arch
		} else {
			base = h.Arch
		}
	}
	return base
}

// hostPresencePublicIP is the address h has on the internet: the one its
// agent found out, IPv4 first, else the one its link comes from. A
// private address is not one. The web UI goes by the same rule
// (publicAddress in desktop/frontend/src/lib/ipinfo.ts).
func hostPresencePublicIP(h storage.HostPresence) string {
	for _, ip := range []string{h.PublicIPv4, h.PublicIPv6, h.PublicIP, h.EgressIP} {
		if info := lookupIPInfo(ip); info.IP != "" && !info.IsPrivate && !info.IsLoopback {
			return ip
		}
	}
	return ""
}

func formatNotifyTime(t time.Time) string {
	return t.UTC().Format("2006-01-02 15:04:05") + " UTC"
}

func lookupIPInfo(raw string) ipinfo.Info {
	if strings.TrimSpace(raw) == "" {
		return ipinfo.Info{}
	}
	return ipinfo.Lookup(raw)
}

// ipInfoLocation formats the geo parts the same way the Web UI does,
// dropping empty parts and repeated province/city names.
func ipInfoLocation(i ipinfo.Info) string {
	parts := make([]string, 0, 3)
	if i.Country != "" {
		parts = append(parts, i.Country)
	}
	if i.Province != "" && i.Province != i.Country {
		parts = append(parts, i.Province)
	}
	if i.City != "" && i.City != i.Province {
		parts = append(parts, i.City)
	}
	return strings.Join(parts, " · ")
}

func ipAttribution(info ipinfo.Info) string {
	location := ipInfoLocation(info)
	switch {
	case location != "" && info.ISP != "":
		return location + " · " + info.ISP
	case location != "":
		return location
	default:
		return info.ISP
	}
}

func withIPAttribution(raw string, info ipinfo.Info) string {
	attr := ipAttribution(info)
	if raw == "" || attr == "" {
		return raw
	}
	return raw + " (" + attr + ")"
}

func osEmoji(osName, platform string) string {
	value := strings.ToLower(strings.TrimSpace(osName + " " + platform))
	switch {
	case strings.Contains(value, "windows"):
		return "🪟"
	case strings.Contains(value, "darwin"), strings.Contains(value, "macos"), strings.Contains(value, "mac os"), strings.Contains(value, "mac"):
		return "🍎"
	case strings.Contains(value, "android"):
		return "🤖"
	case strings.Contains(value, "ios"), strings.Contains(value, "iphone"), strings.Contains(value, "ipad"):
		return "📱"
	case strings.Contains(value, "freebsd"), strings.Contains(value, "openbsd"), strings.Contains(value, "netbsd"):
		return "😈"
	case strings.Contains(value, "linux"), strings.Contains(value, "ubuntu"), strings.Contains(value, "debian"),
		strings.Contains(value, "centos"), strings.Contains(value, "fedora"), strings.Contains(value, "arch"),
		strings.Contains(value, "alpine"), strings.Contains(value, "rocky"), strings.Contains(value, "alma"):
		return "🐧"
	default:
		return "💻"
	}
}

func formatOSText(h storage.HostPresence) string {
	name := nonEmpty(h.Platform, h.OS)
	if name == "" {
		return ""
	}
	if h.PlatformVersion != "" {
		name += " " + h.PlatformVersion
	}
	return strings.TrimSpace(osEmoji(h.OS, h.Platform) + " " + name)
}

func formatArch(arch string) string {
	switch strings.ToLower(strings.TrimSpace(arch)) {
	case "amd64", "x86_64":
		return "x86_64"
	case "arm64", "aarch64":
		return "arm64"
	case "386", "x86":
		return "x86"
	case "arm":
		return "arm"
	default:
		return strings.TrimSpace(arch)
	}
}

func formatSystemText(h storage.HostPresence) string {
	parts := make([]string, 0, 2)
	if osText := formatOSText(h); osText != "" {
		parts = append(parts, osText)
	}
	if arch := formatArch(h.Arch); arch != "" {
		parts = append(parts, arch)
	}
	return strings.Join(parts, " · ")
}

func nonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func formatCPU(model string, cores int) string {
	parts := make([]string, 0, 2)
	if model = strings.TrimSpace(model); model != "" {
		parts = append(parts, model)
	}
	if cores > 0 {
		parts = append(parts, fmt.Sprintf("%d vCPU", cores))
	}
	return strings.Join(parts, " · ")
}

func formatBytes(n int64) string {
	if n <= 0 {
		return ""
	}
	const unit = 1024
	value := float64(n)
	suffixes := []string{"B", "KiB", "MiB", "GiB", "TiB"}
	i := 0
	for value >= unit && i < len(suffixes)-1 {
		value /= unit
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%d B", n)
	}
	return fmt.Sprintf("%.1f %s", value, suffixes[i])
}

func formatAgent(version, commit string) string {
	version = strings.TrimSpace(version)
	commit = strings.TrimSpace(commit)
	if version == "" && commit == "" {
		return ""
	}
	short := commit
	if len(short) > 8 {
		short = short[:8]
	}
	switch {
	case version == "":
		return short
	case commit == "" || strings.Contains(version, short):
		return version
	default:
		return version + " (" + short + ")"
	}
}

func formatUptime(bootTimeUnix int64, now time.Time) string {
	if bootTimeUnix <= 0 {
		return ""
	}
	d := now.Sub(time.Unix(bootTimeUnix, 0))
	if d < time.Minute {
		return ""
	}
	days := int(d / (24 * time.Hour))
	d -= time.Duration(days) * 24 * time.Hour
	hours := int(d / time.Hour)
	d -= time.Duration(hours) * time.Hour
	minutes := int(d / time.Minute)
	switch {
	case days > 0:
		return fmt.Sprintf("%dd %dh", days, hours)
	case hours > 0:
		return fmt.Sprintf("%dh %dm", hours, minutes)
	default:
		return fmt.Sprintf("%dm", minutes)
	}
}

func snapshotCPUUsage(h storage.HostPresence) string {
	if h.MetricsSampledAtUnix <= 0 {
		return ""
	}
	return fmt.Sprintf("%.1f%%", clampPercent(h.CPUPercent))
}

func snapshotMemoryUsage(h storage.HostPresence) string {
	if h.MetricsSampledAtUnix <= 0 {
		return ""
	}
	return formatUsage(h.MemUsedBytes, h.MemTotalBytes)
}

func snapshotDiskUsage(h storage.HostPresence) string {
	if h.MetricsSampledAtUnix <= 0 {
		return ""
	}
	return formatUsage(h.DiskUsedBytes, h.DiskTotalBytes)
}

func snapshotCPUUsageBar(h storage.HostPresence) string {
	if h.MetricsSampledAtUnix <= 0 {
		return ""
	}
	return usageBar(h.CPUPercent)
}

func snapshotMemoryUsageBar(h storage.HostPresence) string {
	pct, ok := snapshotPercent(h.MetricsSampledAtUnix, h.MemUsedBytes, h.MemTotalBytes)
	if !ok {
		return ""
	}
	return usageBar(pct)
}

func snapshotDiskUsageBar(h storage.HostPresence) string {
	pct, ok := snapshotPercent(h.MetricsSampledAtUnix, h.DiskUsedBytes, h.DiskTotalBytes)
	if !ok {
		return ""
	}
	return usageBar(pct)
}

func snapshotCPUSummary(h storage.HostPresence) string {
	visual := ""
	if h.MetricsSampledAtUnix > 0 {
		visual = usageVisual(h.CPUPercent, "")
	}
	return joinNonEmpty(" · ", formatCPU(h.CPUModel, h.NumCPU), visual)
}

func snapshotMemorySummary(h storage.HostPresence) string {
	pct, ok := snapshotPercent(h.MetricsSampledAtUnix, h.MemUsedBytes, h.MemTotalBytes)
	if !ok {
		if h.MetricsSampledAtUnix > 0 && h.MemUsedBytes > 0 {
			return snapshotMemoryUsage(h)
		}
		return formatBytes(h.MemTotalBytes)
	}
	detail := fmt.Sprintf("(%s / %s)", formatBytesZero(h.MemUsedBytes), formatBytesZero(h.MemTotalBytes))
	return usageVisual(pct, detail)
}

func snapshotDiskSummary(h storage.HostPresence) string {
	pct, ok := snapshotPercent(h.MetricsSampledAtUnix, h.DiskUsedBytes, h.DiskTotalBytes)
	if !ok {
		return snapshotDiskUsage(h)
	}
	detail := fmt.Sprintf("(%s / %s)", formatBytesZero(h.DiskUsedBytes), formatBytesZero(h.DiskTotalBytes))
	return usageVisual(pct, detail)
}

func snapshotPercent(sampledAtUnix, used, total int64) (float64, bool) {
	if sampledAtUnix <= 0 || total <= 0 {
		return 0, false
	}
	if used < 0 {
		used = 0
	}
	return clampPercent(float64(used) * 100 / float64(total)), true
}

func clampPercent(pct float64) float64 {
	if math.IsNaN(pct) || pct < 0 {
		return 0
	}
	if pct > 100 {
		return 100
	}
	return pct
}

func usageVisual(pct float64, suffix string) string {
	return joinNonEmpty(" ", usageBar(pct), usagePercentText(pct), suffix)
}

func usagePercentText(pct float64) string {
	pct = clampPercent(pct)
	return fmt.Sprintf("<font color='%s'>%.1f%%</font>", usageColor(pct), pct)
}

func usageColor(pct float64) string {
	if pct >= 70 {
		return "red"
	}
	return "green"
}

func usageBar(pct float64) string {
	pct = clampPercent(pct)
	filled := int(math.Round(pct / 10))
	if filled < 0 {
		filled = 0
	}
	if filled > 10 {
		filled = 10
	}
	return fmt.Sprintf("<font color='%s'>%s</font><font color='grey'>%s</font>",
		usageColor(pct), strings.Repeat("█", filled), strings.Repeat("░", 10-filled))
}

func snapshotTimeText(unix int64) string {
	if unix <= 0 {
		return ""
	}
	return formatNotifyTime(time.Unix(unix, 0))
}

func formatUsage(used, total int64) string {
	if total <= 0 {
		if used <= 0 {
			return ""
		}
		return formatBytesZero(used)
	}
	if used < 0 {
		used = 0
	}
	pct := float64(used) * 100 / float64(total)
	return fmt.Sprintf("%s / %s (%.1f%%)", formatBytesZero(used), formatBytes(total), pct)
}

func formatBytesZero(n int64) string {
	if n <= 0 {
		return "0 B"
	}
	return formatBytes(n)
}

func joinNonEmpty(sep string, values ...string) string {
	parts := make([]string, 0, len(values))
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			parts = append(parts, v)
		}
	}
	return strings.Join(parts, sep)
}
