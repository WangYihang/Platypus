package operations

import (
	"context"
	"io"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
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

// PluginsRequest names the host whose plugins an operation reads.
type PluginsRequest struct {
	HostTarget
}

func (r *PluginsRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// PluginList is the agent's installed-plugin inventory.
type PluginList struct {
	Plugins []*v2pb.PluginInfo `json:"plugins"`
}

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

func pluginAudit(action string) *AuditSpec {
	return &AuditSpec{Category: storage.CategoryAgent, Action: action}
}

func (s *Service) registerPlugins() {
	s.ListPlugins = define(s, Spec{Name: "list_plugins", Action: authz.PluginsRead}, s.listPlugins)
	s.PluginLogs = define(s, Spec{Name: "plugin_logs", Action: authz.PluginsRead}, s.pluginLogs)
	s.PluginCompat = define(s, Spec{Name: "plugin_compat", Action: authz.PluginsRead}, s.pluginCompat)
	s.UninstallPlugin = define(s, Spec{
		Name: "uninstall_plugin", Action: authz.PluginsManage, SideEffect: Destructive,
		Audit: pluginAudit("plugin.uninstall"),
	}, s.uninstallPlugin)
	s.EnablePlugin = define(s, Spec{
		Name: "enable_plugin", Action: authz.PluginsManage, SideEffect: Destructive,
		Audit: pluginAudit("plugin.enable"),
	}, s.enablePlugin)
	s.InstallPlugin = define(s, Spec{
		Name: "install_plugin", Action: authz.PluginsManage, SideEffect: Destructive,
		Audit: pluginAudit("plugin.install"),
	}, s.installPlugin)
}

// openPluginMgmtTo opens a plugin management stream to agentID.
func (s *Service) openPluginMgmtTo(agentID string, req *v2pb.PluginMgmtRequest, tag string) (io.ReadWriteCloser, error) {
	if s.links == nil {
		return nil, Errorf(KindUnsupported, "agent links not configured")
	}
	sess, sessionID, ok := s.links.GetWithSessionID(agentID)
	if !ok {
		return nil, Errorf(KindOffline, "agent not connected")
	}
	meta, err := proto.Marshal(req)
	if err != nil {
		return nil, &Error{Kind: KindInternal, Msg: "marshal mgmt request: " + err.Error(), Err: err}
	}
	stream, err := sess.Open(v2pb.StreamType_STREAM_TYPE_PLUGIN_MGMT, meta, tag+"-"+agentID+"-"+sessionID)
	if err != nil {
		log.Warn("agent.plugins.%s: open stream agent=%s err=%v", tag, agentID, err)
		return nil, &Error{Kind: KindUpstream, Msg: "open mgmt stream: " + err.Error(), Err: err}
	}
	return stream, nil
}

// pluginMgmt runs a one-reply plugin management request: an error the
// agent's manager reports is internal (500), as the routes always
// answered.
func (s *Service) pluginMgmt(ctx context.Context, c *Call, req *v2pb.PluginMgmtRequest, tag string) (*v2pb.PluginMgmtResponse, error) {
	agentID, err := needAgent(c)
	if err != nil {
		return nil, err
	}
	return s.pluginMgmtTo(ctx, agentID, req, tag)
}

// pluginMgmtTo is pluginMgmt to agentID.
func (s *Service) pluginMgmtTo(ctx context.Context, agentID string, req *v2pb.PluginMgmtRequest, tag string) (*v2pb.PluginMgmtResponse, error) {
	stream, err := s.openPluginMgmtTo(agentID, req, tag)
	if err != nil {
		return nil, err
	}
	defer func() { _ = stream.Close() }()
	// Detached from the request: a closed browser tab does not cut
	// a change short half-way.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), PluginMgmtTimeout)
	defer cancel()
	resp, err := ReadPluginMgmt(ctx, stream)
	if err != nil {
		return nil, &Error{Kind: KindUpstream, Msg: "read mgmt response: " + err.Error(), Err: err}
	}
	if resp.GetError() != "" {
		return nil, Errorf(KindInternal, "%s", resp.GetError())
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
	snapshotPlugins(ctx, s.db, h.ID, plugins)
	return plugins, nil
}

func (s *Service) listPlugins(ctx context.Context, c *Call, _ *PluginsRequest) (*PluginList, error) {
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
	return &PluginList{Plugins: plugins}, nil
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
		return nil, Errorf(KindInvalidArgument, "%s", logs.GetError())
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
		return nil, Errorf(KindInvalidArgument, "%s", msg)
	}
	snapshotRemoved(ctx, s.db, c.Host.ID, req.PluginID)
	return &Done{}, nil
}

func (s *Service) enablePlugin(ctx context.Context, c *Call, req *EnablePluginRequest) (*Done, error) {
	if req.BadInput != "" {
		return nil, Errorf(KindInvalidArgument, "%s", req.BadInput)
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
		return nil, Errorf(KindInvalidArgument, "%s", msg)
	}
	snapshotEnabled(ctx, s.db, c.Host.ID, req.PluginID, req.Enabled)
	return &Done{}, nil
}

// pluginCompat is served from the database, so it answers while the
// agent is offline.
func (s *Service) pluginCompat(ctx context.Context, c *Call, _ *PluginsRequest) (*PluginCompat, error) {
	blocks, err := s.db.PluginInstallBlocks().ListByAgent(ctx, c.Host.AgentID)
	if err != nil {
		return nil, &Error{Kind: KindInternal, Msg: "list install blocks", Err: err}
	}
	return &PluginCompat{Support: c.Host.AgentSupport, Blocks: blocks}, nil
}

// pluginActor names the caller in the agent's own plugin audit lines.
func pluginActor(c *Call) string { return "user:" + c.Caller.UserID }

// ReadPluginMgmt reads one PluginMgmtResponse off stream, giving up
// when ctx ends.
func ReadPluginMgmt(ctx context.Context, stream io.Reader) (*v2pb.PluginMgmtResponse, error) {
	type result struct {
		resp *v2pb.PluginMgmtResponse
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		resp := &v2pb.PluginMgmtResponse{}
		err := link.ReadFrame(stream, resp)
		ch <- result{resp, err}
	}()
	select {
	case r := <-ch:
		return r.resp, r.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
