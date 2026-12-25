package operations

import (
	"context"
	"errors"
	"time"

	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// The installed-plugin snapshot: every time the server lists an
// agent's plugins it rewrites the host's host_plugins rows, and an
// install, upgrade, uninstall or enable updates them. The rows answer
// plugin_updates without asking every agent; nothing that decides
// grants or scope changes reads them. Failures are logged only.

// reportedPlugin is p as the snapshot stores it.
func reportedPlugin(p *v2pb.PluginInfo) storage.ReportedPlugin {
	r := storage.ReportedPlugin{
		PluginID: p.GetId(), Version: p.GetVersion(), PublisherKeyID: p.GetPublisherKeyId(),
		Granted: p.GetCapabilities(), Enabled: p.GetEnabled(),
	}
	if ds := p.GetDeclaredScopes(); len(ds) > 0 {
		r.Scopes = pluginbundle.ScopesFromProto(ds)
	}
	if p.GetInstallUnix() > 0 {
		r.InstalledAt = time.Unix(int64(p.GetInstallUnix()), 0)
	}
	return r
}

// snapshotPlugins replaces hostID's snapshot with list. If ctx ends, the next
// connect does it.
func snapshotPlugins(ctx context.Context, db *storage.DB, hostID string, list []*v2pb.PluginInfo) {
	if db == nil || hostID == "" {
		return
	}
	rows := make([]storage.ReportedPlugin, 0, len(list))
	for _, p := range list {
		rows = append(rows, reportedPlugin(p))
	}
	if err := db.HostPlugins().ReplaceReported(ctx, hostID, rows, time.Now()); err != nil {
		log.Warn("plugin snapshot: host %s: %v", hostID, err)
	}
}

// snapshotInstalled records that build is now installed on hostID
// with its grant; was is the plugin it replaced, if any.
func snapshotInstalled(ctx context.Context, db *storage.DB, hostID string, build *PluginBuild, keyID string, was *v2pb.PluginInfo) {
	if db == nil || hostID == "" {
		return
	}
	r := storage.ReportedPlugin{
		PluginID: build.PluginID, Version: build.Version, PublisherKeyID: keyID,
		Granted: build.GrantedCapabilities, Enabled: was == nil || was.GetEnabled(),
	}
	if m, err := pluginbundle.ParseManifest(build.Manifest); err == nil {
		r.Scopes = m.CapabilityScopes()
	}
	if err := db.HostPlugins().RecordReported(context.WithoutCancel(ctx), hostID, r, time.Now()); err != nil {
		log.Warn("plugin snapshot: host %s plugin %s: %v", hostID, build.PluginID, err)
	}
	settlePreparation(ctx, db, hostID, build.PluginID)
}

// settlePreparation: a plugin that a round could not install is no failure any
// more.
func settlePreparation(ctx context.Context, db *storage.DB, hostID, pluginID string) {
	if err := db.HostPreparations().Settle(context.WithoutCancel(ctx), hostID, pluginID); err != nil {
		log.Warn("host preparation: host %s plugin %s: %v", hostID, pluginID, err)
	}
}

// snapshotRemoved records that pluginID left hostID.
func snapshotRemoved(ctx context.Context, db *storage.DB, hostID, pluginID string) {
	if db == nil || hostID == "" {
		return
	}
	err := db.HostPlugins().MarkRemoved(context.WithoutCancel(ctx), hostID, pluginID)
	if err != nil && !errors.Is(err, storage.ErrNotFound) {
		log.Warn("plugin snapshot: host %s plugin %s: %v", hostID, pluginID, err)
	}
	settlePreparation(ctx, db, hostID, pluginID)
}

// snapshotEnabled records a plugin enabled or disabled.
func snapshotEnabled(ctx context.Context, db *storage.DB, hostID, pluginID string, enabled bool) {
	if db == nil || hostID == "" {
		return
	}
	if err := db.HostPlugins().SetEnabled(context.WithoutCancel(ctx), hostID, pluginID, enabled, time.Now()); err != nil {
		log.Warn("plugin snapshot: host %s plugin %s: %v", hostID, pluginID, err)
	}
}

// SnapshotInstalled replaces the snapshot of agentID's host with the
// plugins the reconcile listed. An agent without a host row is
// skipped.
func (b *PluginBlocks) SnapshotInstalled(ctx context.Context, agentID string, list []*v2pb.PluginInfo) {
	if b == nil {
		return
	}
	h, err := b.db.Hosts().GetByAgentID(ctx, agentID)
	if err != nil {
		if !errors.Is(err, storage.ErrNotFound) {
			log.Warn("plugin snapshot: load host of %s: %v", agentID, err)
		}
		return
	}
	snapshotPlugins(ctx, b.db, h.ID, list)
}
