// Package hardware holds the hardware of a host and the state of its kernel
// as the server keeps them (#449), and the rules that turn them into health
// findings. Collecting is internal/inventory's job.
package hardware

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Part is one part of a host's hardware: its type, and the field of that
// type.
type Part struct {
	Type   string  `json:"type" enums:"boot,cpu,dimm,memory,node,system,pci,usb,array,disk,module" jsonschema:"Names the field that is set."`
	Boot   *Boot   `json:"boot,omitempty"`
	CPU    *CPU    `json:"cpu,omitempty"`
	DIMM   *DIMM   `json:"dimm,omitempty"`
	Memory *Memory `json:"memory,omitempty"`
	Node   *Node   `json:"node,omitempty"`
	System *System `json:"system,omitempty"`
	PCI    *PCI    `json:"pci,omitempty"`
	USB    *USB    `json:"usb,omitempty"`
	Array  *Array  `json:"array,omitempty"`
	Disk   *Disk   `json:"disk,omitempty"`
	Module *Module `json:"module,omitempty"`
	// Flags are the rules that apply to it.
	Flags []storage.AuditFlag `json:"flags,omitempty" jsonschema:"Rules that apply, with their severity: a check_id of the findings without hardware."`
}

// item is what every type of part has.
type item interface {
	// name tells it from the others of its type.
	name() string
	// private are its values that need inventory:secrets: they identify the
	// machine or a part of it, or may hold a credential.
	private() []hostaudit.PrivateValue
	// judge says what is wrong with it.
	judge(hits)
}

type partType struct {
	name string
	// of returns the part's field of this type, with a new item if it has
	// none.
	of func(*Part) item
}

func typed[T any, P interface {
	*T
	item
}](name string, field func(*Part) *P) partType {
	return partType{name, func(p *Part) item {
		f := field(p)
		if *f == nil {
			*f = new(T)
		}
		return *f
	}}
}

// partTypes are in the order the collector returns them.
var partTypes = []partType{
	typed("boot", func(p *Part) **Boot { return &p.Boot }),
	typed("cpu", func(p *Part) **CPU { return &p.CPU }),
	typed("dimm", func(p *Part) **DIMM { return &p.DIMM }),
	typed("memory", func(p *Part) **Memory { return &p.Memory }),
	typed("node", func(p *Part) **Node { return &p.Node }),
	typed("system", func(p *Part) **System { return &p.System }),
	typed("pci", func(p *Part) **PCI { return &p.PCI }),
	typed("usb", func(p *Part) **USB { return &p.USB }),
	typed("array", func(p *Part) **Array { return &p.Array }),
	typed("disk", func(p *Part) **Disk { return &p.Disk }),
	typed("module", func(p *Part) **Module { return &p.Module }),
}

// Types lists the types of parts.
func Types() []string {
	out := make([]string, len(partTypes))
	for i, t := range partTypes {
		out[i] = t.name
	}
	return out
}

// item returns the part's item, nil for a type this server does not know.
func (p *Part) item() item {
	for _, t := range partTypes {
		if t.name == p.Type {
			return t.of(p)
		}
	}
	return nil
}

// PrivateValues implements hostaudit.Private.
func (p *Part) PrivateValues() []hostaudit.PrivateValue {
	if it := p.item(); it != nil {
		return it.private()
	}
	return nil
}

// Texts are its values that can be long: all of them are private too.
func (p *Part) Texts() []*string {
	private := p.PrivateValues()
	out := make([]*string, len(private))
	for i := range private {
		out[i] = private[i].Value
	}
	return out
}

// Item reads a part as the collector returned it and judges it.
func Item(kind string, raw json.RawMessage) (*storage.AuditItem, error) {
	p := &Part{Type: kind}
	it := p.item()
	if it == nil {
		return nil, fmt.Errorf("unknown hardware item %q", kind)
	}
	if err := json.Unmarshal(raw, it); err != nil {
		return nil, err
	}
	if p.Disk != nil {
		p.Disk.complete()
	}
	p.Flags = flags(it)
	return &storage.AuditItem{Type: kind, Name: it.name(), Flags: p.Flags, Item: p}, nil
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
	Health      *Health     `json:"health,omitempty" jsonschema:"What the disk says about itself; for kind disk only."`
}

// Identity tells the disk from the others of the host, also when it gets
// another name at the next start. digest hides the serial number.
func (d *Disk) Identity(digest func(string) string) string {
	if d.Serial != "" {
		return "serial:" + digest(d.Serial)
	}
	return "name:" + d.Device
}

func (d *Disk) label() string {
	return strings.TrimSpace(d.Device + " " + d.Model)
}

// Partition is a part of a disk.
type Partition struct {
	Name      string `json:"name"`
	SizeBytes int64  `json:"size_bytes,omitempty"`
}

// Module is a loaded kernel module.
type Module struct {
	Module    string   `json:"name"`
	SizeBytes int64    `json:"size_bytes,omitempty"`
	UsedBy    []string `json:"used_by,omitempty"`
	Taints    string   `json:"taints,omitempty" jsonschema:"Letters of the kernel: P proprietary, O out of tree, E unsigned."`
	// A withheld value never left the host.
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

func (s *System) name() string { return s.Product }
func (c *CPU) name() string    { return c.Model }
func (*Memory) name() string   { return "memory" }
func (n *Node) name() string   { return "node" + strconv.Itoa(n.ID) }
func (d *DIMM) name() string   { return d.Locator }
func (p *PCI) name() string    { return p.Address }
func (u *USB) name() string    { return u.Address }
func (d *Disk) name() string   { return d.Device }
func (m *Module) name() string { return m.Module }
func (b *Boot) name() string   { return b.Kernel }

func (s *System) private() []hostaudit.PrivateValue {
	return []hostaudit.PrivateValue{
		{Name: "serial", Value: &s.Serial}, {Name: "uuid", Value: &s.UUID},
		{Name: "board_serial", Value: &s.BoardSerial}, {Name: "chassis_serial", Value: &s.ChassisSerial},
	}
}
func (*CPU) private() []hostaudit.PrivateValue    { return nil }
func (*Memory) private() []hostaudit.PrivateValue { return nil }
func (*Node) private() []hostaudit.PrivateValue   { return nil }
func (d *DIMM) private() []hostaudit.PrivateValue { return serial(&d.Serial) }
func (*PCI) private() []hostaudit.PrivateValue    { return nil }
func (u *USB) private() []hostaudit.PrivateValue  { return serial(&u.Serial) }
func (d *Disk) private() []hostaudit.PrivateValue { return serial(&d.Serial) }
func (m *Module) private() []hostaudit.PrivateValue {
	out := make([]hostaudit.PrivateValue, len(m.Parameters))
	for i := range m.Parameters {
		out[i] = hostaudit.PrivateValue{Name: m.Parameters[i].Name, Value: &m.Parameters[i].Value}
	}
	return out
}
func (b *Boot) private() []hostaudit.PrivateValue {
	return []hostaudit.PrivateValue{{Name: "command_line", Value: &b.CommandLine}}
}

func serial(s *string) []hostaudit.PrivateValue {
	return []hostaudit.PrivateValue{{Name: "serial", Value: s}}
}
