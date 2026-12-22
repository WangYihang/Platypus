// Package hardware holds the hardware of a host and the state of its kernel
// as the server keeps them (#449), and the rules that turn them into health
// findings. Collecting is internal/inventory's job.
package hardware

import (
	"encoding/json"
	"fmt"
	"strconv"
)

// Item is one part of a host's hardware. Its values come from the host.
type Item interface {
	// Name tells it from the others of its type.
	Name() string
	// Private are its values that need inventory:secrets: they identify the
	// machine or a part of it, or may hold a credential.
	Private() []*string
	// judge says what is wrong with it.
	judge(hits)
}

// Types of items, in the order the collector returns them, each with a new
// one.
var types = []struct {
	name string
	item func() Item
}{
	{"boot", func() Item { return new(Boot) }},
	{"cpu", func() Item { return new(CPU) }},
	{"dimm", func() Item { return new(DIMM) }},
	{"memory", func() Item { return new(Memory) }},
	{"node", func() Item { return new(Node) }},
	{"system", func() Item { return new(System) }},
	{"pci", func() Item { return new(PCI) }},
	{"usb", func() Item { return new(USB) }},
	{"disk", func() Item { return new(Disk) }},
	{"module", func() Item { return new(Module) }},
}

// Types lists the types of items.
func Types() []string {
	out := make([]string, len(types))
	for i, t := range types {
		out[i] = t.name
	}
	return out
}

// Parse reads an item as the collector returned it.
func Parse(kind string, raw json.RawMessage) (Item, error) {
	for _, t := range types {
		if t.name == kind {
			it := t.item()
			return it, json.Unmarshal(raw, it)
		}
	}
	return nil, fmt.Errorf("unknown hardware item %q", kind)
}

// System is the machine with its board and firmware.
type System struct {
	Vendor        string `json:"vendor,omitempty"`
	Product       string `json:"product,omitempty" jsonschema:"The model; in a cloud often the instance type."`
	Version       string `json:"version,omitempty"`
	Serial        string `json:"serial,omitempty"`
	UUID          string `json:"uuid,omitempty"`
	BoardVendor   string `json:"board_vendor,omitempty"`
	Board         string `json:"board,omitempty"`
	BoardVersion  string `json:"board_version,omitempty"`
	BoardSerial   string `json:"board_serial,omitempty"`
	ChassisType   int    `json:"chassis_type,omitempty" jsonschema:"The number of the SMBIOS specification, such as 23 for a rack server."`
	ChassisSerial string `json:"chassis_serial,omitempty"`
	BIOSVendor    string `json:"bios_vendor,omitempty"`
	BIOSVersion   string `json:"bios_version,omitempty"`
	BIOSDate      string `json:"bios_date,omitempty"`
}

// CPU sums up all processors. Sockets and Cores are 0 when the host does not
// tell, as on ARM.
type CPU struct {
	Model           string          `json:"model,omitempty"`
	Vendor          string          `json:"vendor,omitempty"`
	Sockets         int             `json:"sockets,omitempty"`
	Cores           int             `json:"cores,omitempty"`
	Threads         int             `json:"threads,omitempty"`
	Microcode       string          `json:"microcode,omitempty"`
	Vulnerabilities []Vulnerability `json:"vulnerabilities,omitempty"`
}

// Vulnerability is a weakness of processors and what the kernel says about
// it here.
type Vulnerability struct {
	Name  string `json:"name"`
	State string `json:"state"`
}

// Memory is all memory of the host.
type Memory struct {
	TotalBytes        int64 `json:"total_bytes,omitempty"`
	SwapBytes         int64 `json:"swap_bytes,omitempty"`
	ErrorsCounted     bool  `json:"errors_counted,omitempty" jsonschema:"Whether the kernel counts memory errors (ECC); without it their numbers say nothing."`
	CorrectedErrors   int64 `json:"corrected_errors,omitempty"`
	UncorrectedErrors int64 `json:"uncorrected_errors,omitempty"`
}

// Node is a NUMA node of a host that has several.
type Node struct {
	ID         int    `json:"id"`
	CPUs       string `json:"cpus,omitempty"`
	TotalBytes int64  `json:"total_bytes,omitempty"`
}

// DIMM is a slot for a memory module.
type DIMM struct {
	Locator      string `json:"locator,omitempty"`
	Bank         string `json:"bank,omitempty"`
	SizeBytes    int64  `json:"size_bytes" jsonschema:"0 for an empty slot."`
	Kind         string `json:"kind,omitempty"`
	SpeedMTs     int    `json:"speed_mts,omitempty"`
	Manufacturer string `json:"manufacturer,omitempty"`
	PartNumber   string `json:"part_number,omitempty"`
	Serial       string `json:"serial,omitempty"`
}

// PCI is a PCI device.
type PCI struct {
	Address     string `json:"address"`
	Class       string `json:"class,omitempty"`
	ClassName   string `json:"class_name,omitempty"`
	VendorID    string `json:"vendor_id,omitempty"`
	DeviceID    string `json:"device_id,omitempty"`
	SubsystemID string `json:"subsystem_id,omitempty"`
	Vendor      string `json:"vendor,omitempty" jsonschema:"Empty when the host has no pci.ids."`
	Device      string `json:"device,omitempty"`
	Driver      string `json:"driver,omitempty"`
}

// USB is a USB device or hub.
type USB struct {
	Address   string `json:"address"`
	VendorID  string `json:"vendor_id,omitempty"`
	ProductID string `json:"product_id,omitempty"`
	Vendor    string `json:"vendor,omitempty"`
	Product   string `json:"product,omitempty"`
	Serial    string `json:"serial,omitempty"`
	SpeedMbps string `json:"speed_mbps,omitempty"`
}

// Disk is a block device that is no partition.
type Disk struct {
	Device      string      `json:"name"`
	Kind        string      `json:"kind" jsonschema:"disk, raid, mapper, loop or virtual."`
	MappedName  string      `json:"mapped_name,omitempty"`
	Vendor      string      `json:"vendor,omitempty"`
	Model       string      `json:"model,omitempty"`
	Serial      string      `json:"serial,omitempty"`
	SizeBytes   int64       `json:"size_bytes,omitempty"`
	Removable   bool        `json:"removable,omitempty"`
	ReadOnly    bool        `json:"read_only,omitempty"`
	Rotational  bool        `json:"rotational,omitempty" jsonschema:"What the kernel assumes; virtual disks are often said to rotate."`
	State       string      `json:"state,omitempty"`
	RAIDLevel   string      `json:"raid_level,omitempty"`
	RAIDMissing int         `json:"raid_missing,omitempty" jsonschema:"How many disks of the RAID are missing."`
	Partitions  []Partition `json:"partitions,omitempty"`
}

// Partition is a part of a disk.
type Partition struct {
	Name      string `json:"name"`
	SizeBytes int64  `json:"size_bytes,omitempty"`
}

// Module is a loaded kernel module.
type Module struct {
	Module     string      `json:"name"`
	SizeBytes  int64       `json:"size_bytes,omitempty"`
	UsedBy     []string    `json:"used_by,omitempty"`
	Taints     string      `json:"taints,omitempty" jsonschema:"Letters of the kernel: P proprietary, O out of tree, E unsigned."`
	Parameters []Parameter `json:"parameters,omitempty"`
	Truncated  bool        `json:"truncated,omitempty"`
}

// Parameter is a setting of a module.
type Parameter struct {
	Name  string `json:"name"`
	Value string `json:"value,omitempty"`
	// Withheld: the collector kept the value on the host.
	Withheld bool `json:"withheld,omitempty" jsonschema:"The value stayed on the host: the name is like that of a credential."`
}

// Boot is the running kernel and what happened since it started.
type Boot struct {
	BootID             string      `json:"boot_id,omitempty"`
	BootedAtUnix       int64       `json:"booted_at_unix,omitempty"`
	Kernel             string      `json:"kernel,omitempty"`
	CommandLine        string      `json:"command_line,omitempty"`
	Taint              uint64      `json:"taint,omitempty" jsonschema:"The bits of /proc/sys/kernel/tainted."`
	OOMKills           int64       `json:"oom_kills,omitempty"`
	InstalledKernels   []string    `json:"installed_kernels,omitempty"`
	RebootRequiredUnix int64       `json:"reboot_required_unix,omitempty"`
	CrashDumps         []CrashDump `json:"crash_dumps,omitempty"`
}

// CrashDump is what a crashed kernel left.
type CrashDump struct {
	Path      string `json:"path"`
	MtimeUnix int64  `json:"mtime_unix,omitempty"`
}

func (s *System) Name() string { return s.Product }
func (c *CPU) Name() string    { return c.Model }
func (*Memory) Name() string   { return "memory" }
func (n *Node) Name() string   { return "node" + strconv.Itoa(n.ID) }
func (d *DIMM) Name() string   { return d.Locator }
func (p *PCI) Name() string    { return p.Address }
func (u *USB) Name() string    { return u.Address }
func (d *Disk) Name() string   { return d.Device }
func (m *Module) Name() string { return m.Module }
func (b *Boot) Name() string   { return b.Kernel }

func (s *System) Private() []*string {
	return []*string{&s.Serial, &s.UUID, &s.BoardSerial, &s.ChassisSerial}
}
func (*CPU) Private() []*string    { return nil }
func (*Memory) Private() []*string { return nil }
func (*Node) Private() []*string   { return nil }
func (d *DIMM) Private() []*string { return []*string{&d.Serial} }
func (*PCI) Private() []*string    { return nil }
func (u *USB) Private() []*string  { return []*string{&u.Serial} }
func (d *Disk) Private() []*string { return []*string{&d.Serial} }
func (m *Module) Private() []*string {
	out := make([]*string, len(m.Parameters))
	for i := range m.Parameters {
		out[i] = &m.Parameters[i].Value
	}
	return out
}
func (b *Boot) Private() []*string { return []*string{&b.CommandLine} }
