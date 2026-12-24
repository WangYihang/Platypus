package hardware

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/storage"
)

// oldRulesVersion is what a collector before 1.1.0 can be judged by. What a
// newer one finds the first time is then no news for alerts.
const oldRulesVersion = 1

// Health is what a disk says about itself (SMART). The numbers are pointers:
// a counter that a disk does not have is not 0.
type Health struct {
	Missing string `json:"missing,omitempty" jsonschema:"Why the disk was not asked or did not answer: not_installed, needs_root, too_old, virtual, raid_controller, standby, disabled, unsupported, offline, no_answer or old_plugin. Nothing says then that it is healthy."`
	Detail  string `json:"detail,omitempty" jsonschema:"The words of smartctl for no_answer."`
	// ReadAtUnix is set for values of an earlier collection, which are kept
	// while there are no new ones.
	ReadAtUnix       int64       `json:"read_at_unix,omitempty" jsonschema:"When the values were read, if that was not in this collection."`
	Passed           *bool       `json:"passed,omitempty" jsonschema:"The judgement of the disk itself; false when it expects to fail."`
	Temperature      *int        `json:"temperature_c,omitempty"`
	TemperatureLimit *int        `json:"temperature_limit_c,omitempty" jsonschema:"Above it the disk calls itself too hot."`
	TooHot           bool        `json:"too_hot,omitempty" jsonschema:"The disk says that it is over its limit."`
	PowerOnHours     *int64      `json:"power_on_hours,omitempty"`
	Wear             *int        `json:"wear_percent,omitempty" jsonschema:"How much of the writes it is made for were done; can be over 100."`
	Spare            *int        `json:"spare_percent,omitempty"`
	SpareLimit       *int        `json:"spare_limit_percent,omitempty"`
	CriticalWarning  int         `json:"critical_warning,omitempty" jsonschema:"The bits of NVMe."`
	MediaErrors      *int64      `json:"media_errors,omitempty"`
	Reallocated      *int64      `json:"reallocated_sectors,omitempty"`
	Pending          *int64      `json:"pending_sectors,omitempty"`
	Uncorrectable    *int64      `json:"uncorrectable_sectors,omitempty"`
	CableErrors      *int64      `json:"cable_errors,omitempty"`
	Attributes       []Attribute `json:"attributes,omitempty" jsonschema:"All values, also those that no check judges."`
	Grew             []Growth    `json:"grew,omitempty" jsonschema:"Counters that grew in the last 7 days."`
}

// Attribute is a value as the disk names it.
type Attribute struct {
	ID    int    `json:"id,omitempty" jsonschema:"The number of ATA."`
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Growth is of a counter, by its field in Health.
type Growth struct {
	Counter string `json:"counter"`
	From    int64  `json:"from"`
	AtUnix  int64  `json:"at_unix" jsonschema:"When it last grew."`
}

// missingOldPlugin: the collector is older than Health.
const missingOldPlugin = "old_plugin"

// complete says so when the collector is too old to return the health.
func (d *Disk) complete() {
	if d.Kind == "disk" && d.Health == nil {
		d.Health = &Health{Missing: missingOldPlugin}
	}
}

// NoteOldCollector says in the audit what an older collector does not
// collect: that nothing was found there must not look like good news.
func NoteOldCollector(audit *hostaudit.Audit, items []*storage.AuditItem) {
	for _, it := range items {
		if d := it.Item.(*Part).Disk; d != nil && d.Health != nil && d.Health.Missing == missingOldPlugin {
			audit.RulesVersion = oldRulesVersion
			audit.Warnings = append(audit.Warnings, hostaudit.Warning{
				Code:    "plugin_too_old",
				Message: "what disks say about themselves (SMART, temperature), Btrfs and ZFS pools and the progress of a rebuild are not known: the plugin on this host is older than 1.1.0",
			})
			return
		}
	}
}

// growthLasts is how long a counter counts as growing after it last grew. The
// next collection is an hour later: a finding must not be gone by then.
const growthLasts = 7 * 24 * 3600

// known says that the disk was asked and answered.
func (h *Health) known() bool {
	return h.Passed != nil || slices.ContainsFunc(h.counters(), func(c counter) bool { return c.value != nil })
}

type counter struct {
	name  string
	value *int64
}

// counters are those that only ever grow, or should.
func (h *Health) counters() []counter {
	return []counter{
		{"media_errors", h.MediaErrors},
		{"reallocated_sectors", h.Reallocated},
		{"pending_sectors", h.Pending},
		{"uncorrectable_sectors", h.Uncorrectable},
		{"cable_errors", h.CableErrors},
	}
}

// grew is the growth of a counter, nil when it did not grow.
func (h *Health) grew(name string) *Growth {
	if i := slices.IndexFunc(h.Grew, func(g Growth) bool { return g.Counter == name }); i >= 0 {
		return &h.Grew[i]
	}
	return nil
}

// Compare adds to the disks in items what follows from stored, the disks of
// the collection at storedAt: which counters grew, and the last values of a
// disk that has none now.
func Compare(items, stored []*storage.AuditItem, storedAt, now int64) error {
	before := make([]*Disk, 0, len(stored))
	for _, it := range stored {
		p := &Part{}
		if err := json.Unmarshal(it.Item.(json.RawMessage), p); err != nil {
			return fmt.Errorf("read a stored disk: %w", err)
		}
		if p.Disk != nil && p.Disk.Health != nil && p.Disk.Health.known() {
			before = append(before, p.Disk)
		}
	}
	for _, it := range items {
		p := it.Item.(*Part)
		if p.Disk == nil || p.Disk.Health == nil {
			continue
		}
		if i := slices.IndexFunc(before, p.Disk.is); i >= 0 {
			p.Disk.Health.follow(before[i].Health, storedAt, now)
			p.Flags = flags(p.item())
			it.Flags = p.Flags
		}
	}
	return nil
}

// is says that both are the same disk. Without root there is no serial number.
func (d *Disk) is(other *Disk) bool {
	if d.Serial != "" && other.Serial != "" {
		return d.Serial == other.Serial
	}
	return d.Device == other.Device && d.Model == other.Model
}

func (h *Health) follow(old *Health, oldAt, now int64) {
	if !h.known() {
		// A temperature of then says nothing now.
		fresh := *h
		*h = *old
		h.Missing, h.Detail = fresh.Missing, fresh.Detail
		h.Temperature, h.TemperatureLimit, h.TooHot = fresh.Temperature, fresh.TemperatureLimit, false
		h.ReadAtUnix = cmp.Or(old.ReadAtUnix, oldAt)
	}
	was := old.counters()
	h.Grew = nil
	for i, c := range h.counters() {
		if c.value == nil || was[i].value == nil || *c.value < *was[i].value {
			continue // not known, or another disk or firmware counts anew
		}
		g := old.grew(c.name)
		switch {
		case g != nil && now-g.AtUnix > growthLasts:
			g = nil
		case g != nil:
			g = &Growth{c.name, g.From, g.AtUnix}
		}
		if *c.value > *was[i].value {
			if g == nil {
				g = &Growth{Counter: c.name, From: *was[i].value}
			}
			g.AtUnix = now
		}
		if g != nil {
			h.Grew = append(h.Grew, *g)
		}
	}
}

// nvmeWarnings are the bits of Health.CriticalWarning.
var nvmeWarnings = []string{
	"few spare blocks are left", "its temperature is out of bounds", "it is not reliable any more", "it can only be read",
	"its cache is not safe when the power fails", "its persistent memory is not reliable",
}

func (d *Disk) judgeHealth(h hits) {
	d.judgeFailing(h)
	health := d.Health
	if n := max(value(health.Pending), value(health.Uncorrectable)); n > 0 {
		from := ""
		if g := cmp.Or(health.grew("pending_sectors"), health.grew("uncorrectable_sectors")); g != nil {
			from = fmt.Sprintf(" (%d before)", g.From)
		}
		h.Add("disk_unreadable_sectors", high, certain, "%s: %d sectors cannot be read%s", d.label(), n, from)
	}
	for _, c := range []struct {
		counter, rule, severity, what string
		value                         *int64
	}{
		{"media_errors", "disk_media_errors", high, "errors that it could not correct", health.MediaErrors},
		{"reallocated_sectors", "disk_reallocated_sectors", medium, "sectors replaced", health.Reallocated},
		{"cable_errors", "disk_cable_errors", low, "errors on the cable", health.CableErrors},
	} {
		if g := health.grew(c.counter); g != nil {
			h.Add(c.rule, c.severity, certain, "%s: %d %s (%d before)", d.label(), value(c.value), c.what, g.From)
		}
	}
	if w := health.Wear; w != nil && *w > 100 {
		h.Add("disk_worn", medium, certain, "%s: %d %% of the writes it is made for", d.label(), *w)
	}
	switch t, limit := health.Temperature, health.TemperatureLimit; {
	case t != nil && limit != nil && *t > *limit:
		h.Add("disk_hot", low, certain, "%s: %d °C, its limit is %d °C", d.label(), *t, *limit)
	case health.TooHot:
		h.Add("disk_hot", low, certain, "%s: over its own limit", d.label())
	}
}

func (d *Disk) judgeFailing(h hits) {
	health := d.Health
	var why []string
	for i, text := range nvmeWarnings {
		if health.CriticalWarning&(1<<i) != 0 {
			why = append(why, text)
		}
	}
	if s, limit := health.Spare, health.SpareLimit; s != nil && limit != nil && *s < *limit {
		why = append(why, fmt.Sprintf("%d %% spare, its limit is %d %%", *s, *limit))
	}
	if len(why) == 0 && (health.CriticalWarning != 0 || health.Passed != nil && !*health.Passed) {
		why = []string{"it expects to fail"}
	}
	if len(why) > 0 {
		h.Add("disk_failing", critical, certain, "%s: %s", d.label(), strings.Join(why, ", "))
	}
}

func value(n *int64) int64 {
	if n == nil {
		return 0
	}
	return *n
}
