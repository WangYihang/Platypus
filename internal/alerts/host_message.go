package alerts

import (
	"context"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/WangYihang/Platypus/internal/storage"
)

// Settings of a channel that say more about a host than others may know,
// "true" when on.
const (
	SettingAddresses = "addresses"
	SettingPeople    = "people"
	SettingNote      = "note"
)

// maxAbout is up to how many hosts a message tells all that is known.
const maxAbout = 2

const (
	maxValue = 100 // of a text from a host, in characters
	maxNote  = 200
	maxTags  = 10
)

// hostMessage is what a message says about one host, in words but without
// any markup. What a host sent is on one line in it.
type hostMessage struct {
	online     bool
	name       string
	title      string // such as "web-01 is offline"
	top        string // project, and since when
	lead       string // that it restarted, or ""
	bad        []string
	brief      []string // the bad ones again, or what changed, in few words
	groups     []factGroup
	own        []ownPart // the text of the channel's template, in place of what is above
	href       string    // the host in the web UI
	alertsHref string    // its alerts, "" without open ones
}

// groupKind orders groups by what is left out first when there is no room.
type groupKind int

const (
	groupHost groupKind = iota
	groupHit
	groupUsage
	groupSteps
	groupChanges
)

type factGroup struct {
	kind  groupKind
	title string
	rows  []factRow
}

// factRow is a fact with its label. usage has a bar.
type factRow struct {
	label, text string
	usage       bool
	percent     int
}

func (r factRow) bad() bool { return r.usage && r.percent >= highPercent }

const barLength = 10

// bar is how many of barLength blocks are filled: one at least, and all
// only at 100%.
func (r factRow) bar() int { return min(max(r.percent*barLength/100, 1), barLength) }

// blocks is the bar as a text of fixed width.
func (r factRow) blocks() string {
	return strings.Repeat("█", r.bar()) + strings.Repeat("░", barLength-r.bar())
}

// about is what stands behind the bar.
func (r factRow) about() string {
	if r.text == "" {
		return r.label
	}
	return r.label + dot + r.text
}

// oneLine is a text of a host without line breaks and other characters that
// could make it look like more than one text, cut to limit characters.
func oneLine(s string, limit int) string {
	s = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.In(r, unicode.Zl, unicode.Zp, unicode.Cc) {
			return ' '
		}
		if unicode.In(r, unicode.Cf, unicode.Co) || r == unicode.ReplacementChar {
			return -1
		}
		return r
	}, s)), " ")
	if runes := []rune(s); len(runes) > limit {
		return string(runes[:limit-1]) + "…"
	}
	return s
}

func value(s string) string { return oneLine(s, maxValue) }

// aboutHosts prepares what m says about its hosts: everything when it is
// about one or two and nothing else, or else what is bad behind their names.
func (w *Channels) aboutHosts(ctx context.Context, ch *storage.AlertChannel, settings storage.ChannelSettings, m *message) {
	m.hosts = slices.Clone(m.hosts)
	for i := range m.hosts {
		m.hosts[i].Name = value(m.hosts[i].Name)
	}
	whole := m.onOff() <= maxAbout && m.count() == m.onOff() && len(m.hosts) == m.onOff()
	m.badOf = map[string]string{}
	c, named := m.newClock(), map[bool]int{}
	var about []hostMessage
	if whole {
		m.template = w.ownTemplate(ch, settings)
	}
	for _, h := range m.hosts {
		if named[h.Online]++; named[h.Online] > maxNamed {
			continue
		}
		var f *hostFacts
		if h.ChangedAt == 0 { // else it is no longer so
			f = w.facts(ctx, h)
		}
		if f == nil {
			whole = false
			continue
		}
		about = append(about, m.about(c, f, settings))
		m.badOf[h.ID] = strings.Join(about[len(about)-1].brief, betweens.In(m.language))
	}
	if whole {
		m.hostsAbout = about
	}
}

// about says in words what f has and the settings allow.
func (m message) about(c *clock, f *hostFacts, settings storage.ChannelSettings) hostMessage {
	a := aboutHost{message: m, clock: c, f: f, addresses: settings[SettingAddresses] != "", people: settings[SettingPeople] != "", note: settings[SettingNote] != ""}
	out := hostMessage{online: f.Online, name: value(f.Name), href: m.hostURL(f)}
	if len(f.open) > 0 {
		out.alertsHref = m.webOf(f.ProjectID) + "/alerts/list?host_id=" + url.QueryEscape(f.ID)
	}
	out.title = hostOffline.In(m.language, out.name)
	if f.Online {
		out.title = hostOnline.In(m.language, out.name)
		if f.before != nil {
			out.title = hostBack.In(m.language, out.name)
		}
	}
	out.words(&a)
	if m.template != nil {
		a.ownWords(m.template, &out)
	}
	return out
}

func (m message) hostURL(f *hostFacts) string {
	return m.webOf(f.ProjectID) + "/hosts/" + url.PathEscape(f.ID)
}

// words are the built-in ones.
func (h *hostMessage) words(a *aboutHost) {
	m, f, out := a.message, a.f, h
	out.top = shorten(oneLine(m.nameOf(f.ProjectID), maxValue), 200, plain) + dot + a.since()
	out.lead = a.restarted()
	out.bad, out.brief = a.bad()
	if f.Online {
		changes, names := a.changes()
		if out.lead != "" {
			out.brief = append(out.brief, restartedShort.In(m.language))
		}
		if len(names) > 0 {
			out.brief = append(out.brief, changedShort.In(m.language, strings.Join(names, betweens.In(m.language))))
		}
		out.add(groupChanges, titleChanges.In(m.language), changes)
		out.add(groupSteps, titleSteps.In(m.language), a.steps())
		out.add(groupUsage, titleNow.In(m.language), a.usage())
		out.add(groupHost, titleHost.In(m.language), a.hostNow())
		return
	}
	if f.usage != nil {
		out.add(groupUsage, titleUsage.In(m.language, a.at(f.usage.at)), a.usage())
	}
	out.add(groupHit, titleHit.In(m.language), a.hit())
	out.add(groupSteps, titleSteps.In(m.language), a.steps())
	out.add(groupHost, titleHost.In(m.language), a.hostBefore())
}

func (h *hostMessage) add(kind groupKind, title string, rows []factRow) {
	if len(rows) > 0 {
		h.groups = append(h.groups, factGroup{kind, title, rows})
	}
}

// fit leaves out groups, the least important first, and then the end of what
// templates made, until size is at most limit.
func fit(hosts []hostMessage, limit int, size func([]hostMessage) int) []hostMessage {
	for kind := groupHost; kind <= groupChanges && size(hosts) > limit; kind++ {
		less := slices.Clone(hosts)
		for i := range less {
			less[i].groups = slices.DeleteFunc(slices.Clone(less[i].groups), func(g factGroup) bool { return g.kind == kind })
		}
		hosts = less
	}
	for size(hosts) > limit {
		i := slices.IndexFunc(hosts, func(h hostMessage) bool { return len(h.own) > 0 })
		if i < 0 {
			break
		}
		for j := range hosts {
			if len(hosts[j].own) > len(hosts[i].own) {
				i = j
			}
		}
		hosts = slices.Clone(hosts)
		hosts[i].own = shorterOwn(hosts[i].own)
	}
	return hosts
}

// fitText is what render makes of hosts within limit bytes.
func fitText(hosts []hostMessage, limit int, render func([]hostMessage) string) string {
	return render(fit(hosts, limit, func(h []hostMessage) int { return len(render(h)) }))
}

// dot is between facts on one line.
const dot = " · "

// aboutHost writes the facts of a host in the words of a message.
type aboutHost struct {
	message
	*clock
	f                       *hostFacts
	addresses, people, note bool
}

// since says since when, and for how long.
func (a *aboutHost) since() string {
	l, at := a.message.language, a.f.at()
	switch {
	case !a.f.Online:
		return lastSeenAgo.In(l, a.at(at), lasted(l, a.message.now.Sub(at)))
	case a.f.before != nil:
		gone := a.f.before.LastSeenAt
		return wasOfflineFor.In(l, lasted(l, at.Sub(gone)), a.span(gone, at))
	}
	return onlineAt.In(l, a.at(at))
}

func (a *aboutHost) restarted() string {
	if !a.f.restarted() {
		return ""
	}
	return hostRestarted.In(a.message.language, a.at(time.Unix(a.f.host.BootTimeUnix, 0)))
}

// maxBad is how many file systems, and services, are named.
const maxBad = 3

func (a *aboutHost) bad() (long, short []string) {
	add := func(one, brief string) { long, short = append(long, one), append(short, brief) }
	if a.f.usage != nil {
		a.badDisks(add)
	}
	a.badMemory(add)
	a.badServices(add)
	a.openAlerts(add)
	return long, short
}

func (a *aboutHost) badDisks(add func(one, brief string)) {
	l := a.message.language
	full := fullDisks(a.f.usage.disks)
	for _, d := range full[:min(len(full), maxBad)] {
		text := diskHigh
		if d.percent >= 100 {
			text = diskFull
		}
		add(text.In(l, value(d.name), d.percent), diskShort.In(l, value(d.name), d.percent))
	}
}

func (a *aboutHost) badMemory(add func(one, brief string)) {
	l, memory, swap := a.message.language, 0, 0
	if u := a.f.usage; u != nil {
		memory, _ = percentOf(u.memory)
		swap, _ = percentOf(u.swap)
	}
	killed := oomBeforeOffline
	if a.f.Online {
		killed = oomSinceOnline
	}
	switch n := a.f.oomKills; {
	case memory >= highPercent && n > 0:
		add(memoryHigh.In(l, memory)+comma.In(l)+killed.in(l, n), memoryShort.In(l, memory))
	case memory >= highPercent:
		add(memoryHigh.In(l, memory), memoryShort.In(l, memory))
	case n > 0:
		add(killed.in(l, n), oomShort.In(l))
	}
	if swap >= highPercent {
		add(swapHigh.In(l, swap), swapShort.In(l, swap))
	}
}

func (a *aboutHost) badServices(add func(one, brief string)) {
	l := a.message.language
	for i, p := range a.f.services {
		if i == maxBad {
			more := moreServices.in(l, len(a.f.services)-maxBad)
			add(more, more)
			return
		}
		text := serviceFailed
		if looping(p) {
			text = serviceLoops
		}
		add(a.aged(text.In(l, value(p.Name)), time.Unix(p.SeenAt, 0)), serviceShort.In(l, value(p.Name)))
	}
}

// aged says from when a value is that is not fresh.
func (a *aboutHost) aged(text string, read time.Time) string {
	if a.f.at().Sub(read) < usageFresh {
		return text
	}
	return readAtTime.In(a.message.language, text, a.at(read))
}

func (a *aboutHost) openAlerts(add func(one, brief string)) {
	if len(a.f.open) == 0 {
		return
	}
	l, by, all, taken := a.message.language, map[string]int{}, 0, false
	var names []string
	for _, o := range a.f.open {
		by[o.Severity] += o.N
		all += o.N
		taken = taken || o.Taken
		if name := value(o.TakenByName); name != "" && a.people && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	var parts []string
	for _, severity := range Severities {
		if n := by[severity]; n > 0 {
			parts = append(parts, ofSeverity.In(l, severityWord(l, severity), n))
		}
	}
	text := alertsOpen.in(l, all) + colon.In(l) + strings.Join(parts, betweens.In(l))
	switch {
	case len(names) > 0:
		text += stop.In(l) + strings.TrimRight(takenBy.In(l, a.someNames(names)), ".。")
	case taken:
		text += stop.In(l) + strings.TrimRight(takenByOne.In(l), ".。")
	}
	add(text, alertsShort.in(l, all))
}

// changes also returns the names of what changed.
func (a *aboutHost) changes() (rows []factRow, names []string) {
	before, now := a.f.before, a.f.host
	if before == nil {
		return nil, nil
	}
	l := a.message.language
	add := func(label, was, is string) {
		if was = value(was); was != "" && is != "" && was != value(is) {
			rows = append(rows, factRow{label: label, text: was + " → " + value(is)})
			names = append(names, label)
		}
	}
	add(labelSystem.In(l), systemName(before.Platform, before.OS, before.PlatformVersion), systemName(now.Platform, now.OS, now.PlatformVersion))
	add(labelKernel.In(l), before.KernelVersion, now.KernelVersion)
	add(labelAgent, before.BuildVersion, now.BuildVersion)
	if before.NumCPU > 0 && now.NumCPU > 0 {
		add(labelCPUs.In(l), fmt.Sprint(before.NumCPU), fmt.Sprint(now.NumCPU))
	}
	if a.f.otherMemory() {
		add(labelMemory.In(l), gib(before.MemTotalBytes)+" GiB", gib(now.MemTotalBytes)+" GiB")
	}
	if a.addresses {
		add(labelAddress.In(l), before.PrimaryIP, now.PrimaryIP)
		add(labelPublic.In(l), before.PublicIPv4, now.PublicIPv4)
	}
	return rows, names
}

func (a *aboutHost) steps() []factRow {
	l := a.message.language
	var rows []factRow
	for _, s := range a.f.steps {
		who := ""
		if a.people {
			who = value(s.Username)
		}
		var what string
		switch {
		case s.Kind != storage.WorkTask:
			what = stepWords[s.Kind].in(l, who)
		case s.Automatic && s.Script != "" && a.people:
			what = scriptByItself.In(l, value(s.Script))
		case s.Automatic:
			what = taskByItself.In(l)
		case s.Script != "" && a.people:
			what = stepScript.in(l, who, value(s.Script))
		default:
			what = stepTask.in(l, who, l.Word("task_kind", s.TaskKind, strings.ReplaceAll(s.TaskKind, "_", " ")))
		}
		rows = append(rows, factRow{label: a.at(s.At), text: what})
	}
	return rows
}

func (a *aboutHost) usage() []factRow {
	u, l := a.f.usage, a.message.language
	if u == nil {
		return nil
	}
	var rows []factRow
	add := func(label string, percent float64, text string) {
		if p, ok := percentOf(percent); ok {
			rows = append(rows, factRow{label: label, text: text, usage: true, percent: p})
		}
	}
	load := ""
	if !math.IsNaN(u.load) && a.f.host.NumCPU > 0 {
		load = loadOf.in(l, a.f.host.NumCPU, u.load)
	}
	add("CPU", u.cpu, load)
	memory := ""
	if u.memoryInstalled > 0 {
		memory = gib(u.memoryUsed) + " / " + gib(u.memoryInstalled) + " GiB"
	}
	add(labelMemory.In(l), u.memory, memory)
	if u.swap >= 1 {
		add(labelSwap.In(l), u.swap, "")
	}
	if name, percent := fullest(u.disks); name != "" {
		add(value(name), percent, "")
	}
	if ms := a.f.host.LatencyMS; ms != nil && a.f.Online {
		rows = append(rows, factRow{label: labelLatency.In(l), text: fmt.Sprintf("%d ms", *ms)})
	}
	return rows
}

func (a *aboutHost) hit() []factRow {
	rows := a.tagRow(nil)
	if n := a.f.running; n > 0 {
		rows = append(rows, factRow{label: labelContainers.In(a.message.language), text: a.aged(runningNow.in(a.message.language, n), a.f.readAt)})
	}
	return rows
}

func (a *aboutHost) tagRow(rows []factRow) []factRow {
	var tags []string
	for i, t := range a.f.tags {
		if i == maxTags {
			tags = append(tags, "…")
			break
		}
		tag := t.Key
		if t.Value != "" {
			tag += "=" + t.Value
		}
		tags = append(tags, value(tag))
	}
	return appendFact(rows, labelTags.In(a.message.language), tags...)
}

// appendFact adds the parts that there are.
func appendFact(rows []factRow, label string, parts ...string) []factRow {
	parts = slices.DeleteFunc(parts, func(p string) bool { return p == "" })
	if len(parts) == 0 {
		return rows
	}
	return append(rows, factRow{label: label, text: strings.Join(parts, dot)})
}

func (a *aboutHost) hostBefore() []factRow {
	h, l := a.f.host, a.message.language
	kernel := ""
	if h.KernelVersion != "" {
		kernel = labelKernel.In(l) + " " + value(h.KernelVersion)
	}
	rows := appendFact(nil, labelSystem.In(l), value(systemName(h.Platform, h.OS, h.PlatformVersion)), value(h.Arch), kernel)
	rows = appendFact(rows, labelHardware.In(l), a.hardware()...)
	rows = appendFact(rows, labelUptime.In(l), a.uptime())
	rows = appendFact(rows, labelAgent, value(h.BuildVersion))
	if a.addresses {
		rows = appendFact(rows, labelAddress.In(l), a.addressParts()...)
	}
	if a.note {
		rows = appendFact(rows, labelNote.In(l), oneLine(a.f.note, maxNote))
	}
	return rows
}

func (a *aboutHost) uptime() string {
	booted := a.f.host.BootTimeUnix
	if up := a.f.at().Sub(time.Unix(booted, 0)); booted > 0 && up >= time.Minute {
		return lasted(a.message.language, up)
	}
	return ""
}

func (a *aboutHost) hostNow() []factRow {
	h, l := a.f.host, a.message.language
	rows := appendFact(nil, labelSystem.In(l), value(systemName(h.Platform, h.OS, h.PlatformVersion)), value(h.Arch))
	rows = appendFact(rows, labelHardware.In(l), a.hardware()...)
	rows = a.tagRow(rows)
	if a.f.updates > 0 {
		rows = appendFact(rows, labelUpdates.In(l), notInstalled.in(l, a.f.updates))
	}
	return rows
}

func (a *aboutHost) hardware() []string {
	h, l := a.f.host, a.message.language
	var parts []string
	if word, ok := machineWords[h.MachineType]; ok {
		parts = append(parts, word.In(l))
	}
	parts = append(parts, productName(value(h.ProductVendor), value(h.ProductName)))
	if h.NumCPU > 0 {
		parts = append(parts, someCPUs.in(l, h.NumCPU))
	}
	return parts
}

// productName is such as "Amazon EC2 c5.xlarge", or "" for a placeholder that a
// maker of boards left.
func productName(vendor, name string) string {
	for _, junk := range []string{"o.e.m", "system product name", "default string", "not specified"} {
		if strings.Contains(strings.ToLower(name), junk) {
			return ""
		}
	}
	vendor = strings.TrimRight(strings.TrimSuffix(vendor, "Inc."), " ,")
	if name == "" || vendor == "" || strings.HasPrefix(strings.ToLower(name), strings.ToLower(vendor)) {
		return name
	}
	return vendor + " " + name
}

func (a *aboutHost) addressParts() []string {
	h := a.f.host
	public, info := a.public()
	if public == "" {
		return []string{value(h.PrimaryIP)}
	}
	out := publicAddress.In(a.message.language, value(public))
	if place := placeOf(info); place != "" {
		out = inZone.In(a.message.language, out, place)
	}
	return []string{value(h.PrimaryIP), out}
}

type fullDisk struct {
	name    string
	percent int
}

// fullDisks are those at highPercent and more, the fullest first.
func fullDisks(disks map[string]float64) []fullDisk {
	var out []fullDisk
	for name, p := range disks {
		if p >= highPercent {
			out = append(out, fullDisk{name, int(p)})
		}
	}
	slices.SortFunc(out, func(a, b fullDisk) int {
		if a.percent != b.percent {
			return b.percent - a.percent
		}
		return strings.Compare(a.name, b.name)
	})
	return out
}

// percentOf is p rounded down, so that 100% is full; false when unknown.
func percentOf(p float64) (int, bool) {
	if math.IsNaN(p) {
		return 0, false
	}
	return min(max(int(p), 0), 100), true
}

func gib(bytes int64) string { return fmt.Sprintf("%.1f", float64(bytes)/(1<<30)) }
