package operations

import (
	"context"
	"errors"
	"slices"

	"golang.org/x/sync/errgroup"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Installs one plugin build on many hosts, as a stored bulk task
// (bulk_plugins.go). The build is fetched once and sent to a few agents at a
// time; each verifies the signature. One activity row has the selector and the
// counts.

// BulkInstallConcurrency caps the installs in flight in one bulk
// install.
const BulkInstallConcurrency = 4

// dryRunConcurrency: a host only lists its plugins then.
const dryRunConcurrency = 16

// Outcomes of one agent's install in a bulk install.
const (
	BulkInstallInstalled = "installed"
	// BulkInstallFailed: the agent reported a failed install (Code is
	// its error code), or the build could not be sent whole.
	BulkInstallFailed = "failed"
	// BulkInstallUnknown: the progress stream ended before a terminal
	// phase; how the install finished is not known.
	BulkInstallUnknown = "in_progress"
	// BulkInstallIncompatible: the agent cannot run the build (Code is
	// needs_agent_upgrade or unsupported_plugin); nothing was sent.
	BulkInstallIncompatible = "incompatible"
	// BulkInstallOffline: the agent was not connected.
	BulkInstallOffline = "offline"
	// BulkInstallNeedsApproval: the agent has the plugin and the build
	// widens what it may do; the request did not approve this change
	// (ScopeChange says what changes). Nothing was sent.
	BulkInstallNeedsApproval = "needs_approval"
	// BulkInstallUpToDate: an upgrade found the agent already running
	// the version; nothing was sent.
	BulkInstallUpToDate = "up_to_date"
	// BulkInstallReady: a dry run found nothing against the install.
	BulkInstallReady = "ready"
)

// bulkOutcomes are the outcome counts a bulk install or upgrade
// records in its activity row.
var bulkOutcomes = []string{
	BulkInstallInstalled, BulkInstallFailed, BulkInstallUnknown, BulkInstallIncompatible, BulkInstallOffline,
	BulkInstallNeedsApproval, BulkInstallUpToDate,
}

// CodePluginNotInstalled is the code of a failed upgrade on an agent
// that does not have the plugin.
const CodePluginNotInstalled = string(apierror.CodePluginNotInstalled)

// BulkInstallPluginRequest installs one plugin build on every agent.
// Resolve fetches the build once the call is authorized, as for
// InstallPluginRequest.
type BulkInstallPluginRequest struct {
	BulkRequest
	// Source names where the build came from (inline, marketplace).
	Source  string                                          `json:"source,omitempty"`
	Resolve func(ctx context.Context) (*PluginBuild, error) `json:"-"`
	// ScopeApproval approves the scope change on agents that already
	// have the plugin; in a bulk call it needs Digest, and approves
	// only agents whose change has that digest.
	ScopeApproval
	BulkTaskOptions
	// DryRun only says what would become of each agent.
	DryRun bool `json:"dry_run,omitempty"`
}

// BulkInstallReply is one agent's outcome.
type BulkInstallReply struct {
	AgentID string `json:"agent_id"`
	// Status is installed, failed, in_progress (the progress stream
	// ended early: outcome unknown), incompatible, offline,
	// needs_approval (the agent has the plugin and the build widens
	// its scope; nothing was sent), for an upgrade up_to_date, or in a
	// dry run ready.
	Status string `json:"status" enums:"installed,failed,in_progress,incompatible,offline,needs_approval,up_to_date,ready"`
	// Code is the agent's error code of a failed install,
	// needs_agent_upgrade / unsupported_plugin for an incompatible one,
	// scope_change_needs_approval, publisher_not_trusted /
	// publisher_key_conflict when the key lost its trust while the task
	// ran, or plugin_not_installed for an upgrade of an agent without
	// the plugin.
	Code string `json:"code,omitempty"`
	// Error explains a failed, incompatible or offline outcome.
	Error string `json:"error,omitempty"`
	// Missing lists what an incompatible agent lacks.
	Missing  []string          `json:"missing,omitempty"`
	Progress []InstallProgress `json:"progress,omitempty"`
	// FromVersion is the version the agent had, if any.
	FromVersion string `json:"from_version,omitempty"`
	// WithdrawnReason says, in a dry run, why the plugin index withdrew
	// FromVersion, if it did.
	WithdrawnReason string `json:"withdrawn_reason,omitempty"`
	// ScopeChange is the change over the installed plugin, if any;
	// approve a needs_approval agent by sending its digest back.
	ScopeChange *ScopeChange `json:"scope_change,omitempty"`
}

// InstallProgress is one progress frame of a plugin install.
type InstallProgress struct {
	Phase        string `json:"phase"`
	BytesDone    uint64 `json:"bytes_done,omitempty"`
	BytesTotal   uint64 `json:"bytes_total,omitempty"`
	ErrorCode    string `json:"error_code,omitempty"`
	ErrorMessage string `json:"error_message,omitempty"`
}

// InstallProgressRows renders install progress frames.
func InstallProgressRows(frames []*v2pb.PluginInstallProgress) []InstallProgress {
	out := make([]InstallProgress, 0, len(frames))
	for _, p := range frames {
		out = append(out, InstallProgress{
			Phase:        p.GetPhase().String(),
			BytesDone:    p.GetBytesDone(),
			BytesTotal:   p.GetBytesTotal(),
			ErrorCode:    p.GetErrorCode(),
			ErrorMessage: p.GetErrorMessage(),
		})
	}
	return out
}

// BulkInstallResult is every agent's outcome, in request order
// (repeated agents once).
type BulkInstallResult struct {
	PluginID string
	Version  string
	Replies  []BulkInstallReply
	// Task is the stored task of an async call, which has no replies
	// yet.
	Task *BulkTaskView
}

func (s *Service) registerBulkPluginInstall() {
	s.BulkInstallPlugin = define(s, Spec{
		Name: "bulk_install_plugin", Action: authz.PluginsManage, Reach: ReachHost, SideEffect: Destructive, RateLimited: true,
		Audit: &AuditSpec{Category: storage.CategoryAgent, Action: "plugin.install.bulk", Target: TargetProject},
	}, s.bulkInstallPlugin)
}

func (s *Service) bulkInstallPlugin(ctx context.Context, c *Call, req *BulkInstallPluginRequest) (*BulkInstallResult, error) {
	return s.bulkPush(ctx, c, &bulkPush{
		kind: bulkKindPluginInstall, BulkRequest: req.BulkRequest, BulkTaskOptions: req.BulkTaskOptions,
		source: req.Source, resolve: req.Resolve, approval: req.ScopeApproval, dryRun: req.DryRun,
	})
}

// checkRequested refuses an upgrade granting families the build does
// not request: they are the same for every agent.
func (p *pushPlan) checkRequested() error {
	if !p.upgrade {
		return nil
	}
	m, err := pluginbundle.ParseManifest(p.build.Manifest)
	if err != nil {
		return Errorf(apierror.CodeInvalidArgument, "manifest: %v", err)
	}
	_, err = upgradeGrants(nil, p.requested, m)
	return err
}

// bulkPush is a bulk install or upgrade: one build for every agent of the
// request.
type bulkPush struct {
	BulkRequest
	BulkTaskOptions
	kind    string
	source  string
	resolve func(ctx context.Context) (*PluginBuild, error)
	// requested are the families an upgrade grants beyond each host's
	// own grant.
	requested []string
	approval  ScopeApproval
	dryRun    bool
}

// checkBulkPush refuses what needs no build to be refused.
func (s *Service) checkBulkPush(c *Call, req *bulkPush) error {
	if err := needAgents(c, &req.BulkRequest); err != nil {
		return err
	}
	switch {
	case req.resolve == nil:
		return Errorf(apierror.CodeInvalidArgument, "no plugin build to install")
	case req.approval.Confirm && req.approval.Digest == "":
		return Errorf(apierror.CodeInvalidArgument, "confirm_scope_change in a bulk call needs scope_digest: the digest of the one scope change it approves")
	case s.links == nil:
		return Errorf(apierror.CodeNotConfigured, "agent links not configured")
	}
	return nil
}

// bulkPush resolves one build, vets its publisher and pushes it to every
// agent, a few at a time, as a bulk task, recording the outcome counts.
func (s *Service) bulkPush(ctx context.Context, c *Call, req *bulkPush) (*BulkInstallResult, error) {
	if err := s.checkBulkPush(c, req); err != nil {
		return nil, err
	}
	if req.source != "" {
		c.setMeta("source", req.source)
	}
	hosts := taskHosts(c.Hosts)
	c.setMeta("agents", len(hosts))
	build, err := resolveBuild(ctx, req.resolve)
	if err != nil {
		return nil, err
	}
	c.setMeta("plugin_id", build.PluginID)
	c.setMeta("version", build.Version)
	// Vetted here for every agent: a refused key reaches none. Each
	// host's turn vets it again.
	pub, err := s.checkPublisher(ctx, c, build)
	if err != nil {
		return nil, err
	}
	p := &pushPlan{build: build, pub: pub, upgrade: req.kind == bulkKindPluginUpgrade, requested: req.requested, approval: req.approval}
	if err := p.checkRequested(); err != nil {
		return nil, err
	}
	if req.dryRun {
		c.skipAudit()
		return s.dryPush(ctx, c, p)
	}
	if req.approval.Digest != "" {
		c.setMeta("scope_digest", req.approval.Digest)
	}
	t, err := s.createPluginTask(ctx, c, req, p, hosts)
	if err != nil {
		return nil, err
	}
	out := &BulkInstallResult{PluginID: build.PluginID, Version: build.Version}
	if req.Async {
		v := s.bulkTaskView(ctx, t, map[string]string{})
		s.bulk.start(ctx, t.ID, nil)
		out.Task = &v
		return out, nil
	}
	// Detached from the request: every host still gets the install when
	// the caller goes away.
	ctx = context.WithoutCancel(ctx)
	if err := s.bulk.wait(ctx, t.ID); err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "wait for task", Err: err}
	}
	rows, err := s.db.BulkTasks().Hosts(ctx, storage.AllHosts(), t.ID, storage.BulkHostFilter{})
	if err != nil {
		return nil, &Error{Kind: apierror.CodeInternal, Msg: "read task", Err: err}
	}
	counts := map[string]int{}
	out.Replies = make([]BulkInstallReply, len(rows))
	for i, h := range rows {
		out.Replies[i] = bulkInstallReply(h)
		counts[out.Replies[i].Status]++
	}
	for _, k := range bulkOutcomes {
		c.setMeta(k, counts[k])
	}
	return out, nil
}

// installOnHost pushes p's build to one host and classifies the
// outcome: the host's live plugin list decides the grant and the scope
// change, then the compatibility check, the approval and the push.
func (s *Service) installOnHost(ctx context.Context, h *storage.Host, actor string, p *pushPlan, source string) BulkInstallReply {
	r, hp := s.checkHost(ctx, h, p)
	if r.Status != BulkInstallReady {
		return r
	}
	res, err := s.pushPlanned(ctx, h, actor, hp, source)
	if err != nil {
		r.Status, r.Error = pushFailure(err)
		return r
	}
	r.Status, r.Progress = res.Status, InstallProgressRows(res.Progress)
	if res.Status == BulkInstallFailed {
		r.Code, r.Error = installFailure(res.Progress)
	}
	return r
}

// checkHost is what installOnHost finds before it sends anything: the plan of
// a host that is ready, or why it gets nothing.
func (s *Service) checkHost(ctx context.Context, h *storage.Host, p *pushPlan) (BulkInstallReply, *hostPlan) {
	r := BulkInstallReply{AgentID: h.AgentID}
	hp, err := s.planHost(ctx, h, p)
	if hp != nil && hp.was != nil {
		r.FromVersion, r.ScopeChange = hp.was.GetVersion(), hp.change
	}
	switch {
	case KindOf(err) == apierror.CodeOffline:
		r.Status, r.Error = BulkInstallOffline, "agent not connected"
		return r, nil
	case KindOf(err) == apierror.CodeNotFound && p.upgrade:
		r.Status, r.Code, r.Error = BulkInstallFailed, CodePluginNotInstalled, err.Error()
		return r, nil
	case err != nil:
		r.Status, r.Error = BulkInstallFailed, err.Error()
		return r, nil
	}
	if p.upgrade && hp.was.GetVersion() == hp.build.Version && !hp.change.PublisherChanged {
		r.Status = BulkInstallUpToDate
		return r, nil
	}
	if err := checkPluginCompat(h, hp.build); err != nil {
		var inc *PluginIncompatible
		errors.As(err, &inc)
		r.Status, r.Code, r.Error, r.Missing = BulkInstallIncompatible, inc.Code, inc.Reason, inc.Missing
		return r, nil
	}
	if err := hp.approve(); err != nil {
		r.Status, r.Code, r.Error = BulkInstallNeedsApproval, CodeScopeChangeNeedsApproval, err.Error()
		return r, nil
	}
	r.Status = BulkInstallReady
	return r, hp
}

// dryPush checks p on every host of the call, a few at a time.
func (s *Service) dryPush(ctx context.Context, c *Call, p *pushPlan) (*BulkInstallResult, error) {
	seen := map[string]bool{}
	hosts := slices.DeleteFunc(slices.Clone(c.Hosts), func(h *storage.Host) bool {
		again := seen[h.ID]
		seen[h.ID] = true
		return again
	})
	out := &BulkInstallResult{PluginID: p.build.PluginID, Version: p.build.Version, Replies: make([]BulkInstallReply, len(hosts))}
	withdrawn := s.WithdrawnVersions(ctx, p.build.PluginID)
	var g errgroup.Group
	g.SetLimit(dryRunConcurrency)
	for i, h := range hosts {
		g.Go(func() error {
			r, _ := s.checkHost(ctx, h, p)
			r.WithdrawnReason = withdrawn[r.FromVersion]
			out.Replies[i] = r
			return nil
		})
	}
	_ = g.Wait()
	return out, ctx.Err()
}

// pushFailure is the outcome of an install that ended without the agent's
// word. The request is in the stream's header: once that may have left,
// the agent may have it, but it installs only a build it got whole.
func pushFailure(err error) (status, msg string) {
	var unsent *link.NotSentError
	switch {
	case KindOf(err) == apierror.CodeOffline:
		return BulkInstallOffline, "agent not connected"
	case KindOf(err) == apierror.CodeUpstream && !errors.As(err, &unsent) && !errors.Is(err, ErrBuildCutShort):
		return BulkInstallUnknown, err.Error()
	}
	return BulkInstallFailed, err.Error()
}

// installFailure is the error code and message of the last progress
// frame that carries one.
func installFailure(progress []*v2pb.PluginInstallProgress) (code, msg string) {
	for _, p := range slices.Backward(progress) {
		if p.GetErrorCode() != "" || p.GetErrorMessage() != "" {
			return p.GetErrorCode(), p.GetErrorMessage()
		}
	}
	return "", ""
}
