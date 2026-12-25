package operations

import (
	"context"
	"errors"
	"io"
	"strconv"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/settings"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Files that go directly between a host and the computer of a user (#646,
// docs/design/direct-connection.md).

// DirectPolicy is what a project says about that.
type DirectPolicy struct {
	// ServerEnabled is the switch of the server.
	ServerEnabled bool `json:"server_enabled"`
	Enabled       bool `json:"enabled"`
}

// SetDirectPolicyRequest sets the project's switch.
type SetDirectPolicyRequest struct {
	Project string
	Enabled *bool
}

func (r *SetDirectPolicyRequest) scope() Scope { return Scope{Project: r.Project} }

func (s *Service) registerDirect() {
	s.GetDirectPolicy = define(s, Spec{Name: "get_direct_policy", Action: authz.ProjectsRead, Reach: ReachNoHosts}, s.getDirectPolicy)
	s.SetDirectPolicy = define(s, Spec{
		Name: "set_direct_policy", Action: authz.ProjectsSettings, Reach: ReachRefused, SideEffect: Destructive,
		Audit: projectAudit("project.direct.set"),
	}, s.setDirectPolicy)
}

func (s *Service) getDirectPolicy(ctx context.Context, c *Call, _ *ProjectRequest) (*DirectPolicy, error) {
	p, err := NewDirectFiles(s.db, s.settings).policy(ctx, c.Resource.ProjectID)
	if err != nil {
		return nil, lookupError(err, "project", "read the settings for direct connections")
	}
	return p, nil
}

func (s *Service) setDirectPolicy(ctx context.Context, c *Call, req *SetDirectPolicyRequest) (*DirectPolicy, error) {
	if req.Enabled == nil {
		return nil, Errorf(apierror.CodeInvalidArgument, "send enabled")
	}
	pid := c.Resource.ProjectID
	c.setTarget("project", pid, pid)
	c.setMeta("enabled", *req.Enabled)
	if err := projectUpdated(s.db.Projects().SetDirectEnabled(ctx, pid, *req.Enabled)); err != nil {
		return nil, err
	}
	return s.getDirectPolicy(ctx, c, nil)
}

// DirectFiles says which files may go directly, and orders it from agents.
type DirectFiles struct {
	db       *storage.DB
	settings *settings.Registry
}

// NewDirectFiles goes by the switches in db and reg.
func NewDirectFiles(db *storage.DB, reg *settings.Registry) *DirectFiles {
	return &DirectFiles{db, reg}
}

func (d *DirectFiles) policy(ctx context.Context, projectID string) (p *DirectPolicy, err error) {
	p = &DirectPolicy{}
	if p.Enabled, err = d.db.Projects().DirectEnabled(ctx, projectID); err == nil && d.settings != nil {
		p.ServerEnabled, err = d.settings.Direct(ctx)
	}
	return p, err
}

// Allowed is nil while files of the host may go directly.
func (d *DirectFiles) Allowed(ctx context.Context, host *storage.Host) error {
	if d == nil {
		return Errorf(apierror.CodeNotConfigured, "direct connections are not configured")
	}
	p, err := d.policy(ctx, host.ProjectID)
	switch {
	case err != nil:
		return lookupError(err, "project", "read the settings for direct connections")
	case !p.ServerEnabled || !p.Enabled:
		return Errorf(apierror.CodeConflict, "direct connections are switched off for the server or the project")
	case !plugincompat.Resolve(host.AgentSupport).HasFeature(plugincompat.FeatureDirect):
		return Errorf(apierror.CodeUnsupported, "the agent of this host makes no direct connections: it is too old, or it was started with --no-direct")
	}
	return nil
}

// STUNServers are for both sides, see DirectRequest.stun_servers.
func (d *DirectFiles) STUNServers(ctx context.Context) ([]string, error) {
	var out []string
	if here := core.AnswersSTUN(); here.On {
		out = append(out, ":")
		if here.Port != 0 {
			out[0] += strconv.Itoa(here.Port)
		}
	}
	p, err := d.settings.PublicAddress(ctx)
	return append(out, p.STUNServers...), err
}

// OpenDirect orders the agent to let one computer connect. The agent does what
// req allows as the user of the host that the handle is for, and only what the
// authorized action covers. It ends with the stream.
func (h *HostFiles) OpenDirect(ctx context.Context, req *v2pb.DirectRequest, tag string) (io.ReadWriteCloser, error) {
	typ := v2pb.StreamType_STREAM_TYPE_FILE_READ
	if req.GetRead() == nil {
		typ = v2pb.StreamType_STREAM_TYPE_FILE_UPLOAD
	}
	if !h.allowed[typ] {
		return nil, Errorf(apierror.CodeForbidden, "stream %s not covered by this operation", typ)
	}
	if !h.as.Decided() {
		return nil, errors.New("as which user of the host was not decided")
	}
	req.User, req.SignedIn = h.as.Name(), h.as.SignedIn()
	meta, err := proto.Marshal(req)
	if err != nil {
		return nil, err
	}
	return core.Streams(h.sess, authz.AsAgent()).OpenContext(ctx, v2pb.StreamType_STREAM_TYPE_DIRECT, meta, tag)
}
