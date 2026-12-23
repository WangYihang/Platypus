package hardware

import (
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/storage"
)

// RulesVersion changes when a rule is added or judges differently. A host's
// findings follow at its next collection.
const RulesVersion = 2

// Category is the findings' SecurityFinding.Category; with a dot it precedes
// a rule in SecurityFinding.CheckID.
const Category = "hardware"

const (
	critical = storage.SeverityCritical
	high     = storage.SeverityHigh
	medium   = storage.SeverityMedium
	low      = storage.SeverityLow
	// The host says so itself, or it was worked out.
	certain = hostaudit.ConfidenceHigh
	likely  = hostaudit.ConfidenceMedium
)

var ruleset = hostaudit.Ruleset{Prefix: Category + ".", Category: Category, Rules: []hostaudit.Rule{
	{
		ID:          "memory_uncorrected",
		Title:       "Memory had errors that could not be corrected",
		Description: "The memory controller counted errors since the start that ECC could not correct. Data may be wrong, and programs or the kernel may crash.",
		Remediation: "Find the memory module in the kernel log or the server's management log and replace it.",
	},
	{
		ID:          "disk_failing",
		Title:       "A disk says that it is failing",
		Description: "By its own measurements the disk is about to fail, has few spare blocks left, or can only be read. It may stop at any time.",
		Remediation: "Copy what matters now, then replace the disk.",
	},
	{
		ID:          "disk_unreadable_sectors",
		Title:       "A disk has sectors that cannot be read",
		Description: "The disk could not read some of its sectors. The data in them may be lost, and more often follow.",
		Remediation: "Copy what matters, then replace the disk.",
	},
	{
		ID:          "disk_media_errors",
		Title:       "A disk could not read or write data",
		Description: "In the last days an NVMe disk counted new errors that it could not correct. Data may be lost.",
		Remediation: "Copy what matters, then replace the disk.",
	},
	{
		ID:          "raid_degraded",
		Title:       "A RAID is missing a disk",
		Description: "The RAID runs without all of its disks. Depending on its level, the next disk that fails takes the data with it.",
		Remediation: "See `cat /proc/mdstat` and `mdadm --detail`, replace the disk and add it with `mdadm --add`. Make sure that it is the new disk: everything on it is overwritten.",
	},
	{
		ID:          "pool_degraded",
		Title:       "A Btrfs or ZFS pool is missing a device",
		Description: "The pool does not have all of its devices, or one has too many errors. Depending on its profile, the next one that fails takes the data with it.",
		Remediation: "See `btrfs device stats` and `btrfs filesystem show`, or `zpool status`. Replace the device with `btrfs replace` or `zpool replace`.",
	},
	{
		ID:          "disk_offline",
		Title:       "A disk is offline",
		Description: "The disk no longer answers and the kernel took it offline. File systems on it fail or are read-only.",
		Remediation: "Check the kernel log, cable and controller. Save the data and replace the disk if it fails again.",
	},
	{
		ID:          "machine_check",
		Title:       "The processor reported a hardware error",
		Description: "The kernel recorded a machine check since the start: an error in the processor, its caches, memory or a bus.",
		Remediation: "Look for \"Machine check\" or \"Hardware Error\" in the kernel log. If it comes again, have the hardware checked.",
	},
	{
		ID:          "kernel_oops",
		Title:       "The kernel had an internal error",
		Description: "The kernel hit a bug since the start (an oops) and went on. Its state may be damaged since.",
		Remediation: "Look for \"Oops\" or \"BUG\" in the kernel log, reboot, and update the kernel or the driver it names.",
	},
	{
		ID:          "memory_corrected",
		Title:       "Memory had errors that were corrected",
		Description: "The memory controller corrected errors since the start. A few are normal; a growing number announces a failing module.",
		Remediation: "Watch the number, and replace the module if it grows.",
	},
	{
		ID:          "crash_dump",
		Title:       "The kernel crashed before",
		Description: "There are dumps or logs that a crashed kernel left. They stay until someone deletes them, so the crash may be long ago.",
		Remediation: "Find the cause in them, then delete them. A dump holds the memory of the host, secrets included.",
	},
	{
		ID:          "cpu_vulnerable",
		Title:       "A weakness of the processor is not mitigated",
		Description: "The kernel says that the processor is open to an attack by which a program can read data of others. That matters most where users or guests who do not trust each other share the host.",
		Remediation: "Update the kernel and the microcode and reboot; check the kernel command line for mitigations=off. In a virtual machine, the hypervisor has to be updated too.",
	},
	{
		ID:          "oom_kills",
		Title:       "The kernel killed programs because memory ran out",
		Description: "Since the start, memory ran out in the host or within the limit of a service or container.",
		Remediation: "Look for \"Out of memory\" in the kernel log to see which program, and give it more memory or let it use less.",
	},
	{
		ID:          "raid_rebuilding",
		Title:       "A RAID is being rebuilt",
		Description: "The disks of the RAID are brought to the same state. Until that is done it is slower, and the failure of another disk may lose data.",
		Remediation: "Wait until it is done; `cat /proc/mdstat` says how long that takes.",
	},
	{
		ID:          "disk_reallocated_sectors",
		Title:       "A disk replaced bad sectors",
		Description: "In the last days the disk replaced sectors that went bad with spare ones. A few over the years are normal; a number that grows announces its end.",
		Remediation: "Make sure that there is a backup, watch the number, and replace the disk if it goes on growing.",
	},
	{
		ID:          "disk_worn",
		Title:       "A disk is worn out",
		Description: "More was written to the disk than its manufacturer made it for. Many go on working for long, but nothing is promised any more.",
		Remediation: "Plan its replacement, and make sure that there is a backup.",
	},
	{
		ID:          "disk_cable_errors",
		Title:       "Data was damaged on the way to a disk",
		Description: "In the last days the disk received data with a wrong checksum and it was sent again. That is most often the cable or its plug, not the disk.",
		Remediation: "Plug the cable of the disk in again, or replace it.",
	},
	{
		ID:          "disk_hot",
		Title:       "A disk is hotter than its limit",
		Description: "The disk is above the temperature its manufacturer allows. It slows itself down, may switch off, and lasts less long.",
		Remediation: "Check the fans, the air flow and the temperature of the room.",
	},
	{
		ID:          "reboot_pending",
		Title:       "The host waits for a reboot",
		Description: "Updates were installed that only take effect after a reboot, such as a new kernel.",
		Remediation: "Plan a reboot.",
	},
	{
		ID:          "module_unsigned",
		Title:       "A kernel module without a valid signature is loaded",
		Description: "The module was not signed by a key the kernel trusts. Drivers that were built on the host usually are not; it can also be one that hides an intruder.",
		Remediation: "Check that you know where the module comes from, with `modinfo`.",
	},
}}

// Rule returns a rule by its ID.
func Rule(id string) hostaudit.Rule { return ruleset.Rule(id) }

// Flags lists the rules.
func Flags() []string {
	out := make([]string, len(ruleset.Rules))
	for i, r := range ruleset.Rules {
		out[i] = r.ID
	}
	return out
}

// Bits of /proc/sys/kernel/tainted.
const (
	taintMachineCheck = 1 << 4
	taintDied         = 1 << 7
)

type hits = hostaudit.Hits

// Evaluate returns a finding for each rule that applies, with the places as
// evidence.
func Evaluate(items []*storage.AuditItem) []*storage.AuditFinding {
	h := hits{}
	for _, it := range items {
		it.Item.(*Part).item().judge(h)
	}
	return ruleset.Findings(h)
}

// flags are the rules that apply to one item, the most severe first.
func flags(it item) []storage.AuditFlag {
	h := hits{}
	it.judge(h)
	var out []storage.AuditFlag
	for _, r := range ruleset.Rules {
		if found := h[r.ID]; len(found) > 0 {
			out = append(out, storage.AuditFlag{Flag: r.ID, Severity: found[0].Severity})
		}
	}
	return out
}

func (*System) judge(hits) {}
func (*Node) judge(hits)   {}
func (*DIMM) judge(hits)   {}
func (*PCI) judge(hits)    {}
func (*USB) judge(hits)    {}

func (c *CPU) judge(h hits) {
	for _, v := range c.Vulnerabilities {
		if strings.HasPrefix(v.State, "Vulnerable") {
			h.Add("cpu_vulnerable", medium, certain, "%s: %s", v.Name, v.State)
		}
	}
}

func (m *Memory) judge(h hits) {
	if m.UncorrectedErrors > 0 {
		h.Add("memory_uncorrected", high, certain, "%d uncorrected errors", m.UncorrectedErrors)
	}
	if m.CorrectedErrors > 0 {
		h.Add("memory_corrected", medium, certain, "%d corrected errors", m.CorrectedErrors)
	}
}

// deadStates are those of SCSI and NVMe disks that do not come back by
// themselves.
var deadStates = []string{"offline", "transport-offline", "dead"}

func (d *Disk) judge(h hits) {
	if d.RAIDMissing > 0 {
		h.Add("raid_degraded", high, certain, "%s (%s): %d missing", d.Device, d.RAIDLevel, d.RAIDMissing)
	}
	if slices.Contains(deadStates, d.State) {
		h.Add("disk_offline", high, certain, "%s: %s", d.label(), d.State)
	}
	if d.Health != nil {
		d.judgeHealth(h)
	}
}

func (m *Module) judge(h hits) {
	if strings.Contains(m.Taints, "E") {
		h.Add("module_unsigned", low, certain, "%s", m.Module)
	}
}

func (b *Boot) judge(h hits) {
	if b.Taint&taintMachineCheck != 0 {
		h.Add("machine_check", high, certain, "the kernel is tainted with M")
	}
	if b.Taint&taintDied != 0 {
		h.Add("kernel_oops", high, certain, "the kernel is tainted with D")
	}
	for _, d := range b.CrashDumps {
		h.Add("crash_dump", medium, certain, "%s, %s", d.Path, date(d.MtimeUnix))
	}
	if b.OOMKills > 0 {
		h.Add("oom_kills", low, certain, "%d times", b.OOMKills)
	}
	switch {
	case b.RebootRequiredUnix > 0:
		h.Add("reboot_pending", low, certain, "/run/reboot-required, %s", date(b.RebootRequiredUnix))
	case b.Kernel != "" && len(b.InstalledKernels) > 0 && !slices.Contains(b.InstalledKernels, b.Kernel):
		// Its modules are gone, as after an update that replaced it.
		h.Add("reboot_pending", low, likely, "running %s, installed %s", b.Kernel, strings.Join(b.InstalledKernels, ", "))
	}
}

func date(unix int64) string { return time.Unix(unix, 0).UTC().Format("2006-01-02 15:04 UTC") }
