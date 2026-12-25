package changes

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/internal/hostaudit"
	"github.com/WangYihang/Platypus/internal/hostfacts/containers"
	"github.com/WangYihang/Platypus/internal/hostfacts/sshaudit"
	"github.com/WangYihang/Platypus/internal/storage"
)

// readers read the items of each kind whose changes are recorded. A kind
// also has to be a source of alerts (storage.AlertSource).
var readers = map[string]func(context.Context, *storage.DB, Key, string) (*Collection, error){
	storage.InventoryKindAutostart:  readAutostart,
	storage.InventoryKindContainers: readContainers,
	storage.InventoryKindSSHAudit:   readSSH,
	storage.InventoryKindEnv:        readEnvironment,

	storage.InventoryKindCredentialFiles: readAudit(storage.InventoryKindCredentialFiles, credentialItem),
	storage.InventoryKindDeveloperTools:  readAudit(storage.InventoryKindDeveloperTools, toolItem),
	storage.InventoryKindGitRepositories: readAudit(storage.InventoryKindGitRepositories, repositoryItem),
	storage.InventoryKindHardware:        readAudit(storage.InventoryKindHardware, hardwareItem),
	// The items have a field that says so when these are not known.
	storage.InventoryKindNetworkSecurity: readAudit(storage.InventoryKindNetworkSecurity, networkItem, "the state of the firewall is not known"),
	storage.InventoryKindPackageAudit:    readAudit(storage.InventoryKindPackageAudit, sourceItem, "the pending updates are not known"),
}

// Items are the item types of each kind, for filters.
var Items = map[string][]string{
	storage.InventoryKindAutostart:  {"entry"},
	storage.InventoryKindContainers: {"container"},
	storage.InventoryKindSSHAudit:   {"key", "setting"},
	storage.InventoryKindEnv:        {itemProgram, itemFile, itemVariable},

	storage.InventoryKindCredentialFiles: {"credential_file"},
	storage.InventoryKindDeveloperTools:  {"tool"},
	storage.InventoryKindGitRepositories: {"repository"},
	storage.InventoryKindHardware:        {"cpu", "dimm", "disk", "kernel", "memory", "module", "pci", "system", "usb"},
	storage.InventoryKindNetworkSecurity: {"certificate", "firewall", "port", "resolver", "resolver_file", "setting"},
	storage.InventoryKindPackageAudit:    {"source", "trusted_key"},
}

// Kinds are the kinds whose changes are recorded.
func Kinds() []string { return slices.Sorted(maps.Keys(Items)) }

// Recorded says whether the changes of an inventory kind are.
func Recorded(kind string) bool { return readers[kind] != nil }

// Read reads what a host has now of a kind that is Recorded.
func Read(ctx context.Context, db *storage.DB, key Key, kind, hostID string) (*Collection, error) {
	return readers[kind](ctx, db, key, hostID)
}

// everyPage collects all pages of a list.
func everyPage[T any](page func(storage.PageOpts) ([]*T, string, error)) ([]*T, error) {
	var out []*T
	opts := storage.PageOpts{Limit: storage.MaxPageLimit}
	for {
		rows, next, err := page(opts)
		if err != nil {
			return nil, err
		}
		out = append(out, rows...)
		if next == "" {
			return out, nil
		}
		opts.Cursor = next
	}
}

// head reads the head of a collection.
func head[T any](ctx context.Context, get func(context.Context, string) (*storage.HostSnapshot, error), hostID string) (*T, error) {
	snap, err := get(ctx, hostID)
	if err != nil {
		return nil, err
	}
	out := new(T)
	return out, json.Unmarshal(snap.Payload, out)
}

// ---------- autostart ----------

var autostartNames = map[string]string{
	storage.AutostartCron: "Cron job", storage.AutostartAt: "At job", storage.AutostartSystemd: "Unit", storage.AutostartInit: "Init script",
	storage.AutostartShell: "Startup file", storage.AutostartSSH: "SSH login script", storage.AutostartDesktop: "Desktop entry",
	storage.AutostartSudo: "Sudo rule",
}

func readAutostart(ctx context.Context, db *storage.DB, key Key, hostID string) (*Collection, error) {
	cover, err := head[hostaudit.Coverage](ctx, db.Autostart().Get, hostID)
	if err != nil {
		return nil, err
	}
	entries, err := everyPage(func(p storage.PageOpts) ([]*storage.AutostartEntry, string, error) {
		rows, next, _, err := db.Autostart().Entries(ctx, storage.AutostartFilter{HostID: hostID}, p)
		return rows, next, err
	})
	if err != nil {
		return nil, err
	}
	out := &Collection{Unread: unreadOf(cover, nil)}
	for _, e := range entries {
		out.Items = append(out.Items, autostartItem(key, e))
	}
	return out, nil
}

func autostartItem(key Key, e *storage.AutostartEntry) Item {
	var commands strings.Builder
	for i, c := range e.Commands {
		if i > 0 {
			commands.WriteString("\n")
		}
		if c.Directive != "" {
			commands.WriteString(c.Directive + " ")
		}
		commands.WriteString(c.Command)
	}
	it := Item{
		Type: "entry", Key: joinKey(e.Kind, e.Path, e.Name, e.User), Place: e.Path, User: e.User, HostTime: e.MtimeUnix,
		Fields: []Field{
			{Name: "command", Value: commands.String(), Private: true},
			{Name: "schedule", Value: e.Schedule},
			{Name: "enabled", Value: yesNo(e.Enabled)},
			{Name: "mode", Value: fmt.Sprintf("%04o", e.Mode&0o7777)},
		},
	}
	if e.UID != nil && e.GID != nil {
		it.Fields = append(it.Fields, Field{Name: "owner", Value: fmt.Sprintf("%d:%d", *e.UID, *e.GID)})
	}
	what := cmp.Or(autostartNames[e.Kind], "Entry")
	// A file of its own is named by its path.
	it.Title = what + " " + e.Path
	if e.Line > 0 {
		// A line has no name that lasts, so it is what it says.
		it.Group = it.Key
		it.Key = joinKey(it.Key, key.Digest(e.Schedule+"\x00"+commands.String()))
		it.Title = what + " in " + e.Path
	}
	for _, f := range e.Flags {
		it.Severity = worse(it.Severity, f.Severity)
	}
	return it
}

// ---------- containers ----------

func readContainers(ctx context.Context, db *storage.DB, _ Key, hostID string) (*Collection, error) {
	audit, err := head[containers.Audit](ctx, db.Containers().Get, hostID)
	if err != nil {
		return nil, err
	}
	list, err := everyPage(func(p storage.PageOpts) ([]*storage.Container, string, error) {
		rows, next, _, err := db.Containers().List(ctx, storage.ContainerFilter{HostID: hostID}, p)
		return rows, next, err
	})
	if err != nil {
		return nil, err
	}
	out := &Collection{}
	reasons := len(audit.IncompleteReasons)
	for _, r := range audit.Runtimes {
		if r.Unanswered() {
			out.Unread.Sources = append(out.Unread.Sources, r.Runtime)
			reasons--
		} else if r.Status == containers.StatusOK && r.Message != "" {
			reasons-- // what it never lists
		}
	}
	out.Unread.All = reasons > 0
	for _, c := range list {
		out.Items = append(out.Items, containerItem(c))
	}
	return out, nil
}

func containerItem(c *storage.Container) Item {
	it := Item{
		Type: "container", Key: joinKey(c.Runtime, c.Pod, c.Name), Place: c.Name, Source: c.Runtime,
		Title: "Container " + strings.TrimPrefix(c.Pod+"/"+c.Name, "/") + " (" + c.Runtime + ")",
		Fields: []Field{
			{Name: "image", Value: c.Image},
			{Name: "image_id", Value: c.ImageID},
			{Name: "command", Value: c.Command, Private: true},
			{Name: "user", Value: c.User},
			{Name: "ports", Value: joined(c.Ports, func(p storage.ContainerPort) string {
				return fmt.Sprintf("%s:%d->%d/%s", p.HostIP, p.HostPort, p.ContainerPort, p.Protocol)
			})},
			{Name: "mounts", Value: joined(c.Mounts, bindMount)},
			{Name: "privileges", Value: privileges(c)},
		},
	}
	for _, f := range c.Flags {
		it.Severity = worse(it.Severity, f.Severity)
	}
	return it
}

// bindMount is a mount of a path of the host, "" for others: a volume can
// have a new name with each start.
func bindMount(m storage.ContainerMount) string {
	if m.Kind != "bind" {
		return ""
	}
	mode := "ro"
	if m.Writable {
		mode = "rw"
	}
	return m.Source + ":" + m.Destination + ":" + mode
}

func privileges(c *storage.Container) string {
	var out []string
	if c.Privileged {
		out = append(out, "privileged")
	}
	for _, ns := range c.HostNamespaces {
		out = append(out, "host "+ns)
	}
	for _, c := range c.CapAdd {
		out = append(out, "+"+c)
	}
	for _, d := range c.Devices {
		out = append(out, "device "+d)
	}
	return joined(append(out, c.Security...), func(s string) string { return s })
}

// ---------- SSH ----------

func readSSH(ctx context.Context, db *storage.DB, _ Key, hostID string) (*Collection, error) {
	audit, err := head[sshaudit.Audit](ctx, db.SSHAudits().Get, hostID)
	if err != nil {
		return nil, err
	}
	host, err := db.Hosts().GetByID(ctx, hostID)
	if err != nil {
		return nil, err
	}
	keys, err := everyPage(func(p storage.PageOpts) ([]*storage.SSHKey, string, error) {
		return db.SSHAudits().Keys(ctx, storage.AllHosts(), storage.SSHKeyFilter{ProjectID: host.ProjectID, HostID: hostID, Kind: storage.SSHKeyAuthorized}, p)
	})
	if err != nil {
		return nil, err
	}
	out := &Collection{Unread: Unread{All: audit.Incomplete}}
	for _, user := range audit.UnreadAccounts() {
		out.Unread.Sources = append(out.Unread.Sources, account(user))
	}
	if audit.Config.Truncated || len(audit.Config.Warnings) > 0 {
		out.Unread.Sources = append(out.Unread.Sources, sshdConfig)
	}
	for _, k := range keys {
		out.Items = append(out.Items, keyItem(k))
	}
	out.Items = append(out.Items, settingItems(&audit.Config)...)
	return out, nil
}

// sshdConfig is the source of the settings, account that of a user's keys.
const sshdConfig = "sshd"

func account(user string) string { return "account:" + user }

func keyItem(k *storage.SSHKey) Item {
	options := make([]string, len(k.Options))
	for i, o := range k.Options {
		options[i] = o.Name
		if o.Value != nil {
			options[i] += "=" + *o.Value
		}
	}
	print, _ := cutText(k.Fingerprint, 19) // SHA256: and 12 more
	return Item{
		Type: "key", Key: joinKey(k.User, k.Fingerprint), Place: k.Path, User: k.User, Source: account(k.User),
		Title: fmt.Sprintf("SSH key %s for %s", print, k.User),
		Fields: []Field{
			{Name: "fingerprint", Value: k.Fingerprint},
			{Name: "comment", Value: k.Comment},
			{Name: "options", Value: strings.Join(options, "\n"), Private: true},
		},
	}
}

// settingItems are the settings in the files. A keyword that may be there
// several times is one item with all its values.
func settingItems(c *sshaudit.Config) []Item {
	var out []Item
	at := map[string]int{}
	for _, s := range c.Settings {
		if s.Shadowed {
			continue
		}
		match := strings.Join(s.Match, " ")
		key := joinKey(match, s.Keyword)
		if i, ok := at[key]; ok {
			out[i].Fields[0].Value += "\n" + s.Value
			continue
		}
		at[key] = len(out)
		title := "sshd setting " + s.Keyword
		if match != "" {
			title += " for " + match
		}
		out = append(out, Item{
			Type: "setting", Key: key, Place: s.File, Source: sshdConfig, Title: title,
			Fields: []Field{{Name: "value", Value: s.Value, Private: sshaudit.PrivateKeyword(s.Keyword)}},
		})
	}
	return out
}

// ---------- shared ----------

func joinKey(parts ...string) string { return strings.Join(parts, "|") }

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func worse(a, b string) string {
	if storage.CompareSeverity(b, a) > 0 {
		return b
	}
	return a
}

// joined lists what text gives for each of items, in order, a line each.
func joined[T any](items []T, text func(T) string) string {
	var out []string
	for _, it := range items {
		if s := text(it); s != "" {
			out = append(out, s)
		}
	}
	slices.Sort(out)
	return strings.Join(slices.Compact(out), "\n")
}
