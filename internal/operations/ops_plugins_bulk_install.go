package operations

import (
	"context"
	"errors"
	"sync"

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
)

// BulkInstallPluginRequest installs one plugin build on every agent.
// Resolve fetches the build once the call is authorized, as for
// InstallPluginRequest.
type BulkInstallPluginRequest struct {
	BulkRequest
	// Source names where the build came from (inline, marketplace).
	Source  string                                          `json:"source,omitempty"`
	Resolve func(ctx context.Context) (*PluginBuild, error) `json:"-"`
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
	if err := needAgents(c, &req.BulkRequest); err != nil {
		return nil, err
	}
	if req.Resolve == nil {
		return nil, Errorf(KindInvalidArgument, "no plugin build to install")
	}
	if s.links == nil {
		return nil, Errorf(KindUnsupported, "agent links not configured")
	}
	if req.Source != "" {
		c.setMeta("source", req.Source)
	}
	hosts := distinctHosts(c.Hosts)
	c.setMeta("agents", len(hosts))
	build, err := req.Resolve(ctx)
	if err != nil {
		return nil, err
	}
	c.setMeta("plugin_id", build.PluginID)
	c.setMeta("version", build.Version)
	// Vetted once for every agent: a refused key reaches none.
	if err := s.checkPublisher(ctx, c, build); err != nil {
		return nil, err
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
			out.Replies[i] = s.installOnHost(dctx, h, actor, build, req.Source)
		}()
	}
	wg.Wait()

	counts := map[string]int{}
	for _, r := range out.Replies {
		counts[r.Status]++
	}
	for _, k := range []string{BulkInstallInstalled, BulkInstallFailed, BulkInstallUnknown, BulkInstallIncompatible, BulkInstallOffline} {
		c.setMeta(k, counts[k])
	}
	return out, nil
}

// installOnHost installs build on one host and classifies the outcome.
func (s *Service) installOnHost(ctx context.Context, h *storage.Host, actor string, build *PluginBuild, source string) BulkInstallReply {
	r := BulkInstallReply{AgentID: h.AgentID}
	if err := checkPluginCompat(h, build); err != nil {
		var inc *PluginIncompatible
		errors.As(err, &inc)
		r.Status, r.Code, r.Error, r.Missing = BulkInstallIncompatible, inc.Code, inc.Reason, inc.Missing
		return r
	}
	res, err := s.pushPluginBuild(ctx, h.AgentID, actor, build, source)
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
