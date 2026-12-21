package operations

import (
	"context"
	"io"

	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// InstallPluginRequest installs a plugin build on a host. Where the
// build comes from (inline upload, the marketplace, the server's
// system bundle) is the adapter's business: Resolve fetches it once
// the call is authorized, so a caller who may not install learns
// nothing and costs no fetch. An error from Resolve is returned
// unchanged, for the adapter to render as it always has.
type InstallPluginRequest struct {
	HostTarget
	// Source names where the build came from, for the activity row
	// (inline, marketplace, system).
	Source  string                                          `json:"source,omitempty"`
	Resolve func(ctx context.Context) (*PluginBuild, error) `json:"-"`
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
	// signed with that key is trusted implicitly (#475).
	ListedPubkey []byte
	// Requirements is what the build imports; RequirementsErr is set
	// when they could not be read, and the check is then left to
	// the agent's own load, which reports it in more detail.
	Requirements    plugincompat.Requirements
	RequirementsErr error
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
}

// PluginIncompatible is the cause of a KindConflict install error: the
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
	if req.Resolve == nil {
		return nil, Errorf(KindInvalidArgument, "no plugin build to install")
	}
	if req.Source != "" {
		c.setMeta("source", req.Source)
	}
	build, err := req.Resolve(ctx)
	if err != nil {
		return nil, err
	}
	c.setMeta("plugin_id", build.PluginID)
	c.setMeta("version", build.Version)
	if err := s.checkPublisher(ctx, c, build); err != nil {
		return nil, err
	}
	if err := checkPluginCompat(c.Host, build); err != nil {
		return nil, err
	}
	agentID, err := needAgent(c)
	if err != nil {
		return nil, err
	}
	out, err := s.pushPluginBuild(ctx, agentID, pluginActor(c), build, req.Source)
	if err != nil {
		return nil, err
	}
	c.setMeta("status", out.Status)
	return out, nil
}

// pushPluginBuild streams build to agentID's plugin manager and drains
// its progression. The drain is detached from ctx, so a closed browser
// tab does not cut an install short half-way.
func (s *Service) pushPluginBuild(ctx context.Context, agentID, actor string, build *PluginBuild, source string) (*PluginInstallOutcome, error) {
	stream, err := s.openPluginMgmtTo(agentID, &v2pb.PluginMgmtRequest{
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
	defer func() { _ = stream.Close() }()
	// Push concurrently with the drain so neither side deadlocks on a
	// synchronous transport.
	go PushPluginInstall(stream, build.Manifest, build.Wasm, build.Signature)
	dctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), PluginInstallTimeout)
	defer cancel()
	progress, drainErr := DrainPluginInstall(dctx, stream)
	out := &PluginInstallOutcome{PluginID: build.PluginID, Version: build.Version, Progress: progress, Status: installStatus(progress)}
	out.Unknown = drainErr != nil && out.Status == "in_progress"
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
	code := "needs_agent_upgrade"
	if v.Unsupported {
		code = "unsupported_plugin"
	}
	log.Info("plugin install: refused %s@%s on %s: %s", b.PluginID, b.Version, host.AgentID, v.Reason())
	inc := &PluginIncompatible{PluginID: b.PluginID, Version: b.Version, Code: code, Reason: v.Reason(), Missing: v.Missing}
	return &Error{Kind: KindConflict, Msg: inc.Error(), Err: inc}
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

// PushPluginInstall writes the three install segments in the agent's
// order: manifest, wasm, signature. Write errors are dropped: an agent
// gone mid-install shows in the progress drain.
func PushPluginInstall(w io.Writer, manifest, wasm, sig []byte) {
	for _, seg := range []struct {
		kind v2pb.PluginInstallChunk_Kind
		data []byte
	}{
		{v2pb.PluginInstallChunk_KIND_MANIFEST, manifest},
		{v2pb.PluginInstallChunk_KIND_WASM, wasm},
		{v2pb.PluginInstallChunk_KIND_SIGNATURE, sig},
	} {
		_ = link.WriteFrame(w, &v2pb.PluginInstallChunk{Kind: seg.kind, Data: seg.data, Last: true})
	}
}

// DrainPluginInstall reads PluginInstallProgress frames until a
// terminal phase or the end of ctx, and returns the progression with
// the error that stopped it early, if any.
func DrainPluginInstall(ctx context.Context, stream io.Reader) ([]*v2pb.PluginInstallProgress, error) {
	// Frames travel by pointer: a protobuf message must not be copied.
	type frame struct {
		p   *v2pb.PluginInstallProgress
		err error
	}
	out := make([]*v2pb.PluginInstallProgress, 0, 8)
	for {
		ch := make(chan frame, 1)
		go func() {
			p := &v2pb.PluginInstallProgress{}
			err := link.ReadFrame(stream, p)
			ch <- frame{p, err}
		}()
		select {
		case f := <-ch:
			if f.err != nil {
				return out, f.err
			}
			out = append(out, f.p)
			switch f.p.GetPhase() {
			case v2pb.PluginInstallProgress_PHASE_INSTALLED, v2pb.PluginInstallProgress_PHASE_FAILED:
				return out, nil
			}
		case <-ctx.Done():
			return out, ctx.Err()
		}
	}
}
