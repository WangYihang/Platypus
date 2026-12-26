package alerts

import (
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/ipinfo"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/translate"
)

// templateField is what a template may say of a host. Its texts are on one
// line, "" for what is not known.
type templateField struct {
	needs string // the setting of the channel without which it does not exist
	of    func(*aboutHost) any
}

func text(of func(*aboutHost) string) templateField {
	return templateField{of: func(a *aboutHost) any { return of(a) }}
}

func address(of func(*aboutHost) string) templateField {
	return templateField{SettingAddresses, func(a *aboutHost) any { return of(a) }}
}

const fieldOnline, fieldURL = "Online", "URL"

// templateFields have the names that the templates of the server's own bot had.
var templateFields = map[string]templateField{
	fieldOnline:       {of: func(a *aboutHost) any { return a.f.Online }},
	fieldURL:          text(func(a *aboutHost) string { return a.hostURL(a.f) }),
	"Host":            text(func(a *aboutHost) string { return value(a.f.Name) }),
	"Hostname":        text(func(a *aboutHost) string { return value(a.f.host.Hostname) }),
	"Project":         text(func(a *aboutHost) string { return value(a.nameOf(a.f.ProjectID)) }),
	"AtText":          text(func(a *aboutHost) string { return a.at(a.f.at()) }),
	"LastSeenText":    text(func(a *aboutHost) string { return a.at(a.f.gone()) }),
	"OfflineFor":      text((*aboutHost).offlineFor),
	"Bad":             text(func(a *aboutHost) string { long, _ := a.bad(); return a.joined(long) }),
	"Changes":         text((*aboutHost).changesText),
	"Before":          text(func(a *aboutHost) string { return a.joinedRows(a.steps(), " ") }),
	"SystemText":      text(func(a *aboutHost) string { return dotted(a.system(), value(a.f.host.Arch)) }),
	"OSText":          text((*aboutHost).system),
	"ArchText":        text(func(a *aboutHost) string { return value(a.f.host.Arch) }),
	"KernelVersion":   text(func(a *aboutHost) string { return value(a.f.host.KernelVersion) }),
	"CPUText":         text((*aboutHost).cpuText),
	"MemoryText":      text((*aboutHost).memoryText),
	"CPUSummary":      text(func(a *aboutHost) string { return a.usageOf(usageCPU) }),
	"MemorySummary":   text(func(a *aboutHost) string { return a.usageOf(usageMemory) }),
	"DiskSummary":     text((*aboutHost).diskText),
	"MetricsTimeText": text((*aboutHost).usageTime),
	"UptimeText":      text((*aboutHost).uptime),
	"AgentText":       text(func(a *aboutHost) string { return value(a.f.host.BuildVersion) }),

	"Note":      {SettingNote, func(a *aboutHost) any { return oneLine(a.f.note, maxNote) }},
	"PrimaryIP": address(func(a *aboutHost) string { return value(a.f.host.PrimaryIP) }),
	"PrimaryIPText": address(func(a *aboutHost) string {
		return withPlace(value(a.f.host.PrimaryIP), ipinfo.Lookup(a.f.host.PrimaryIP))
	}),
	"PublicAddress":     address(func(a *aboutHost) string { ip, _ := a.public(); return value(ip) }),
	"PublicAddressText": address(func(a *aboutHost) string { ip, info := a.public(); return withPlace(value(ip), info) }),
	"Location":          address(func(a *aboutHost) string { _, info := a.public(); return placeOf(info) }),
	"ISP":               address(func(a *aboutHost) string { _, info := a.public(); return value(info.ISP) }),
}

var manyThings = translate.Both("; ", "；")

func (a *aboutHost) joined(parts []string) string {
	return strings.Join(parts, manyThings.In(a.message.language))
}

func (a *aboutHost) joinedRows(rows []factRow, between string) string {
	parts := make([]string, len(rows))
	for i, r := range rows {
		parts[i] = strings.ReplaceAll(r.label+between+r.text, "） ", "）")
	}
	return a.joined(parts)
}

func dotted(parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(p string) bool { return p == "" }), dot)
}

// gone is when the host was last seen before it was offline, if that is known.
func (f *hostFacts) gone() time.Time {
	if f.before != nil {
		return f.before.LastSeenAt
	}
	return f.at()
}

func (a *aboutHost) offlineFor() string {
	switch {
	case !a.f.Online:
		return lasted(a.message.language, a.message.now.Sub(a.f.at()))
	case a.f.before != nil:
		return lasted(a.message.language, a.f.at().Sub(a.f.gone()))
	}
	return ""
}

func (a *aboutHost) changesText() string {
	var parts []string
	if again := a.restarted(); again != "" {
		parts = append(parts, again)
	}
	rows, _ := a.changes()
	if len(rows) > 0 {
		parts = append(parts, a.joinedRows(rows, colon.In(a.message.language)))
	}
	return a.joined(parts)
}

func (a *aboutHost) system() string {
	h := a.f.host
	return value(systemName(h.Platform, h.OS, h.PlatformVersion))
}

func (a *aboutHost) cpuText() string {
	cpus := ""
	if n := a.f.host.NumCPU; n > 0 {
		cpus = someCPUs.in(a.message.language, n)
	}
	return dotted(value(a.f.host.CPUModel), cpus)
}

func (a *aboutHost) memoryText() string {
	if a.f.host.MemTotalBytes <= 0 {
		return ""
	}
	return gib(a.f.host.MemTotalBytes) + " GiB"
}

// Rows of usage.
const usageCPU, usageMemory = "cpu", "memory"

func (a *aboutHost) usageOf(what string) string {
	label := "CPU"
	if what == usageMemory {
		label = labelMemory.In(a.message.language)
	}
	for _, r := range a.usage() {
		if r.usage && r.label == label {
			return r.plain()
		}
	}
	return ""
}

func (a *aboutHost) diskText() string {
	if a.f.usage == nil {
		return ""
	}
	name, percent := fullest(a.f.usage.disks)
	p, known := percentOf(percent)
	if name == "" || !known {
		return ""
	}
	return value(name) + " " + fmt.Sprintf("%d%%", p)
}

func (a *aboutHost) usageTime() string {
	if a.f.usage == nil {
		return ""
	}
	return a.at(a.f.usage.at)
}

func (a *aboutHost) public() (string, ipinfo.Info) {
	h := a.f.host
	return ipinfo.Public(h.PublicIPv4, h.PublicIPv6, h.PublicIP, h.EgressIP)
}

func placeOf(info ipinfo.Info) string {
	var place []string
	for _, p := range []string{info.Country, info.Province, info.City} {
		if p = value(p); p != "" && !slices.Contains(place, p) {
			place = append(place, p)
		}
	}
	return strings.Join(place, dot)
}

func withPlace(ip string, info ipinfo.Info) string {
	if where := dotted(placeOf(info), value(info.ISP)); ip != "" && where != "" {
		return ip + " (" + where + ")"
	}
	return ip
}

// The built-in template, for who wants to change some of it.
var (
	defaultTitle = translate.Both("{{.Host}} {{if .Online}}is back online{{else}}is offline{{end}}", "{{.Host}} {{if .Online}}恢复在线{{else}}离线{{end}}")
	defaultText  = translate.Both(`{{if .Bad}}Problems: {{.Bad}}
{{end}}{{if .Changes}}Changed: {{.Changes}}
{{end}}{{if .Before}}Done before: {{.Before}}
{{end}}Last seen: {{.LastSeenText}}{{if .OfflineFor}}, offline for {{.OfflineFor}}{{end}}
{{if .CPUSummary}}CPU: {{.CPUSummary}}
{{end}}{{if .MemorySummary}}Memory: {{.MemorySummary}}
{{end}}{{if .DiskSummary}}Fullest disk: {{.DiskSummary}}
{{end}}System: {{.SystemText}}`,
		`{{if .Bad}}问题：{{.Bad}}
{{end}}{{if .Changes}}变化：{{.Changes}}
{{end}}{{if .Before}}此前的操作：{{.Before}}
{{end}}最后在线：{{.LastSeenText}}{{if .OfflineFor}}，离线时长 {{.OfflineFor}}{{end}}
{{if .CPUSummary}}CPU：{{.CPUSummary}}
{{end}}{{if .MemorySummary}}内存：{{.MemorySummary}}
{{end}}{{if .DiskSummary}}使用率最高的磁盘：{{.DiskSummary}}
{{end}}系统：{{.SystemText}}`)
)

// DefaultTemplate says about what the built-in message says.
func DefaultTemplate(l translate.Language) storage.HostTemplate {
	return storage.HostTemplate{Title: defaultTitle.In(l), Text: defaultText.In(l)}
}

// ownWords has out say what t makes of its host, with the project and the link
// as always.
func (a *aboutHost) ownWords(t *hostTemplate, out *hostMessage) {
	run := func(step templateStep) []ownPart {
		r := &templateRun{field: func(name string) any {
			a.named = false // each time says its zone, as the author chooses their order
			return templateFields[name].of(a)
		}}
		step(r)
		return r.out
	}
	if title := oneLine(plainOwn(run(t.title)), MaxTemplateTitle); title != "" {
		out.title = title
	}
	out.top = shorten(oneLine(a.nameOf(a.f.ProjectID), maxValue), 200, plain)
	out.lead, out.bad, out.brief, out.groups = "", nil, nil, nil
	out.own = linked(run(t.text), out.href)
}

// ownTemplate is the one of ch. One that cannot be used any more is as none.
func (w *Channels) ownTemplate(ch *storage.AlertChannel, settings storage.ChannelSettings) *hostTemplate {
	if ch.HostTemplate == (storage.HostTemplate{}) {
		return nil
	}
	t, problem := compileTemplate(ch.HostTemplate, func(s string) bool { return settings[s] != "" })
	if problem != nil {
		w.logger.Warn("template not used", slog.String("channel_id", ch.ID), slog.String("error", problem.Error()))
		return nil
	}
	return t
}
