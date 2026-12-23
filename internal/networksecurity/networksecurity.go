// Package networksecurity holds what can be reached on a host, what filters
// it, who answers its DNS questions and which TLS certificates it has, as the
// server keeps it (#477), and the rules that turn that into findings. Nothing
// was looked up or connected to. Collecting is internal/inventory's job.
package networksecurity

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/netip"
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/internal/storage"
)

// Types of items, in the order they are kept.
const (
	TypeFirewall     = "firewall"
	TypeListener     = "listener"
	TypeResolver     = "resolver"
	TypeResolverFile = "resolver_file"
	TypeSetting      = "setting"
	TypeCertificate  = "certificate"
)

var Types = []string{TypeFirewall, TypeListener, TypeResolver, TypeResolverFile, TypeSetting, TypeCertificate}

// Item is one thing of a host's network security. The field its type names
// is set.
type Item struct {
	Type         string              `json:"type" enums:"firewall,listener,resolver,resolver_file,setting,certificate" jsonschema:"firewall, listener, resolver, resolver_file, setting or certificate; the field of that name is set."`
	Firewall     *Firewall           `json:"firewall,omitempty"`
	Listener     *Listener           `json:"listener,omitempty"`
	Resolver     *Resolver           `json:"resolver,omitempty"`
	ResolverFile *ResolverFile       `json:"resolver_file,omitempty"`
	Setting      *Setting            `json:"setting,omitempty"`
	Certificate  *Certificate        `json:"certificate,omitempty"`
	Flags        []storage.AuditFlag `json:"flags" jsonschema:"Rules that apply, with their severity: a check_id of the findings without network_security."`
}

// States of a Firewall.
const (
	DefaultDeny = "default_deny"
	Partial     = "partial"
	Open        = "open"
	NoTool      = "no_tool"
	Unknown     = "unknown"
)

// Firewall is what the kernel does with what comes in over a family.
type Firewall struct {
	Family string `json:"family" enums:"ipv4,ipv6" jsonschema:"ipv4 or ipv6."`
	// State: DefaultDeny, Partial, Open, NoTool or Unknown.
	State   string `json:"state" enums:"default_deny,partial,open,no_tool,unknown" jsonschema:"default_deny: what no rule allows is dropped; partial: only some of it; open: nothing is; no_tool: neither nft nor iptables is installed; unknown: see reason."`
	Backend string `json:"backend,omitempty"`
	Rules   int    `json:"rules" jsonschema:"Rules in the chains that see what comes in."`
	Reason  string `json:"reason,omitempty"`
}

// Scopes of an address, the most open first.
const (
	ScopeAll       = "all"
	ScopePublic    = "public"
	ScopePrivate   = "private"
	ScopeLinkLocal = "link_local"
	ScopeLoopback  = "loopback"
)

var scopes = []string{ScopeAll, ScopePublic, ScopePrivate, ScopeLinkLocal, ScopeLoopback}

// Listener is a socket that waits for others.
type Listener struct {
	Proto    string    `json:"proto" jsonschema:"tcp, tcp6, udp or udp6."`
	Address  string    `json:"address"`
	Port     uint16    `json:"port"`
	Scope    string    `json:"scope" enums:"all,public,private,link_local,loopback" jsonschema:"all, public, private, link_local or loopback: who can reach the address. A firewall may still be in between."`
	Programs []Program `json:"programs" jsonschema:"Those that have it open. Empty when not known." extensions:"x-nullable"`
	// Service is what usually has the port.
	Service string `json:"service,omitempty" jsonschema:"What usually uses this port; nobody asked it."`
}

// Program is a process that has a socket, without its arguments: they may
// hold secrets.
type Program struct {
	Name string `json:"name"`
	User string `json:"user"`
	Unit string `json:"unit,omitempty" jsonschema:"The systemd service it runs in."`
}

func (l *Listener) programs(format func(Program) string) []string {
	out := make([]string, len(l.Programs))
	for i, p := range l.Programs {
		out[i] = format(p)
	}
	return out
}

// Resolver is a server the host asks for names.
type Resolver struct {
	Address string `json:"address"`
	Scope   string `json:"scope,omitempty" enums:"all,public,private,link_local,loopback"`
	// Operator is known for the big public ones.
	Operator string `json:"operator,omitempty"`
	Path     string `json:"path"`
	Line     int    `json:"line"`
}

// ResolverFile is a file that says who is asked.
type ResolverFile struct {
	Path   string  `json:"path"`
	Target string  `json:"target,omitempty" jsonschema:"Where it links to."`
	Mode   uint32  `json:"mode"`
	UID    *uint32 `json:"uid,omitempty"`
}

type Setting struct {
	Name  string `json:"name"`
	Value string `json:"value"`
	Path  string `json:"path"`
	Line  int    `json:"line"`
}

// decode reads the collector's item into v.
func decode[T any](raw json.RawMessage) (*T, error) {
	v := new(T)
	return v, json.Unmarshal(raw, v)
}

// Items reads each item of the collector.
var Items = map[string]func(json.RawMessage) (*storage.AuditItem, error){
	TypeListener: func(raw json.RawMessage) (*storage.AuditItem, error) {
		l, err := decode[Listener](raw)
		if err != nil {
			return nil, err
		}
		l.Address, l.Scope = address(l.Address)
		l.Service = services[l.key()].name
		name := strings.TrimSpace(fmt.Sprintf("%s %s %s", l.Proto, l.At(), strings.Join(l.programs(Program.words), " ")))
		return stored(name, &Item{Type: TypeListener, Listener: l}), nil
	},
	TypeResolver: func(raw json.RawMessage) (*storage.AuditItem, error) {
		r, err := decode[Resolver](raw)
		if err != nil {
			return nil, err
		}
		r.Address, r.Scope = address(r.Address)
		r.Operator = operators[r.Address]
		return stored(r.Address, &Item{Type: TypeResolver, Resolver: r}), nil
	},
	TypeResolverFile: func(raw json.RawMessage) (*storage.AuditItem, error) {
		f, err := decode[ResolverFile](raw)
		return stored(f.Path, &Item{Type: TypeResolverFile, ResolverFile: f}), err
	},
	TypeSetting: func(raw json.RawMessage) (*storage.AuditItem, error) {
		s, err := decode[Setting](raw)
		return stored(s.Name, &Item{Type: TypeSetting, Setting: s}), err
	},
	TypeCertificate: func(raw json.RawMessage) (*storage.AuditItem, error) {
		c, err := readCertificate(raw)
		return stored(strings.TrimSpace(c.Path+" "+c.Subject+" "+strings.Join(c.Names, " ")), &Item{Type: TypeCertificate, Certificate: c}), err
	},
}

// words are what a search finds it by.
func (p Program) words() string { return strings.Join([]string{p.Name, p.User, p.Unit}, " ") }

func stored(name string, it *Item) *storage.AuditItem {
	it.Flags = []storage.AuditFlag{}
	return &storage.AuditItem{Type: it.Type, Name: name, Item: it}
}

// address is s in its usual form, and its scope: empty for no address.
func address(s string) (string, string) {
	a, err := netip.ParseAddr(s)
	if err != nil {
		return s, ""
	}
	a = a.Unmap()
	switch {
	case a.IsUnspecified():
		return a.String(), ScopeAll
	case a.IsLoopback():
		return a.String(), ScopeLoopback
	case a.IsLinkLocalUnicast() || a.IsMulticast():
		return a.String(), ScopeLinkLocal
	case a.IsPrivate() || carrierNAT.Contains(a):
		return a.String(), ScopePrivate
	}
	return a.String(), ScopePublic
}

// carrierNAT is not public either (RFC 6598); some clouds and overlay
// networks use it.
var carrierNAT = netip.MustParsePrefix("100.64.0.0/10")

// at is the address and port, as in 127.0.0.1:22 or [::]:22.
// At is the address with the port.
func (l *Listener) At() string {
	if strings.Contains(l.Address, ":") {
		return fmt.Sprintf("[%s]:%d", l.Address, l.Port)
	}
	return fmt.Sprintf("%s:%d", l.Address, l.Port)
}

func (l *Listener) key() string {
	return fmt.Sprintf("%s/%d", strings.TrimSuffix(l.Proto, "6"), l.Port)
}

// ephemeralPorts are given to sockets that asked for none: with UDP, mostly
// those of clients.
const ephemeralPorts = 32768

// exposed: another host can reach it, if nothing filters.
func (l *Listener) exposed() bool {
	return l.Scope == ScopeAll || l.Scope == ScopePublic || l.Scope == ScopePrivate
}

// Waits: someone is meant to come here.
func (l *Listener) Waits() bool {
	return l.exposed() && (strings.HasPrefix(l.Proto, "tcp") || l.Port < ephemeralPorts)
}

// sortItems puts what matters first: types in order, open addresses before others,
// certificates that end first.
func sortItems(items []*storage.AuditItem) {
	slices.SortStableFunc(items, func(a, b *storage.AuditItem) int {
		x, y := a.Item.(*Item), b.Item.(*Item)
		if c := slices.Index(Types, x.Type) - slices.Index(Types, y.Type); c != 0 {
			return c
		}
		switch x.Type {
		case TypeListener:
			return cmp.Or(slices.Index(scopes, x.Listener.Scope)-slices.Index(scopes, y.Listener.Scope),
				cmp.Compare(x.Listener.Port, y.Listener.Port), cmp.Compare(a.Name, b.Name))
		case TypeCertificate:
			return cmp.Compare(x.Certificate.NotAfterUnix, y.Certificate.NotAfterUnix)
		}
		return 0
	})
}

// Texts are those of the item that the host decides on.
func (it *Item) Texts() []*string {
	switch {
	case it.Listener != nil:
		out := []*string{}
		for i := range it.Listener.Programs {
			p := &it.Listener.Programs[i]
			out = append(out, &p.Name, &p.User, &p.Unit)
		}
		return out
	case it.Firewall != nil:
		return []*string{&it.Firewall.Reason}
	case it.Setting != nil:
		return []*string{&it.Setting.Value, &it.Setting.Path}
	case it.ResolverFile != nil:
		return []*string{&it.ResolverFile.Path, &it.ResolverFile.Target}
	case it.Certificate != nil:
		c := it.Certificate
		out := []*string{&c.Path, &c.Subject, &c.Issuer, &c.Error}
		for i := range c.Names {
			out = append(out, &c.Names[i])
		}
		return out
	}
	return nil
}
