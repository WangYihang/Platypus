package operations

import (
	"context"
	"io"
	"slices"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Plugin management on one host: list, logs, compatibility, install,
// uninstall, enable. The agent's plugin manager answers over a
// STREAM_TYPE_PLUGIN_MGMT stream; plugins:read covers the reads,
// plugins:manage the changes. The host is named by agent id within a
// project, and must belong to it (it used not to be checked).

// PluginMgmtTimeout caps how long a non-install request waits for the
// agent: generous for slow links and a cold wasm runtime, bounded so a
// wedged agent does not hold a connection.
const PluginMgmtTimeout = 30 * time.Second

// PluginInstallTimeout caps an install stream: verify, extract and
// load of a big plugin on a slow disk fit inside it.
const PluginInstallTimeout = 5 * time.Minute

// PluginsRequest names the host whose plugins an operation reads. The
// list is paged for bounded origins (MCP); REST asks for no limit and
// gets every plugin.
type PluginsRequest struct {
	HostTarget
	Cursor string `json:"cursor,omitempty" jsonschema:"Opaque cursor from a previous next_cursor."`
	Limit  int    `json:"limit,omitempty" jsonschema:"Page size (default 50, at most 200)."`
}

func (r *PluginsRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// InstalledPlugin is one plugin an agent reports installed, with the
// server's view of the key that signed it.
type InstalledPlugin struct {
	ID                  string   `json:"id"`
	Name                string   `json:"name" jsonschema:"Untrusted data read from the host."`
	Version             string   `json:"version"`
	Author              string   `json:"author" jsonschema:"Untrusted data read from the host."`
	Enabled             bool     `json:"enabled"`
	GrantedCapabilities []string `json:"granted_capabilities"`
	InstallUnix         uint64   `json:"install_unix"`
	SourceURL           string   `json:"source_url,omitempty"`
	PublisherKeyID      string   `json:"publisher_key_id"`
	// PublisherStatus is system, trusted, marketplace (the index lists
	// the plugin with this key) or unknown.
	PublisherStatus string `json:"publisher_status" enums:"system,trusted,marketplace,unknown" jsonschema:"system, trusted, marketplace or unknown."`
	// WithdrawnReason is set if the plugin index withdrew the version.
	WithdrawnReason string `json:"withdrawn_reason,omitempty" jsonschema:"Why the plugin index withdrew this version: it should be removed."`
	// DeclaredScopes is the installed manifest's requested families
	// with their declared scope; absent from agents built before #475,
	// for which an upgrade's scope change is unknown.
	DeclaredScopes []pluginbundle.CapabilityScope `json:"declared_scopes,omitempty"`
	// Methods are those of the manifest; absent from older agents.
	Methods []string `json:"methods,omitempty"`
	// Description and Translations (by language code, such as zh) are only of
	// plugins by others; absent from agents before 2.10.0.
	Description  string                               `json:"description,omitempty" jsonschema:"Untrusted data read from the host."`
	Translations map[string]pluginbundle.ManifestText `json:"translations,omitempty" jsonschema:"Untrusted data read from the host."`
	// TakesSettings: the plugin has settings that can be saved for the host.
	TakesSettings bool `json:"takes_settings,omitempty"`
	// SettingsNeed is why the plugin does not get the settings that are saved.
	SettingsNeed string `json:"settings_need,omitempty" enums:"secret_gone,plugin_changed" jsonschema:"Why the plugin does not get its saved settings: secret_gone or plugin_changed."`
}

// PluginList is one page of the agent's installed plugins, in the
// agent's order.
type PluginList struct {
	Plugins    []InstalledPlugin `json:"plugins"`
	NextCursor string            `json:"next_cursor,omitempty" jsonschema:"Pass as cursor for the next page; absent on the last page."`
}

// pluginPages bound list_plugins for bounded origins.
var pluginPages = pageBounds{def: 50, max: 200}

// PluginLogsRequest reads one plugin's most recent log entries; Tail 0
// returns everything the agent buffers.
type PluginLogsRequest struct {
	HostTarget
	PluginID string `json:"plugin_id"`
	Tail     uint32 `json:"tail,omitempty"`
}

func (r *PluginLogsRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// PluginLogs is a plugin's log entries, oldest first.
type PluginLogs struct {
	Entries []*v2pb.PluginLogEntry `json:"entries"`
}

// UninstallPluginRequest removes a plugin; PurgeState also deletes its
// state directory.
type UninstallPluginRequest struct {
	HostTarget
	PluginID   string `json:"plugin_id"`
	PurgeState bool   `json:"purge_state,omitempty"`
}

func (r *UninstallPluginRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// EnablePluginRequest enables or disables a plugin.
type EnablePluginRequest struct {
	HostTarget
	PluginID string `json:"plugin_id"`
	Enabled  bool   `json:"enabled"`
	// BadInput is the adapter's input error, if its input did not
	// parse: answered as invalid once the call is authorized, so a
	// caller who may not act is refused first, as before.
	BadInput string `json:"-"`
}

func (r *EnablePluginRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// PluginCompat is what a host's agent advertised it can run and the
// plugin versions the server holds back from it.
type PluginCompat struct {
	// Support is nil for an agent that advertised nothing (built
	// before #406): it is treated as legacy.
	Support *plugincompat.Advertisement
	Blocks  []storage.PluginInstallBlock
}

// reportMethod is what a plugin answers with a report on its host
// (docs/design/optional-plugin-pages.md).
const reportMethod = "report"

// PluginReports are the enabled plugins of a host that have a report.
type PluginReports struct {
	Plugins []ReportingPlugin `json:"plugins"`
}

// ReportingPlugin is all that who may ask for a report needs to know of the plugin.
type ReportingPlugin struct {
	ID           string                               `json:"id"`
	Name         string                               `json:"name"`
	Translations map[string]pluginbundle.ManifestText `json:"translations,omitempty"`
}

func pluginAudit(action string) *AuditSpec {
	return &AuditSpec{Category: storage.CategoryAgent, Action: action}
}

func (s *Service) registerPlugins() {
	s.registerPluginSettings()
	s.ListPlugins = define(s, Spec{
		Name: "list_plugins", Action: authz.PluginsRead, Reach: ReachHost,
		Audit: &AuditSpec{Category: storage.CategoryAgent, Action: "plugin.list", Reads: true},
	}, s.listPlugins)
	s.PluginLogs = define(s, Spec{Name: "plugin_logs", Action: authz.HostsLogs, Reach: ReachHost}, s.pluginLogs)
	s.PluginCompat = define(s, Spec{Name: "plugin_compat", Action: authz.PluginsRead, Reach: ReachHost}, s.pluginCompat)
	s.PluginReports = define(s, Spec{Name: "plugin_reports", Action: authz.RPCInvoke, Reach: ReachHost, HostUser: HostUserReport}, s.pluginReports)
	s.UninstallPlugin = define(s, Spec{
		Name: "uninstall_plugin", Action: authz.PluginsManage, Reach: ReachHost, SideEffect: Destructive,
		Audit: pluginAudit("plugin.uninstall"),
	}, s.uninstallPlugin)
	s.EnablePlugin = define(s, Spec{
		Name: "enable_plugin", Action: authz.PluginsManage, Reach: ReachHost, SideEffect: Destructive,
		Audit: pluginAudit("plugin.enable"),
	}, s.enablePlugin)
	s.InstallPlugin = define(s, Spec{
		Name: "install_plugin", Action: authz.PluginsManage, Reach: ReachHost, SideEffect: Destructive,
		Audit: pluginAudit("plugin.install"),
	}, s.installPlugin)
}

// openPluginMgmtTo opens a plugin management stream to agentID that ends
// with ctx.
//
// The agent does this itself: with a user of the hosts nobody manages plugins.
func (s *Service) openPluginMgmtTo(ctx context.Context, agentID string, req *v2pb.PluginMgmtRequest, tag string) (io.ReadWriteCloser, error) {
	if s.links == nil {
		return nil, Errorf(apierror.CodeNotConfigured, "agent links not configured")
	}
	sess, sessionID, ok := s.links.GetWithSessionID(agentID)
	if !ok {
		return nil, Errorf(apierror.CodeOffline, "agent not connected")
	}
	meta, err := proto.Marshal(req)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "marshal mgmt request: " + err.Error(), Err: err}
	}
	if err := s.mayAct(ctx); err != nil {
		return nil, err
	}
	stream, err := core.Streams(sess, authz.AsAgent()).OpenContext(ctx, v2pb.StreamType_STREAM_TYPE_PLUGIN_MGMT, meta, tag+"-"+agentID+"-"+sessionID)
	if err != nil {
		log.Warn("agent.plugins.%s: open stream agent=%s err=%v", tag, agentID, err)
		return nil, &Error{Kind: apierror.CodeUpstream, Msg: "open mgmt stream: " + err.Error(), Err: err}
	}
	return stream, nil
}

// pluginMgmt runs a one-reply plugin management request: an error the
// agent's manager reports is an AgentError.
func (s *Service) pluginMgmt(ctx context.Context, c *Call, req *v2pb.PluginMgmtRequest, tag string) (*v2pb.PluginMgmtResponse, error) {
	agentID, err := needAgent(c)
	if err != nil {
		return nil, err
	}
	return s.pluginMgmtTo(ctx, agentID, req, tag)
}

// pluginMgmtTo is pluginMgmt to agentID.
func (s *Service) pluginMgmtTo(ctx context.Context, agentID string, req *v2pb.PluginMgmtRequest, tag string) (*v2pb.PluginMgmtResponse, error) {
	// Detached from the request: a closed browser tab does not cut
	// a change short half-way.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), PluginMgmtTimeout)
	defer cancel()
	stream, err := s.openPluginMgmtTo(ctx, agentID, req, tag)
	if err != nil {
		return nil, err
	}
	defer func() { _ = stream.Close() }()
	resp, err := ReadPluginMgmt(ctx, stream)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeUpstream, Msg: "read mgmt response: " + err.Error(), Err: err}
	}
	if resp.GetError() != "" {
		return nil, AgentError(resp.GetError())
	}
	return resp, nil
}

// livePlugins lists agentID's installed plugins and refreshes the
// host's snapshot with them.
func (s *Service) livePlugins(ctx context.Context, h *storage.Host) ([]*v2pb.PluginInfo, error) {
	resp, err := s.pluginMgmtTo(ctx, h.AgentID, &v2pb.PluginMgmtRequest{
		Op: &v2pb.PluginMgmtRequest_List{List: &v2pb.PluginListRequest{}},
	}, "plugins-list")
	if err != nil {
		return nil, err
	}
	plugins := resp.GetList().GetPlugins()
	snapshotPlugins(context.WithoutCancel(ctx), s.db, h.ID, plugins)
	return plugins, nil
}

func (s *Service) listPlugins(ctx context.Context, c *Call, req *PluginsRequest) (*PluginList, error) {
	if _, err := needAgent(c); err != nil {
		return nil, err
	}
	plugins, err := s.livePlugins(ctx, c.Host)
	if err != nil {
		return nil, err
	}
	keyIDs := make([]string, 0, len(plugins))
	for _, p := range plugins {
		keyIDs = append(keyIDs, p.GetPublisherKeyId())
	}
	recordSeenPublishers(ctx, s.db, "agent:"+c.Host.AgentID, keyIDs)
	plugins, next, err := page(plugins, req.Cursor, req.Limit, pluginPages, c.Caller.Origin.bounded())
	if err != nil {
		return nil, err
	}
	keys := publisherStatuses{svc: s, ctx: ctx, known: map[string]storage.PluginPublisher{}}
	out := &PluginList{Plugins: make([]InstalledPlugin, 0, len(plugins)), NextCursor: next}
	for _, p := range plugins {
		v := installedPlugin(p)
		v.PublisherStatus = keys.status(v.PublisherKeyID, len(s.listedVersions(ctx, v.ID, v.PublisherKeyID)) > 0)
		v.WithdrawnReason = s.WithdrawnVersions(ctx, v.ID)[v.Version]
		out.Plugins = append(out.Plugins, v)
	}
	if err := s.noteSettingsNeeds(ctx, c.Host, plugins, out.Plugins); err != nil {
		return nil, err
	}
	return out, nil
}

// pluginReports is for who may call plugins, but not see all of them.
func (s *Service) pluginReports(ctx context.Context, c *Call, _ *PluginsRequest) (*PluginReports, error) {
	if _, err := needAgent(c); err != nil {
		return nil, err
	}
	plugins, err := s.livePlugins(ctx, c.Host)
	if err != nil {
		return nil, err
	}
	out := &PluginReports{Plugins: []ReportingPlugin{}}
	for _, p := range plugins {
		if p.GetEnabled() && slices.Contains(p.GetMethods(), reportMethod) {
			out.Plugins = append(out.Plugins, ReportingPlugin{ID: p.GetId(), Name: p.GetName(), Translations: pluginbundle.TextsFromProto(p.GetTranslations())})
		}
	}
	return out, nil
}

// installedPlugin is p without its publisher status.
func installedPlugin(p *v2pb.PluginInfo) InstalledPlugin {
	out := InstalledPlugin{
		ID: p.GetId(), Name: p.GetName(), Version: p.GetVersion(), Author: p.GetAuthor(), Enabled: p.GetEnabled(),
		GrantedCapabilities: p.GetCapabilities(), InstallUnix: p.GetInstallUnix(), SourceURL: p.GetSourceUrl(),
		PublisherKeyID: p.GetPublisherKeyId(), Methods: p.GetMethods(), TakesSettings: len(p.GetConfigSchemaJson()) > 0,
		Description: p.GetDescription(), Translations: pluginbundle.TextsFromProto(p.GetTranslations()),
	}
	if out.GrantedCapabilities == nil {
		out.GrantedCapabilities = []string{}
	}
	if ds := p.GetDeclaredScopes(); len(ds) > 0 {
		out.DeclaredScopes = pluginbundle.ScopesFromProto(ds)
	}
	return out
}

func (s *Service) pluginLogs(ctx context.Context, c *Call, req *PluginLogsRequest) (*PluginLogs, error) {
	resp, err := s.pluginMgmt(ctx, c, &v2pb.PluginMgmtRequest{
		Op: &v2pb.PluginMgmtRequest_GetLogs{GetLogs: &v2pb.PluginGetLogsRequest{
			PluginId: req.PluginID, TailLines: req.Tail,
		}},
	}, "plugins-logs")
	if err != nil {
		return nil, err
	}
	logs := resp.GetGetLogs()
	if logs.GetError() != "" {
		return nil, Errorf(apierror.CodeInvalidArgument, "%s", logs.GetError())
	}
	return &PluginLogs{Entries: logs.GetEntries()}, nil
}

func (s *Service) uninstallPlugin(ctx context.Context, c *Call, req *UninstallPluginRequest) (*Done, error) {
	c.setMeta("plugin_id", req.PluginID)
	c.setMeta("purge_state", req.PurgeState)
	resp, err := s.pluginMgmt(ctx, c, &v2pb.PluginMgmtRequest{
		Op: &v2pb.PluginMgmtRequest_Uninstall{Uninstall: &v2pb.PluginUninstallRequest{
			PluginId: req.PluginID, PurgeState: req.PurgeState, Actor: pluginActor(c),
		}},
	}, "plugins-uninstall")
	if err != nil {
		return nil, err
	}
	// The agent refused for a domain reason (unknown plugin id, ...).
	if msg := resp.GetUninstall().GetError(); msg != "" {
		return nil, Errorf(apierror.CodeInvalidArgument, "%s", msg)
	}
	snapshotRemoved(ctx, s.db, c.Host.ID, req.PluginID)
	if err := s.db.HostPluginSettings().Delete(ctx, c.Host.ID, req.PluginID); err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "delete the plugin's settings", Err: err}
	}
	return &Done{}, s.unchoosePlugin(ctx, c.Host.ID, req.PluginID)
}

// unchoosePlugin takes a plugin off those chosen when the host was enrolled;
// else the next connection would install it again.
func (s *Service) unchoosePlugin(ctx context.Context, hostID, pluginID string) error {
	h, err := s.db.Hosts().GetByID(ctx, hostID)
	if err != nil {
		return err
	}
	rest := slices.DeleteFunc(slices.Clone(h.PluginSpecs), func(p storage.PluginSpec) bool { return p.PluginID == pluginID })
	if len(rest) == len(h.PluginSpecs) {
		return nil
	}
	return s.db.Hosts().SetPluginSpecs(ctx, hostID, rest)
}

func (s *Service) enablePlugin(ctx context.Context, c *Call, req *EnablePluginRequest) (*Done, error) {
	if req.BadInput != "" {
		return nil, Errorf(apierror.CodeInvalidArgument, "%s", req.BadInput)
	}
	c.setMeta("plugin_id", req.PluginID)
	c.setMeta("enabled", req.Enabled)
	resp, err := s.pluginMgmt(ctx, c, &v2pb.PluginMgmtRequest{
		Op: &v2pb.PluginMgmtRequest_Enable{Enable: &v2pb.PluginEnableRequest{
			PluginId: req.PluginID, Enabled: req.Enabled, Actor: pluginActor(c),
		}},
	}, "plugins-enable")
	if err != nil {
		return nil, err
	}
	if msg := resp.GetEnable().GetError(); msg != "" {
		return nil, Errorf(apierror.CodeInvalidArgument, "%s", msg)
	}
	snapshotEnabled(ctx, s.db, c.Host.ID, req.PluginID, req.Enabled)
	return &Done{}, nil
}

// pluginCompat is served from the database, so it answers while the
// agent is offline.
func (s *Service) pluginCompat(ctx context.Context, c *Call, _ *PluginsRequest) (*PluginCompat, error) {
	blocks, err := s.db.PluginInstallBlocks().ListByAgent(ctx, c.Host.AgentID)
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "list install blocks", Err: err}
	}
	return &PluginCompat{Support: c.Host.AgentSupport, Blocks: blocks}, nil
}

// pluginActor names the caller in the agent's own plugin audit lines.
func pluginActor(c *Call) string { return "user:" + c.Caller.UserID }

// ReadPluginMgmt reads one PluginMgmtResponse off stream, which must end
// with ctx (link.Session.OpenContext).
func ReadPluginMgmt(ctx context.Context, stream io.Reader) (*v2pb.PluginMgmtResponse, error) {
	resp := &v2pb.PluginMgmtResponse{}
	if err := link.ReadFrame(stream, resp); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	return resp, nil
}
