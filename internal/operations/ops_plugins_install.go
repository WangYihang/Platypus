package operations

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// InstallPluginRequest installs a plugin build. Resolve fetches it, from
// wherever, only once the call is authorized, so that a caller who may not
// install learns nothing. Its error is returned unchanged.
type InstallPluginRequest struct {
	HostTarget
	// Source names where the build came from, for the activity row
	// (inline, marketplace, system).
	Source  string                                          `json:"source,omitempty"`
	Resolve func(ctx context.Context) (*PluginBuild, error) `json:"-"`
	// ScopeApproval approves the scope change when the plugin is
	// already installed on the host: the install is then an upgrade
	// (#475).
	ScopeApproval
	// Async makes a stored task of it once the host was asked: what the host
	// or the approval refuses is refused at once.
	Async bool `json:"async,omitempty"`
}

func (r *InstallPluginRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// PluginBuild is one plugin version's artefacts and what the operator
// grants it.
type PluginBuild struct {
	PluginID            string
	Version             string
	PublisherPubkey     []byte
	Manifest            []byte
	Wasm                []byte
	Signature           []byte
	GrantedCapabilities []string
	// ListedPubkey is the publisher key file the marketplace index
	// lists for this plugin version, if it lists the version: a build
	// signed with that key is trusted implicitly.
	ListedPubkey []byte
	// Requirements is what the build imports; RequirementsErr is set
	// when they could not be read, and the check is then left to
	// the agent's own load, which reports it in more detail.
	Requirements    plugincompat.Requirements
	RequirementsErr error
	// verified: verifyBuild passed. A bulk task checks its build once,
	// not for every host.
	verified bool
}

// SHA256 names the manifest and wasm of b. A client that showed them sends
// it back, so that what was approved is what is installed.
func (b *PluginBuild) SHA256() string {
	return sha256Hex([]byte(sha256Hex(b.Manifest) + sha256Hex(b.Wasm)))
}

// InspectBuild says what b asks for, once its signature is checked.
func InspectBuild(b *PluginBuild) (*pluginbundle.BundleInfo, error) {
	pk, _, err := parsePublisherKey(b.PublisherPubkey)
	if err != nil {
		return nil, Errorf(apierror.CodeInvalidArgument, "publisher_pubkey: %v", err)
	}
	if err := verifyBuild(b, pk); err != nil {
		return nil, err
	}
	return pluginbundle.InspectBundle(b.Manifest, b.PublisherPubkey)
}

// PluginInstallOutcome is an install's progression; the last entry is
// the terminal phase when the agent reached one.
type PluginInstallOutcome struct {
	PluginID string
	Version  string
	Progress []*v2pb.PluginInstallProgress
	// Status is installed, failed or in_progress.
	Status string
	// Unknown: the stream ended before a terminal phase; how the
	// install finished is not known.
	Unknown bool
	// Task is the stored task of an async call, which has no outcome yet.
	Task *BulkTaskView
}

// PluginIncompatible is the cause of an install error: the
// host's agent cannot run the build. Code is needs_agent_upgrade or
// unsupported_plugin.
type PluginIncompatible struct {
	PluginID string
	Version  string
	Code     string
	Reason   string
	Missing  []string
}

func (e *PluginIncompatible) Error() string { return e.PluginID + "@" + e.Version + ": " + e.Reason }

func (s *Service) installPlugin(ctx context.Context, c *Call, req *InstallPluginRequest) (*PluginInstallOutcome, error) {
	if req.Source != "" {
		c.setMeta("source", req.Source)
	}
	if req.Async {
		// Who has asked may leave.
		ctx = context.WithoutCancel(ctx)
	}
	build, err := resolveBuild(ctx, req.Resolve)
	if err != nil {
		return nil, err
	}
	c.setMeta("plugin_id", build.PluginID)
	c.setMeta("version", build.Version)
	pub, err := s.checkPublisher(ctx, c, build)
	if err != nil {
		return nil, err
	}
	if _, err := needAgent(c); err != nil {
		return nil, err
	}
	// Over an installed plugin an install is an upgrade: the same
	// scope check applies.
	push := &pushPlan{build: build, pub: pub, approval: req.ScopeApproval}
	plan, err := s.planHost(ctx, c.Host, push)
	if err != nil {
		return nil, err
	}
	plan.setMeta(c)
	if err := plan.approve(); err != nil {
		return nil, err
	}
	if err := checkPluginCompat(c.Host, plan.build); err != nil {
		return nil, err
	}
	if req.Async {
		return s.pushAsTask(ctx, c, push, plan, req.Source)
	}
	out, err := s.pushPlanned(ctx, c.Host, pluginActor(c), plan, req.Source)
	if err != nil {
		return nil, err
	}
	c.setMeta("status", out.Status)
	return out, nil
}

// resolveBuild fetches a build and refuses one no agent would take.
func resolveBuild(ctx context.Context, resolve func(context.Context) (*PluginBuild, error)) (*PluginBuild, error) {
	if resolve == nil {
		return nil, Errorf(apierror.CodeInvalidArgument, "no plugin build to install")
	}
	build, err := resolve(ctx)
	if err != nil {
		return nil, err
	}
	if err := CheckBuildSize(build.Manifest, build.Wasm, build.Signature); err != nil {
		return nil, err
	}
	return build, nil
}

// CheckBuildSize refuses a build with a part larger than an agent takes.
func CheckBuildSize(manifest, wasm, sig []byte) error {
	for _, part := range []struct {
		name      string
		size, max int
	}{
		{"manifest", len(manifest), pluginbundle.MaxManifestBytes},
		{"wasm", len(wasm), pluginbundle.MaxWasmBytes},
		{"signature", len(sig), pluginbundle.MaxSignatureBytes},
	} {
		if part.size > part.max {
			return Errorf(apierror.CodeInvalidArgument, "the plugin's %s is %d bytes; an agent takes at most %d (%.3g MiB)", part.name, part.size, part.max, float64(part.max)/(1<<20))
		}
	}
	return nil
}

// pushPlan is a build on its way to hosts: who signed it, how its
// grant is chosen and what the request approves.
type pushPlan struct {
	build *PluginBuild
	pub   vettedPublisher
	// upgrade keeps each host's grant (the families the new manifest
	// still requests) plus requested; otherwise the build's own
	// grant is installed.
	upgrade   bool
	requested []string
	approval  ScopeApproval
}

// hostPlan is a pushPlan worked out for one host from its live plugin
// list.
type hostPlan struct {
	plan *pushPlan
	// build is the plan's build with this host's grant.
	build *PluginBuild
	// was is the installed plugin the build replaces, nil if none.
	was *v2pb.PluginInfo
	// change is the scope change over was, nil if none.
	change *ScopeChange
}

// planHost lists h's plugins and works out the build's grant there and
// its scope change over the installed plugin. An upgrade of a plugin h
// does not have is apierror.CodeNotFound.
func (s *Service) planHost(ctx context.Context, h *storage.Host, p *pushPlan) (*hostPlan, error) {
	m, err := pluginbundle.ParseManifest(p.build.Manifest)
	if err != nil {
		return nil, Errorf(apierror.CodeInvalidArgument, "manifest: %v", err)
	}
	list, err := s.livePlugins(ctx, h)
	if err != nil {
		return nil, err
	}
	hp := &hostPlan{plan: p, was: findPlugin(list, p.build.PluginID)}
	b := *p.build
	hp.build = &b
	if p.upgrade {
		if hp.was == nil {
			return nil, Errorf(apierror.CodeNotFound, "plugin %s is not installed on agent %s", b.PluginID, h.AgentID)
		}
		if b.GrantedCapabilities, err = upgradeGrants(hp.was.GetCapabilities(), p.requested, m); err != nil {
			return nil, err
		}
	}
	if hp.was != nil {
		hp.change = computeScopeChange(hp.was, m, p.pub.KeyID, b.GrantedCapabilities)
	}
	return hp, nil
}

// approve refuses a scope change that widens what the plugin may do
// unless the request approves it, or it is free.
func (hp *hostPlan) approve() error {
	if hp.change == nil || hp.free() || hp.plan.approval.approves(hp.change) {
		return nil
	}
	return needsApproval(hp.change)
}

// free reports whether the build needs no approval: the system publisher
// signed it, and every host has the plugin.
func (hp *hostPlan) free() bool {
	return hp.plan.pub.Status == PublisherSystem && !ChosenPlugin(hp.build.PluginID)
}

// approvalKind says what lets a widening change through: system (no
// approval needed), confirmed, or missing.
func (hp *hostPlan) approvalKind() string {
	switch {
	case hp.free():
		return "system"
	case hp.plan.approval.approves(hp.change):
		return "confirmed"
	}
	return "missing"
}

// setMeta adds the replaced version and the scope change to the audit
// row.
func (hp *hostPlan) setMeta(c *Call) {
	if hp.was == nil {
		return
	}
	c.setMeta("from_version", hp.was.GetVersion())
	c.setMeta("scope_widens", hp.change.Widens)
	c.setMeta("scope_digest", hp.change.Digest)
	if hp.change.Widens {
		c.setMeta("scope_approval", hp.approvalKind())
	}
}

// pushPlanned pushes hp's build to h and records it in the snapshot
// once installed.
func (s *Service) pushPlanned(ctx context.Context, h *storage.Host, actor string, hp *hostPlan, source string) (*PluginInstallOutcome, error) {
	out, err := s.pushPluginBuild(ctx, h.AgentID, actor, hp.build, source)
	if err != nil {
		return nil, err
	}
	if out.Status == BulkInstallInstalled {
		snapshotInstalled(ctx, s.db, h.ID, hp.build, hp.plan.pub.KeyID, hp.was)
		// The new build starts without any.
		s.givePluginSettings(ctx, h)
	}
	return out, nil
}

// pushPluginBuild streams build to agentID's plugin manager and drains
// its progression. The drain is detached from ctx, so a closed browser
// tab does not cut an install short half-way. A build that did not reach
// the agent whole is an error: it was not installed.
func (s *Service) pushPluginBuild(ctx context.Context, agentID, actor string, build *PluginBuild, source string) (*PluginInstallOutcome, error) {
	dctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), PluginInstallTimeout)
	defer cancel()
	stream, err := s.openPluginMgmtTo(dctx, agentID, &v2pb.PluginMgmtRequest{
		Op: &v2pb.PluginMgmtRequest_Install{Install: &v2pb.PluginInstallRequest{
			PluginId:        build.PluginID,
			Version:         build.Version,
			PublisherPubkey: build.PublisherPubkey,
			Source: &v2pb.PluginInstallRequest_Inline{Inline: &v2pb.PluginInlineSource{
				WasmSizeBytes: uint64(len(build.Wasm)),
			}},
			GrantedCapabilities: build.GrantedCapabilities,
			Actor:               actor,
		}},
	}, installTag(source))
	if err != nil {
		return nil, err
	}
	progress, err := InstallOverStream(dctx, stream, build.Manifest, build.Wasm, build.Signature, nil)
	if errors.Is(err, ErrBuildCutShort) {
		log.Warn("plugin install: %s@%s on %s: %v", build.PluginID, build.Version, agentID, err)
		return nil, &Error{Kind: apierror.CodeUpstream, Msg: err.Error(), Err: err}
	}
	out := &PluginInstallOutcome{PluginID: build.PluginID, Version: build.Version, Progress: progress, Status: installStatus(progress)}
	out.Unknown = err != nil
	return out, nil
}

// installTag is the stream correlation prefix of an install source.
func installTag(source string) string {
	switch source {
	case "marketplace":
		return "plugins-install-marketplace"
	case "system":
		return "plugins-install-system"
	}
	return "plugins-install"
}

// checkPluginCompat refuses a build the host's agent cannot run, by
// what the agent advertised (an agent that advertised nothing is
// legacy). A build whose imports could not be read is let through.
func checkPluginCompat(host *storage.Host, b *PluginBuild) error {
	if b.RequirementsErr != nil {
		log.Warn("plugin install: cannot read imports of %s@%s: %v; leaving the check to the agent", b.PluginID, b.Version, b.RequirementsErr)
		return nil
	}
	v := plugincompat.Check(b.Requirements, plugincompat.Resolve(host.AgentSupport))
	if v.OK() {
		return nil
	}
	code := string(apierror.CodeNeedsAgentUpgrade)
	if v.Unsupported {
		code = string(apierror.CodeUnsupportedPlugin)
	}
	log.Info("plugin install: refused %s@%s on %s: %s", b.PluginID, b.Version, host.AgentID, v.Reason())
	inc := &PluginIncompatible{PluginID: b.PluginID, Version: b.Version, Code: code, Reason: v.Reason(), Missing: v.Missing}
	return &Error{Kind: apierror.Code(inc.Code), Msg: inc.Error(), Err: inc}
}

// installStatus classifies a progression by its last phase.
func installStatus(progress []*v2pb.PluginInstallProgress) string {
	if len(progress) == 0 {
		return "in_progress"
	}
	switch progress[len(progress)-1].GetPhase() {
	case v2pb.PluginInstallProgress_PHASE_INSTALLED:
		return "installed"
	case v2pb.PluginInstallProgress_PHASE_FAILED:
		return "failed"
	}
	return "in_progress"
}

const (
	// pluginChunkBytes is how much of a build one frame carries, well
	// below the most a frame may hold (link.FrameMaxBytes).
	pluginChunkBytes = 256 << 10
	// installReasonWait is how long an agent has to say why once a write
	// to it failed.
	installReasonWait = 5 * time.Second
)

// ErrBuildCutShort: the agent did not get all of a build, so it cannot
// have installed it.
var ErrBuildCutShort = errors.New("the agent did not receive the whole plugin build, so it was not installed")

// InstallOverStream sends a build and returns the agent's progress up to its
// last phase, or an error without one: ErrBuildCutShort when the agent
// certainly did not install, else the outcome is unknown. It closes stream.
//
// It reads while it sends, as the agent may report or refuse while the push
// waits for it. seen, unless nil, gets each frame as it comes.
func InstallOverStream(ctx context.Context, stream io.ReadWriteCloser, manifest, wasm, sig []byte, seen func(*v2pb.PluginInstallProgress)) ([]*v2pb.PluginInstallProgress, error) {
	defer func() { _ = stream.Close() }()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	pushed := make(chan error, 1)
	go func() {
		err := PushPluginInstall(stream, manifest, wasm, sig)
		pushed <- err
		if err != nil {
			time.AfterFunc(installReasonWait, cancel)
		}
	}()
	progress, err := DrainPluginInstall(ctx, stream, seen)
	if err == nil {
		return progress, nil // the agent's word, also over a failed write
	}
	select {
	case pushErr := <-pushed:
		if pushErr != nil {
			err = pushErr
		}
	default:
		// Still sending: closing the stream ends that.
		_ = stream.Close()
		if errors.Is(<-pushed, ErrBuildCutShort) {
			err = fmt.Errorf("%w: waiting for the agent: %w", ErrBuildCutShort, err)
		}
	}
	return progress, err
}

// PushPluginInstall writes the three parts of a build in the agent's
// order: manifest, wasm, signature, each in frames of at most
// pluginChunkBytes with last set on its final one. Its error wraps
// ErrBuildCutShort unless it was the very last frame that failed, which
// may have arrived all the same.
func PushPluginInstall(w io.Writer, manifest, wasm, sig []byte) error {
	for _, part := range []struct {
		kind v2pb.PluginInstallChunk_Kind
		data []byte
	}{
		{v2pb.PluginInstallChunk_KIND_MANIFEST, manifest},
		{v2pb.PluginInstallChunk_KIND_WASM, wasm},
		{v2pb.PluginInstallChunk_KIND_SIGNATURE, sig},
	} {
		for rest, last := part.data, false; !last; {
			n := min(len(rest), pluginChunkBytes)
			last = n == len(rest)
			err := link.WriteFrame(w, &v2pb.PluginInstallChunk{Kind: part.kind, Data: rest[:n], Last: last})
			switch {
			case err != nil && last && part.kind == v2pb.PluginInstallChunk_KIND_SIGNATURE:
				return fmt.Errorf("send plugin build: %w", err)
			case err != nil:
				return fmt.Errorf("%w: %w", ErrBuildCutShort, err)
			}
			rest = rest[n:]
		}
	}
	return nil
}

// DrainPluginInstall reads PluginInstallProgress frames until a
// terminal phase or the end of ctx, which ends stream, and returns the
// progression with the error that stopped it early, if any. seen, unless nil,
// gets each frame as it comes.
func DrainPluginInstall(ctx context.Context, stream io.ReadCloser, seen func(*v2pb.PluginInstallProgress)) ([]*v2pb.PluginInstallProgress, error) {
	defer context.AfterFunc(ctx, func() { link.EndStream(stream) })()
	out := make([]*v2pb.PluginInstallProgress, 0, 8)
	for {
		p := &v2pb.PluginInstallProgress{}
		if err := link.ReadFrame(stream, p); err != nil {
			if ctx.Err() != nil {
				err = ctx.Err()
			}
			return out, err
		}
		out = append(out, p)
		if seen != nil {
			seen(p)
		}
		switch p.GetPhase() {
		case v2pb.PluginInstallProgress_PHASE_INSTALLED, v2pb.PluginInstallProgress_PHASE_FAILED:
			return out, nil
		}
	}
}
