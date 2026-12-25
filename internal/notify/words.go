package notify

import (
	"strings"

	"github.com/WangYihang/Platypus/internal/translate"
)

// The words of the built-in messages of the server's own bot.
var (
	hostOnline     = translate.Both("[Platypus] Host online", "[Platypus] 主机上线")
	hostOffline    = translate.Both("[Platypus] Host offline", "[Platypus] 主机下线")
	hostsOnline    = translate.Both("[Platypus] %d hosts online", "[Platypus] %d 台主机上线")
	hostsOffline   = translate.Both("[Platypus] %d hosts offline", "[Platypus] %d 台主机下线")
	hostsBody      = translate.Both("Hosts: %s\nProject: %s\nTime: %s", "主机: %s\n项目: %s\n时间: %s")
	betweenHosts   = translate.Both(", ", "、")
	hostsAndOthers = translate.Both("%[1]s and %[3]d more", "%[1]s 等 %[2]d 台")
	viewHost       = translate.Both("View host", "查看主机")
	viewHosts      = translate.Both("View hosts", "查看主机")
)

// presenceLines are those of the built-in body: a label, its value, and when
// there is one, always for "".
var presenceLines = []struct {
	label       translate.Text
	value, when string
}{
	{translate.Both("Host", "主机"), "{{.Host}}", ""},
	{translate.Both("Project", "项目"), "{{.Project}}", ".Project"},
	{translate.Both("System", "系统"), "{{.SystemText}}{{if .KernelVersion}} · {{.KernelVersion}}{{end}}", ".SystemText"},
	{translate.Both("CPU", "CPU"), "{{.CPUSummary}}", ".CPUSummary"},
	{translate.Both("Memory", "内存"), "{{.MemorySummary}}", ".MemorySummary"},
	{translate.Both("Disk", "磁盘"), "{{.DiskSummary}}", ".DiskSummary"},
	{translate.Both("Usage as of", "资源快照"), "{{.MetricsTimeText}}", ".MetricsTimeText"},
	{translate.Both("Agent", "Agent"), "{{.AgentText}}", ".AgentText"},
	{translate.Both("User", "用户"), "{{.CurrentUser}}", ".CurrentUser"},
	{translate.Both("IP", "IP"), "{{.PrimaryIPText}}", ".PrimaryIP"},
	{translate.Both("Public IP", "公网 IP"), "{{.PublicAddressText}}", "and .PublicAddress (ne .PublicAddress .PrimaryIP)"},
	{translate.Both("Uptime", "已运行"), "{{.UptimeText}}", "and .Online .UptimeText"},
	{translate.Both("Last seen", "最后在线"), "{{.LastSeenText}}", "and (not .Online) .LastSeenText"},
	{translate.Both("Time", "时间"), "{{.AtText}}", ""},
}

func defaultPresenceBody(l translate.Language) string {
	var b strings.Builder
	for _, line := range presenceLines {
		text := "\n**" + line.label.In(l) + "**: " + line.value
		if line.when != "" {
			text = "{{if " + line.when + "}}" + text + "{{end}}"
		}
		b.WriteString(text)
	}
	return b.String()
}

func presenceTitle(l translate.Language, online bool) string {
	if online {
		return hostOnline.In(l)
	}
	return hostOffline.In(l)
}
