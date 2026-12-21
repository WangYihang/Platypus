package operations

import (
	"context"
	"errors"
	"sync"

	"github.com/WangYihang/Platypus/internal/agent/plugin"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Bulk plugin install (#508): one plugin build on every agent of a
// bulk request. The build is resolved once (uploaded once, or fetched
// from the marketplace once) and streamed to each agent, a few at a
// time; each agent verifies the signature itself, as for a single
// install. One activity row records the selector and the outcome
// counts.

// BulkInstallConcurrency caps the installs in flight in one bulk
// install.
const BulkInstallConcurrency = 4

// Outcomes of one agent's install in a bulk install.
const (
	BulkInstallInstalled = "installed"
	// BulkInstallFailed: the agent reported a failed install (Code is
	// its error code), or the install could not be sent.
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
	// (ScopeChange says what changes). Nothing was sent (#475).
	BulkInstallNeedsApproval = "needs_approval"
	// BulkInstallUpToDate: an upgrade found the agent already running
	// the version; nothing was sent.
	BulkInstallUpToDate = "up_to_date"
)

// bulkOutcomes are the outcome counts a bulk install or upgrade
// records in its activity row.
var bulkOutcomes = []string{
	BulkInstallInstalled, BulkInstallFailed, BulkInstallUnknown, BulkInstallIncompatible, BulkInstallOffline,
	BulkInstallNeedsApproval, BulkInstallUpToDate,
}

// CodePluginNotInstalled is the code of a failed upgrade on an agent
// that does not have the plugin.
const CodePluginNotInstalled = "plugin_not_installed"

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
}

// BulkInstallReply is one agent's outcome.
type BulkInstallReply struct {
	AgentID string
	// Status is one of the BulkInstall* outcomes.
	Status string
	// Code is the agent's error code of a failed install, or the
	// reason code of an incompatible one.
	Code string
	// Error explains a failed, incompatible or offline outcome.
	Error string
	// Missing lists what an incompatible agent lacks.
	Missing  []string
	Progress []*v2pb.PluginInstallProgress
	// FromVersion is the version the agent had, if any.
	FromVersion string
	// ScopeChange is the change over the installed plugin, if any.
	ScopeChange *ScopeChange
}

// BulkInstallResult is every agent's outcome, in request order
// (repeated agents once).
type BulkInstallResult struct {
	PluginID string
	Version  string
	Replies  []BulkInstallReply
}

func (s *Service) registerBulkPluginInstall() {
	s.BulkInstallPlugin = define(s, Spec{
		Name: "bulk_install_plugin", Action: authz.PluginsManage, SideEffect: Destructive, RateLimited: true,
		Audit: &AuditSpec{Category: storage.CategoryAgent, Action: "plugin.install.bulk", Target: TargetProject},
	}, s.bulkInstallPlugin)
}

func (s *Service) bulkInstallPlugin(ctx context.Context, c *Call, req *BulkInstallPluginRequest) (*BulkInstallResult, error) {
	return s.bulkPush(ctx, c, &req.BulkRequest, req.Source, req.Resolve, func(b *PluginBuild, pub vettedPublisher) *pushPlan {
		return &pushPlan{build: b, pub: pub, approval: req.ScopeApproval}
	}, req.ScopeApproval)
}

// checkRequested refuses an upgrade granting families the build does
// not request: they are the same for every agent.
func (p *pushPlan) checkRequested() error {
	if !p.upgrade {
		return nil
	}
	m, err := plugin.ParseManifest(p.build.Manifest)
	if err != nil {
		return Errorf(KindInvalidArgument, "manifest: %v", err)
	}
	_, err = upgradeGrants(nil, p.requested, m)
	return err
}

// bulkPush resolves one build, vets its publisher once and pushes it
// to every agent of req as plan says, a few at a time, recording the
// outcome counts.
func (s *Service) bulkPush(ctx context.Context, c *Call, req *BulkRequest, source string,
	resolve func(ctx context.Context) (*PluginBuild, error), plan func(*PluginBuild, vettedPublisher) *pushPlan, approval ScopeApproval,
) (*BulkInstallResult, error) {
	if err := needAgents(c, req); err != nil {
		return nil, err
	}
	if resolve == nil {
		return nil, Errorf(KindInvalidArgument, "no plugin build to install")
	}
	if approval.Confirm && approval.Digest == "" {
		return nil, Errorf(KindInvalidArgument, "confirm_scope_change in a bulk call needs scope_digest: the digest of the one scope change it approves")
	}
	if s.links == nil {
		return nil, Errorf(KindUnsupported, "agent links not configured")
	}
	if source != "" {
		c.setMeta("source", source)
	}
	hosts := distinctHosts(c.Hosts)
	c.setMeta("agents", len(hosts))
	build, err := resolve(ctx)
	if err != nil {
		return nil, err
	}
	c.setMeta("plugin_id", build.PluginID)
	c.setMeta("version", build.Version)
	// Vetted once for every agent: a refused key reaches none.
	pub, err := s.checkPublisher(ctx, c, build)
	if err != nil {
		return nil, err
	}
	p := plan(build, pub)
	if err := p.checkRequested(); err != nil {
		return nil, err
	}
	if approval.Digest != "" {
		c.setMeta("scope_digest", approval.Digest)
	}

	out := &BulkInstallResult{PluginID: build.PluginID, Version: build.Version, Replies: make([]BulkInstallReply, len(hosts))}
	// Detached from the request: hosts not yet started still get the
	// install when the caller goes away.
	dctx := context.WithoutCancel(ctx)
	actor := pluginActor(c)
	sem := make(chan struct{}, BulkInstallConcurrency)
	var wg sync.WaitGroup
	for i, h := range hosts {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			out.Replies[i] = s.installOnHost(dctx, h, actor, p, source)
		}()
	}
	wg.Wait()

	counts := map[string]int{}
	for _, r := range out.Replies {
		counts[r.Status]++
	}
	for _, k := range bulkOutcomes {
		c.setMeta(k, counts[k])
	}
	return out, nil
}

// installOnHost pushes p's build to one host and classifies the
// outcome: the host's live plugin list decides the grant and the scope
// change, then the approval, the compatibility check and the push.
func (s *Service) installOnHost(ctx context.Context, h *storage.Host, actor string, p *pushPlan, source string) BulkInstallReply {
	r := BulkInstallReply{AgentID: h.AgentID}
	hp, err := s.planHost(ctx, h, p)
	if hp != nil && hp.was != nil {
		r.FromVersion, r.ScopeChange = hp.was.GetVersion(), hp.change
	}
	switch {
	case KindOf(err) == KindOffline:
		r.Status, r.Error = BulkInstallOffline, "agent not connected"
		return r
	case KindOf(err) == KindNotFound && p.upgrade:
		r.Status, r.Code, r.Error = BulkInstallFailed, CodePluginNotInstalled, err.Error()
		return r
	case err != nil:
		r.Status, r.Error = BulkInstallFailed, err.Error()
		return r
	}
	if p.upgrade && hp.was.GetVersion() == hp.build.Version && !hp.change.PublisherChanged {
		r.Status = BulkInstallUpToDate
		return r
	}
	if err := hp.approve(); err != nil {
		r.Status, r.Code, r.Error = BulkInstallNeedsApproval, CodeScopeChangeNeedsApproval, err.Error()
		return r
	}
	if err := checkPluginCompat(h, hp.build); err != nil {
		var inc *PluginIncompatible
		errors.As(err, &inc)
		r.Status, r.Code, r.Error, r.Missing = BulkInstallIncompatible, inc.Code, inc.Reason, inc.Missing
		return r
	}
	res, err := s.pushPlanned(ctx, h, actor, hp, source)
	switch {
	case KindOf(err) == KindOffline:
		r.Status, r.Error = BulkInstallOffline, "agent not connected"
		return r
	case err != nil:
		r.Status, r.Error = BulkInstallFailed, err.Error()
		return r
	}
	r.Status, r.Progress = res.Status, res.Progress
	if res.Status == BulkInstallFailed {
		r.Code, r.Error = installFailure(res.Progress)
	}
	return r
}

// installFailure is the error code and message of the last progress
// frame that carries one.
func installFailure(progress []*v2pb.PluginInstallProgress) (code, msg string) {
	for i := len(progress) - 1; i >= 0; i-- {
		if p := progress[i]; p.GetErrorCode() != "" || p.GetErrorMessage() != "" {
			return p.GetErrorCode(), p.GetErrorMessage()
		}
	}
	return "", ""
}

// distinctHosts is hosts with repeated agents dropped, in order.
func distinctHosts(hosts []*storage.Host) []*storage.Host {
	seen := make(map[string]bool, len(hosts))
	out := make([]*storage.Host, 0, len(hosts))
	for _, h := range hosts {
		if seen[h.AgentID] {
			continue
		}
		seen[h.AgentID] = true
		out = append(out, h)
	}
	return out
}
