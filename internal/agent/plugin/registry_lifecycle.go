package plugin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// List is the agent-side view consumed by PluginListResponse.
func (r *Registry) List() []*v2pb.PluginInfo {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]*v2pb.PluginInfo, 0, len(r.plugins))
	for _, l := range r.plugins {
		out = append(out, l.info())
	}
	sort.Slice(out, func(i, j int) bool { return out[i].GetId() < out[j].GetId() })
	return out
}

// info describes the plugin for the server.
func (l *loaded) info() *v2pb.PluginInfo {
	info := &v2pb.PluginInfo{
		Id:             l.id,
		Name:           l.manifest.Name,
		Version:        l.entry.Version,
		Author:         l.manifest.Author.Name,
		Capabilities:   pluginbundle.CapabilityIDsToStrings(l.entry.GrantedCapabilities),
		InstallUnix:    uint64(l.entry.InstalledAt.Unix()),
		SourceUrl:      l.entry.SourceURL,
		PublisherKeyId: l.entry.PublisherKeyID,
		DeclaredScopes: pluginbundle.ScopesToProto(l.manifest.CapabilityScopes()),
		Methods:        l.manifest.Methods(),
	}
	l.manifest.DescribeSettings(info)
	info.Digest = digestOf(info)
	info.Enabled = l.entry.Enabled
	if !strings.HasPrefix(l.id, systemIDPrefix) {
		info.Description = l.manifest.Description
		info.Translations = pluginbundle.TextsToProto(l.manifest.Translations)
	}
	return info
}

// systemIDPrefix starts the ids of our own plugins, which the web UI describes.
const systemIDPrefix = "com.platypus."

// digestOf names what info says of a plugin.
func digestOf(info *v2pb.PluginInfo) string {
	b, err := proto.MarshalOptions{Deterministic: true}.Marshal(info)
	if err != nil {
		return "" // text that is no UTF-8: the plugin gets no settings
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// HasInstalledVersion reports whether the catalog already contains an
// entry for `pluginID` at exactly `version`. Used by the system-plugin
// bootstrap to short-circuit re-install on every boot for plugins
// that are already up to date.
func (r *Registry) HasInstalledVersion(pluginID, version string) bool {
	e, ok := r.catalog.Get(pluginID)
	return ok && e.Version == version
}

// LoadedVersion returns the version of the loaded plugin `pluginID`,
// or ok=false when no such plugin is loaded. Bridges use it to tell
// whether the installed build speaks a newer request shape.
func (r *Registry) LoadedVersion(pluginID string) (version string, ok bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	l, ok := r.plugins[pluginID]
	if !ok {
		return "", false
	}
	return l.entry.Version, true
}

// Tail returns the most recent N log lines for one plugin, or
// (nil, os.ErrNotExist) when the plugin id is unknown.
func (r *Registry) Tail(pluginID string, n int) ([]*v2pb.PluginLogEntry, error) {
	r.mu.RLock()
	l, ok := r.plugins[pluginID]
	r.mu.RUnlock()
	if !ok {
		return nil, os.ErrNotExist
	}
	return l.logs.Tail(n), nil
}

// ErrFrozen refuses a change of the plugins of an agent that is removed.
var ErrFrozen = errors.New("plugin: the agent is being removed from its host")

// Freeze waits for the installs and removals that run, and refuses further
// ones: their files would come back while the agent deletes them.
func (r *Registry) Freeze() { r.changes.Lock() }

// SetEnabled flips the enabled flag in the catalog and updates the
// in-memory entry. Disabled plugins stay registered but Invoke
// returns error="plugin disabled" without entering the wasm runtime.
func (r *Registry) SetEnabled(pluginID string, enabled bool) error {
	if !r.changes.TryRLock() {
		return ErrFrozen
	}
	defer r.changes.RUnlock()
	if err := r.catalog.SetEnabled(pluginID, enabled); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if l, ok := r.plugins[pluginID]; ok {
		l.entry.Enabled = enabled
	}
	return nil
}

// ErrPluginIsSystem signals an attempted uninstall of a plugin marked
// system (auto-managed by the bundled-plugin bootstrap). The REST
// layer surfaces this as 4xx so operators see the explicit reason
// instead of a 200 with a stale catalog (the bootstrap would
// reinstall the plugin on the next boot anyway).
var ErrPluginIsSystem = errors.New("plugin: cannot uninstall system plugin")

// Remove uninstalls a plugin and deletes its files. That includes state/,
// which is inside its directory, whatever purgeState says.
//
// A system plugin is refused with ErrPluginIsSystem: it would be back at the
// next start.
func (r *Registry) Remove(ctx context.Context, pluginID string, purgeState bool) error {
	_ = purgeState // see comment above
	if !r.changes.TryRLock() {
		return ErrFrozen
	}
	defer r.changes.RUnlock()
	if e, ok := r.catalog.Get(pluginID); ok && e.System {
		return ErrPluginIsSystem
	}
	r.mu.Lock()
	l, ok := r.plugins[pluginID]
	delete(r.plugins, pluginID)
	r.mu.Unlock()
	if ok {
		// Outside r.mu: closing drains busy instances.
		l.close(ctx)
	}

	if err := r.catalog.Remove(pluginID); err != nil {
		return fmt.Errorf("plugin: catalog remove: %w", err)
	}
	if err := os.RemoveAll(r.paths.PluginDir(pluginID)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("plugin: remove install dir: %w", err)
	}
	return nil
}
