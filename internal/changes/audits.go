package changes

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/hostfacts/credentialfiles"
	"github.com/WangYihang/Platypus/internal/hostfacts/devtools"
	"github.com/WangYihang/Platypus/internal/hostfacts/gitrepos"
	"github.com/WangYihang/Platypus/internal/hostfacts/hardware"
	"github.com/WangYihang/Platypus/internal/hostfacts/networksecurity"
	"github.com/WangYihang/Platypus/internal/hostfacts/packageaudit"
	"github.com/WangYihang/Platypus/internal/storage"
)

// The kinds that have their items in host_audit_items.

// readAudit reads one of them. item says what of an item is compared, and
// has no Type for one that is not. What a collection lacks is no reason to
// doubt the items when it starts with one of beside.
func readAudit[T any](kind string, item func(Key, *T) Item, beside ...string) func(context.Context, *storage.DB, Key, string) (*Collection, error) {
	return func(ctx context.Context, db *storage.DB, key Key, hostID string) (*Collection, error) {
		repo := db.HostAudits(kind)
		audit, err := head[hostaudit.Audit](ctx, repo.Get, hostID)
		if err != nil {
			return nil, err
		}
		rows, err := everyPage(func(p storage.PageOpts) ([]*storage.AuditItem, string, error) {
			rows, next, _, err := repo.List(ctx, storage.AuditItemFilter{HostID: hostID}, p)
			return rows, next, err
		})
		if err != nil {
			return nil, err
		}
		out := &Collection{Unread: unreadOf(&audit.Coverage, beside)}
		for _, row := range rows {
			v := new(T)
			raw, _ := row.Item.(json.RawMessage)
			if err := json.Unmarshal(raw, v); err != nil {
				return nil, fmt.Errorf("item %q: %w", row.Name, err)
			}
			it := item(key, v)
			if it.Type == "" {
				continue
			}
			it.User = cmp.Or(it.User, row.User)
			for _, f := range row.Flags {
				it.Severity = worse(it.Severity, f.Severity)
			}
			out.Items = append(out.Items, it)
		}
		return out, nil
	}
}

func unreadOf(c *hostaudit.Coverage, beside []string) Unread {
	doubt := func(reason string) bool {
		return !slices.ContainsFunc(beside, func(start string) bool { return strings.HasPrefix(reason, start) })
	}
	out := Unread{All: c.Incomplete && (len(c.IncompleteReasons) == 0 || slices.ContainsFunc(c.IncompleteReasons, doubt))}
	for _, w := range c.Warnings {
		// One about a line says that the rest was read.
		if w.Path != "" && w.Line == 0 {
			out.Paths = append(out.Paths, w.Path)
		}
	}
	return out
}

// knownField is a field, none when the collector could not tell its value.
func knownField(name, value string) []Field {
	if value == "" {
		return nil
	}
	return []Field{{Name: name, Value: value}}
}

func mode(m uint32) Field { return Field{Name: "mode", Value: fmt.Sprintf("%04o", m&0o7777)} }

func owner(uid, gid *uint32) []Field {
	switch {
	case uid == nil:
		return nil
	case gid == nil:
		return knownField("owner", strconv.FormatUint(uint64(*uid), 10))
	}
	return knownField("owner", fmt.Sprintf("%d:%d", *uid, *gid))
}

func same(s string) string { return s }

// ---------- network security ----------

// anyPort is where the ports begin that a system gives out by itself.
const anyPort = 32768

func networkItem(_ Key, n *networksecurity.Item) Item {
	switch {
	case n.Listener != nil:
		return portItem(n.Listener)
	case n.Firewall != nil:
		it := Item{Type: "firewall", Key: n.Firewall.Family, Title: "Firewall for " + strings.Replace(n.Firewall.Family, "ipv", "IPv", 1)}
		if n.Firewall.State != networksecurity.Unknown {
			it.Fields = []Field{{Name: "state", Value: n.Firewall.State}, {Name: "backend", Value: n.Firewall.Backend}}
		}
		return it
	case n.Resolver != nil:
		return Item{Type: "resolver", Key: joinKey(n.Resolver.Path, n.Resolver.Address), Title: "DNS server " + n.Resolver.Address, Place: n.Resolver.Path}
	case n.ResolverFile != nil:
		f := n.ResolverFile
		return Item{
			Type: "resolver_file", Key: f.Path, Title: "File " + f.Path, Place: f.Path,
			Fields: append([]Field{mode(f.Mode), {Name: "target", Value: f.Target}}, owner(f.UID, nil)...),
		}
	case n.Setting != nil:
		s := n.Setting
		return Item{
			Type: "setting", Key: joinKey(s.Path, s.Name), Title: "DNS setting " + s.Name, Place: s.Path,
			Fields: []Field{{Name: "value", Value: s.Value}},
		}
	case n.Certificate != nil:
		return certificateItem(n.Certificate)
	}
	return Item{}
}

// portItem is a port that is listened on. One that the system may have
// given out has another number after each start, so it is told by the
// program.
func portItem(l *networksecurity.Listener) Item {
	programs := joined(l.Programs, func(p networksecurity.Program) string {
		text := p.Name + " (" + p.User + ")"
		if p.Unit != "" {
			text += ", " + p.Unit
		}
		return text
	})
	proto := strings.TrimSuffix(l.Proto, "6")
	address := "[" + l.Address + "]"
	if !strings.Contains(l.Address, ":") {
		address = l.Address
	}
	port := strconv.Itoa(int(l.Port))
	it := Item{
		Type: "port", Comes: true, Key: joinKey(proto, l.Address, port), Title: "Port " + port + "/" + proto + " on " + address, Place: port,
		Fields: append(knownField("programs", programs), Field{Name: "reach", Value: l.Scope}),
	}
	if len(l.Programs) > 0 {
		it.User = l.Programs[0].User
	}
	if l.Port < anyPort {
		return it
	}
	if len(l.Programs) == 0 {
		if proto == "udp" {
			return Item{} // most likely the end of a question to another host
		}
		return it
	}
	names := joined(l.Programs, func(p networksecurity.Program) string { return p.Name })
	it.Key = joinKey(proto, l.Address, names)
	it.Title = "High port of " + strings.ReplaceAll(names, "\n", ", ") + " (" + proto + ") on " + address
	it.Fields = append(it.Fields, Field{Name: "port", Value: port, Info: true})
	return it
}

func certificateItem(c *networksecurity.Certificate) Item {
	it := Item{Type: "certificate", Key: c.Path, Title: "Certificate " + c.Path, Place: c.Path}
	if c.Error == "" {
		it.Fields = []Field{
			{Name: "subject", Value: c.Subject},
			{Name: "issuer", Value: c.Issuer},
			{Name: "names", Value: joined(c.Names, same)},
			{Name: "valid_until", Value: time.Unix(c.NotAfterUnix, 0).UTC().Format("2006-01-02 15:04 UTC")},
			{Name: "key", Value: c.Key},
		}
	}
	return it
}

// ---------- credential files ----------

func credentialItem(_ Key, f *credentialfiles.File) Item {
	return Item{
		Type: "credential_file", Key: f.Path, Title: "Credential file " + f.Path, Place: f.Path, HostTime: f.MtimeUnix,
		Fields: append(owner(f.UID, f.GID), mode(f.Mode)),
	}
}

// ---------- hardware ----------

func hardwareItem(key Key, p *hardware.Part) Item {
	private := func(name, value string) Field { return Field{Name: name, Value: value, Private: true} }
	switch {
	case p.Boot != nil:
		return Item{Type: "kernel", Title: "Kernel", Fields: append(knownField("version", p.Boot.Kernel),
			private("command_line", p.Boot.CommandLine), Field{Name: "installed", Value: joined(p.Boot.InstalledKernels, same)})}
	case p.CPU != nil:
		return Item{Type: "cpu", Title: "Processor", Fields: slices.Concat(knownField("model", p.CPU.Model),
			knownField("threads", number(p.CPU.Threads)), knownField("microcode", p.CPU.Microcode))}
	case p.Memory != nil:
		return Item{Type: "memory", Title: "Memory", Fields: []Field{{Name: "size", Value: halfGiB(p.Memory.TotalBytes)}, {Name: "swap", Value: halfGiB(p.Memory.SwapBytes)}}}
	case p.System != nil:
		// Not its serial number: storage tells of another machine itself.
		s := p.System
		return Item{Type: "system", Title: "Machine", Fields: slices.Concat(knownField("model", strings.TrimSpace(s.Vendor+" "+s.Product)),
			knownField("firmware", s.BIOSVersion))}
	case p.DIMM != nil:
		d := p.DIMM
		return Item{Type: "dimm", Key: joinKey(d.Bank, d.Locator), Title: "Memory slot " + cmp.Or(d.Locator, d.Bank), Place: d.Locator, Fields: []Field{
			{Name: "size", Value: halfGiB(d.SizeBytes)}, {Name: "part_number", Value: d.PartNumber}, private("serial", d.Serial),
		}}
	case p.PCI != nil:
		id := p.PCI.VendorID + ":" + p.PCI.DeviceID
		return Item{Type: "pci", Key: joinKey(p.PCI.Address, id), Title: "PCI device " + deviceName(p.PCI.Vendor, p.PCI.Device, id), Place: p.PCI.Address,
			Fields: []Field{{Name: "driver", Value: p.PCI.Driver}}}
	case p.USB != nil:
		id := p.USB.VendorID + ":" + p.USB.ProductID
		return Item{Type: "usb", Key: joinKey(id, key.Digest(p.USB.Serial)), Title: "USB device " + deviceName(p.USB.Vendor, p.USB.Product, id), Place: p.USB.Address}
	case p.Disk != nil:
		return diskItem(key, p.Disk)
	case p.Module != nil:
		return Item{Type: "module", Key: p.Module.Module, Comes: true, Title: "Kernel module " + p.Module.Module, Place: p.Module.Module,
			Fields: []Field{{Name: "marks", Value: p.Module.Taints}}}
	}
	return Item{}
}

// diskItem is a disk by its serial number, since names are given out in the
// order the disks are found.
func diskItem(key Key, d *hardware.Disk) Item {
	if d.Kind != "disk" && d.Kind != "raid" {
		return Item{} // loop devices and volumes come and go
	}
	it := Item{Type: "disk", Key: d.Identity(key.Digest), Title: "Disk " + d.Device, Place: d.Device, Fields: []Field{
		{Name: "model", Value: strings.TrimSpace(d.Vendor + " " + d.Model)},
		{Name: "size", Value: halfGiB(d.SizeBytes)},
		{Name: "state", Value: d.State},
	}}
	if d.Kind == "raid" {
		it.Fields = append(it.Fields, Field{Name: "raid_level", Value: d.RAIDLevel}, Field{Name: "disks_missing", Value: strconv.Itoa(d.RAIDMissing)})
	}
	if d.Serial != "" {
		it.Fields = append(it.Fields, Field{Name: "serial", Value: d.Serial, Private: true, Info: true})
	}
	return it
}

func deviceName(vendor, product, id string) string {
	return cmp.Or(strings.TrimSpace(vendor+" "+product), id)
}

func number(n int) string {
	if n == 0 {
		return ""
	}
	return strconv.Itoa(n)
}

// halfGiB is a size without what differs from start to start: the kernel
// takes some of the memory.
func halfGiB(bytes int64) string {
	const half = 1 << 29
	if bytes < half {
		return fmt.Sprintf("%d MiB", bytes>>20)
	}
	return strconv.FormatFloat(float64((bytes+half/2)/half)/2, 'f', -1, 64) + " GiB"
}

// ---------- developer tools ----------

func toolItem(_ Key, t *devtools.Tool) Item {
	return Item{
		// The directory of a version has it in its name, so another one in
		// its place is the same tool, updated.
		Type: "tool", Key: joinKey(t.Tool, t.User, t.Path), Group: joinKey(t.Tool, t.User, t.Source),
		Title: "Tool " + t.Tool + " in " + t.Path, Place: t.Path,
		Fields: append(knownField("version", t.Version), Field{Name: "default", Value: yesNo(t.Default)}),
	}
}

// ---------- Git repositories ----------

func repositoryItem(_ Key, r *gitrepos.Repository) Item {
	return Item{
		Type: "repository", Key: r.Path, Title: "Repository " + r.Path, Place: r.Path, HostTime: r.ChangedUnix,
		Fields: append(owner(r.UID, nil),
			Field{Name: "remotes", Value: joined(r.Remotes, func(m gitrepos.Remote) string { return m.Name + " " + m.URL })},
			Field{Name: "branch", Value: r.Branch},
			Field{Name: "commit", Value: r.Commit},
			Field{Name: "traits", Value: joined(r.Traits, same)},
			mode(r.Mode)),
	}
}

// ---------- package sources ----------

// sourceItem is a repository or a key of the package manager. The updates
// that wait change every day and are left out.
func sourceItem(_ Key, p *packageaudit.Item) Item {
	switch {
	case p.Repository != nil:
		r := p.Repository
		urls := joined(r.URLs, same)
		group := joinKey(r.Manager, r.Path, r.Name)
		it := Item{
			Type: "source", Key: joinKey(group, urls), Group: group, Title: "Package source " + r.Name + " in " + r.Path, Place: r.Path,
			Fields: []Field{{Name: "urls", Value: urls}, {Name: "enabled", Value: yesNo(r.Enabled)}, {Name: "keys", Value: joined(r.Keys, same)}},
		}
		if r.Signed != packageaudit.NotKnown {
			it.Fields = append(it.Fields, Field{Name: "signed", Value: r.Signed})
		}
		return it
	case p.Key != nil:
		k := p.Key
		return Item{
			Type: "trusted_key", Key: joinKey(k.Manager, cmp.Or(k.Fingerprint, k.Path)), Title: "Package key " + cmp.Or(k.Name, k.Fingerprint, k.Path), Place: k.Path,
			Fields: append(knownField("fingerprint", k.Fingerprint), Field{Name: "all_repositories", Value: yesNo(k.AllRepositories)}),
		}
	}
	return Item{}
}
