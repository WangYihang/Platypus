package hardware

import (
	"cmp"
	"fmt"

	"github.com/WangYihang/Platypus/internal/hostaudit"
)

// Array is several disks as one: md, Btrfs or ZFS.
type Array struct {
	Array      string        `json:"name"`
	Kind       string        `json:"kind" jsonschema:"md, btrfs or zfs."`
	UUID       string        `json:"uuid,omitempty" jsonschema:"Of a Btrfs file system."`
	Level      string        `json:"level,omitempty"`
	State      string        `json:"state,omitempty" jsonschema:"As the kernel says it, such as clean for md or DEGRADED for ZFS."`
	Devices    int           `json:"devices,omitempty" jsonschema:"How many it should have; not known for ZFS."`
	Missing    int           `json:"missing,omitempty"`
	Members    []ArrayMember `json:"members,omitempty"`
	Action     string        `json:"action,omitempty" jsonschema:"What md is doing: resync, recover, reshape, check or repair."`
	Progress   *int          `json:"progress_percent,omitempty"`
	Mismatches int64         `json:"mismatches,omitempty" jsonschema:"Sectors that differed at the last check of md."`
}

func (a *Array) name() string                    { return a.Array }
func (*Array) private() []hostaudit.PrivateValue { return nil }

func (a *Array) judge(h hits) {
	switch {
	// A missing disk of md is judged at its block device, which older
	// collectors return too.
	case a.Kind == "md" && a.State == "broken":
		h.Add("raid_degraded", high, certain, "%s (%s): broken", a.Array, a.Level)
	case a.Kind == "btrfs" && a.Missing > 0:
		h.Add("pool_degraded", high, certain, "%s (Btrfs): %d of %d devices missing", a.Array, a.Missing, a.Devices)
	case a.Kind == "zfs" && a.State != "ONLINE":
		h.Add("pool_degraded", high, certain, "%s (ZFS): %s", a.Array, cmp.Or(a.State, "state not known"))
	}
	// The others, check and repair, only look for errors.
	if a.Action == "resync" || a.Action == "recover" || a.Action == "reshape" {
		progress := ""
		if a.Progress != nil {
			progress = fmt.Sprintf(", %d%% done", *a.Progress)
		}
		h.Add("raid_rebuilding", low, certain, "%s (%s): %s%s", a.Array, a.Level, a.Action, progress)
	}
}

// ArrayMember is a device of an array.
type ArrayMember struct {
	Name   string `json:"name"`
	State  string `json:"state,omitempty"`
	Errors int64  `json:"errors,omitempty"`
}
