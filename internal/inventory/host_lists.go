package inventory

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/storage"
)

// Reading a host's packages, services and listening ports for a
// comparison, through the plugins the host's views use. They are
// read on request only, and the last list read is stored.

// HostList is one list of a host, reduced to what is compared.
type HostList struct {
	// Source is where it is from, such as the package manager.
	Source string `json:"source,omitempty"`
	// Total is how many entries the host has when Items has fewer.
	Total int            `json:"total,omitempty"`
	Items []HostListItem `json:"items"`
}

// HostListItem is a package, a service or a listening port.
type HostListItem struct {
	Name string `json:"name"`
	// Order is a port's number (CompareKey.Order).
	Order int    `json:"order,omitempty"`
	Value string `json:"value"`
	// Source is what a package was built from, SourceVersion its version when
	// that is another. They are not compared.
	Source        string `json:"source,omitempty"`
	SourceVersion string `json:"source_version,omitempty"`
}

const (
	// maxPackages is the most sys-pkg is asked for; its reply is not
	// paged and has to fit an agent link frame.
	maxPackages = 5000
	// listPageItems and listMaxPages bound the lists that are paged.
	listPageItems = 1000
	listMaxPages  = 20
)

type hostListSpec struct {
	// plugins has the plugin per host OS, "" for any other.
	plugins map[string]string
	read    func(ctx context.Context, call listCall) (*HostList, error)
}

// listCall calls a method of the host's plugin.
type listCall func(ctx context.Context, method string, req, out any) error

func pluginPerOS(name string) map[string]string {
	return map[string]string{"": name + "-linux", "darwin": name + "-darwin", "windows": name + "-windows"}
}

var hostListSpecs = map[string]hostListSpec{
	storage.HostListPackages: {plugins: pluginPerOS("com.platypus.sys-pkg"), read: readPackages},
	storage.HostListServices: {plugins: map[string]string{
		"": "com.platypus.sys-systemd-linux", "darwin": "com.platypus.sys-services-darwin", "windows": "com.platypus.sys-services-windows",
	}, read: readServices},
	storage.HostListListeners: {plugins: pluginPerOS("com.platypus.sys-net"), read: readListeners},
}

// ReadPackageFiles is the check of installed files. Its status is stored like
// that of a kind, which it is not: nothing collects it by itself.
const ReadPackageFiles = "package_files"

// ListRead names the reading of a host list.
func ListRead(kind string) string { return "list_" + kind }

// OnDemandReads are the readings that are no kind.
var OnDemandReads = []string{ReadPackageFiles, ListRead(storage.HostListPackages), ListRead(storage.HostListServices), ListRead(storage.HostListListeners)}

// RefreshHostList is CollectHostList, and records the attempt.
func RefreshHostList(ctx context.Context, svc *core.AgentLinkService, db *storage.DB, host *storage.Host, kind string) error {
	err := CollectHostList(ctx, svc, db, host, kind)
	recordAttempt(db, host, ListRead(kind), storage.InventoryTriggerManual, err, nil)
	return err
}

// CollectHostList reads a list from the host's agent and stores it.
func CollectHostList(ctx context.Context, svc *core.AgentLinkService, db *storage.DB, host *storage.Host, kind string) error {
	spec, ok := hostListSpecs[kind]
	if !ok {
		return fmt.Errorf("unknown host list %q", kind)
	}
	if host.AgentID == "" {
		return ErrNoAgent
	}
	list, err := spec.read(ctx, func(ctx context.Context, method string, req, out any) error {
		return CallPluginJSON(ctx, svc, host.AgentID, pluginForOS(spec.plugins, host.OS), method, req, out)
	})
	if err != nil {
		return err
	}
	// The order an agent lists in must not make the content look changed.
	slices.SortFunc(list.Items, func(a, b HostListItem) int {
		return cmp.Or(cmp.Compare(a.Order, b.Order), strings.Compare(a.Name, b.Name), strings.Compare(a.Value, b.Value))
	})
	payload, err := json.Marshal(list)
	if err != nil {
		return fmt.Errorf("encode host list: %w", err)
	}
	now := time.Now().Unix()
	return db.HostLists().Save(ctx, kind, &storage.HostSnapshot{
		HostID: host.ID, ProjectID: host.ProjectID, CollectedAtUnix: now, UpdatedAtUnix: now,
		Payload: payload, ContentHash: contentHash(list),
	})
}

func readPackages(ctx context.Context, call listCall) (*HostList, error) {
	var r struct {
		Packages    []struct{ Name, Version, Source, SourceVersion string } `json:"packages"`
		Backend     string                                                  `json:"backend"`
		TruncatedAt int                                                     `json:"truncated_at"`
		Error       string                                                  `json:"error"`
	}
	if err := call(ctx, "list_installed", map[string]int{"max_results": maxPackages}, &r); err != nil {
		return nil, err
	}
	if r.Error != "" {
		return nil, errors.New(r.Error)
	}
	out := &HostList{Source: r.Backend, Total: r.TruncatedAt, Items: make([]HostListItem, len(r.Packages))}
	for i, p := range r.Packages {
		out.Items[i] = HostListItem{Name: p.Name, Value: p.Version, Source: p.Source, SourceVersion: p.SourceVersion}
	}
	return out, nil
}

// hostListRow has the fields of the units of every service plugin and of
// the listeners.
type hostListRow struct {
	Name  string `json:"name"`  // systemd, Windows
	Label string `json:"label"` // macOS
	Load  string `json:"load"`
	// Active and Sub are systemd's states; macOS has Active alone.
	Active string `json:"active"`
	Sub    string `json:"sub"`
	// Status is the state on Windows, the last exit code on macOS.
	Status    any    `json:"status"`
	StartType string `json:"startType"`

	Proto     string `json:"proto"`
	LocalAddr string `json:"localAddr"`
	LocalPort int    `json:"localPort"`
}

func readServices(ctx context.Context, call listCall) (*HostList, error) {
	out := &HostList{Items: []HostListItem{}}
	total, err := readPaged(ctx, call, "list_units", func(r *pagedReply[hostListRow]) {
		for _, u := range r.Units {
			out.Items = append(out.Items, serviceItem(u))
		}
	})
	out.Total = total
	return out, err
}

func serviceItem(r hostListRow) HostListItem {
	status, _ := r.Status.(string)
	load := r.Load
	if load == "loaded" {
		load = ""
	}
	parts := slices.DeleteFunc([]string{load, r.Active, r.Sub, status, r.StartType}, func(s string) bool { return s == "" })
	return HostListItem{Name: r.Name + r.Label, Value: strings.Join(parts, ", ")}
}

// readListeners leaves UDP out: the sockets of clients come and go, and an
// older plugin does not return any.
func readListeners(ctx context.Context, call listCall) (*HostList, error) {
	out := &HostList{Items: []HostListItem{}}
	total, err := readPaged(ctx, call, "list_listeners", func(r *pagedReply[hostListRow]) {
		for _, l := range r.Listeners {
			if !strings.HasPrefix(l.Proto, protocolUDP) {
				out.Items = append(out.Items, HostListItem{Name: fmt.Sprintf("%d/%s", l.LocalPort, l.Proto), Order: l.LocalPort, Value: l.LocalAddr})
			}
		}
	})
	out.Total = total
	return out, err
}

// pagedReply is a page of a plugin that pages by offset. Which list it has
// depends on the plugin.
type pagedReply[T any] struct {
	Units      []T    `json:"units"`
	Listeners  []T    `json:"listeners"`
	TotalCount int    `json:"totalCount"`
	HasMore    bool   `json:"hasMore"`
	Error      string `json:"error"`

	listenersNote
}

// readPaged gives each page to add. It returns how many rows the host has
// when those are not all, else 0.
func readPaged[T any](ctx context.Context, call listCall, method string, add func(*pagedReply[T])) (total int, err error) {
	read := 0
	for range listMaxPages {
		var r pagedReply[T]
		if err := call(ctx, method, map[string]int{"offset": read, "limit": listPageItems}, &r); err != nil {
			return 0, err
		}
		if r.Error != "" {
			return 0, errors.New(r.Error)
		}
		add(&r)
		rows := len(r.Units) + len(r.Listeners)
		read += rows
		if !r.HasMore {
			// All of it, even if it shrank between two pages.
			return 0, nil
		}
		total = r.TotalCount
		if rows == 0 {
			break
		}
	}
	return total, nil
}

// ReportPlugin is the plugin that collects a section of a host report. kind
// is that of an inventory kind or a host list; scans have none.
func ReportPlugin(section, kind, os string) string {
	switch section {
	case "findings":
		return pluginForOS(map[string]string{"": "com.platypus.sys-security", "windows": "com.platypus.sys-security-windows"}, os)
	case "config":
		return "com.platypus.sys-config-audit"
	}
	if spec, ok := hostListSpecs[kind]; ok {
		return pluginForOS(spec.plugins, os)
	}
	return PluginFor(kind, os)
}
