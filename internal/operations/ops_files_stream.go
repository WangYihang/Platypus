package operations

import (
	"cmp"
	"context"
	"io"
	"time"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Streaming files (download, archive, scan, upload) is done in the HTTP
// handler. The operations here decide whether the caller may do it on this
// host and whether its agent is connected, and return a HostFiles that opens
// only the streams the action allows.

// modTimeTimeout is how long an agent may take to look at one file.
const modTimeTimeout = 15 * time.Second

// HostFilesRequest names the host a streaming file route acts on.
type HostFilesRequest struct {
	HostTarget
	// Path is the file the request reads, when it names one: a
	// grant bound to one path (a preview URL) covers only that path.
	Path string `json:"-"`
	// GoesOn: a further request of an upload in parts. The client sends
	// it until the host is back, so an offline agent writes no activity
	// row.
	GoesOn bool `json:"-"`
}

func (r *HostFilesRequest) scope() Scope { return Scope{Host: &r.HostTarget, Path: r.Path} }

// HostFiles is an authorized handle on one host's file streams.
type HostFiles struct {
	// Host is the resolved host; its ProjectID is the project the
	// call was authorized on.
	Host    *storage.Host
	allowed map[v2pb.StreamType]bool
	sess    *link.Session
	as      authz.HostUser
	*hostAccess
	// StopsOnClose: closing a file or archive stream makes the agent stop
	// sending at once.
	StopsOnClose bool
	// What CheckWrite goes by; set by fs_upload only.
	canAppend, anySize bool
}

// streamTypes are the agent streams each file action may open.
var streamTypes = map[authz.Action][]v2pb.StreamType{
	authz.FilesRead: {
		v2pb.StreamType_STREAM_TYPE_FILE_READ,
		v2pb.StreamType_STREAM_TYPE_FILE_SCAN,
		v2pb.StreamType_STREAM_TYPE_FILE_ARCHIVE,
	},
	authz.FilesWrite: {
		v2pb.StreamType_STREAM_TYPE_FILE_WRITE,
		v2pb.StreamType_STREAM_TYPE_FILE_UPLOAD,
	},
}

// transferWork is what a file operation shows as while it runs.
var transferWork = map[string]string{
	"fs_download": storage.WorkDownload,
	"fs_archive":  storage.WorkDownload,
	"fs_upload":   storage.WorkUpload,
}

// OpenContext opens an agent stream of type typ on the handle's host; it
// ends with ctx. A type the authorized action does not cover is refused.
func (h *HostFiles) OpenContext(ctx context.Context, typ v2pb.StreamType, meta []byte, tag string) (io.ReadWriteCloser, error) {
	if !h.allowed[typ] {
		return nil, Errorf(apierror.CodeForbidden, "stream %s not covered by this operation", typ)
	}
	if ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}
	return core.Streams(h.sess, h.as).OpenContext(ctx, typ, meta, tag)
}

// ModTime is when the file at path was last changed, in Unix nanoseconds; most
// agents know only the second.
func (h *HostFiles) ModTime(ctx context.Context, path string) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, modTimeTimeout)
	defer cancel()
	resp, err := core.Streams(h.sess, h.as).CallRPC(ctx, &v2pb.RpcRequest{
		Payload: &v2pb.RpcRequest_Stat{Stat: &v2pb.StatRequest{Path: path}},
	}, "fs-read-stat-"+h.Host.AgentID)
	if err != nil {
		return 0, Upstream("agent call", err)
	}
	if msg := cmp.Or(resp.Error, resp.GetStat().GetError()); msg != "" {
		return 0, AgentError(msg)
	}
	return resp.GetStat().GetEntry().GetMtimeUnixNano(), nil
}

// HostGrant is the result of an operation that only authorizes and
// resolves a host, for routes that act on it outside the agent link
// (signing a preview URL).
type HostGrant struct {
	Host *storage.Host
	// As is as whom the caller works on the host.
	As authz.HostUser
}

// transferAudit records the refused and failed openings of a
// streaming route; the transfer's own row records its outcome.
func transferAudit(action string) *AuditSpec {
	return &AuditSpec{Category: storage.CategoryFile, Action: action, FailuresOnly: true}
}

func (s *Service) registerFileStreams() {
	s.FsDownload = define(s, Spec{
		Name: "fs_download", Action: authz.FilesRead, Reach: ReachHost, HostUser: HostUserRuns, Audit: transferAudit("download.file"),
	}, s.hostFiles)
	s.FsArchive = define(s, Spec{
		Name: "fs_archive", Action: authz.FilesRead, Reach: ReachHost, HostUser: HostUserRuns, Audit: transferAudit("download.archive"),
	}, s.hostFiles)
	s.FsScan = define(s, Spec{
		Name: "fs_scan", Action: authz.FilesRead, Reach: ReachHost, HostUser: HostUserRuns, Audit: transferAudit("file.scan"),
	}, s.hostFiles)
	s.FsUpload = define(s, Spec{
		Name: "fs_upload", Action: authz.FilesWrite, Reach: ReachHost, HostUser: HostUserRuns, SideEffect: Destructive,
		Audit: transferAudit("upload.file"),
	}, s.uploadFiles)
	s.FsPreviewToken = define(s, Spec{
		Name: "fs_preview_token", Action: authz.FilesRead, Reach: ReachHost, HostUser: HostUserRuns,
	}, s.hostGrant)
}

// hostFiles returns the handle for the call's host, whose agent must
// be connected.
func (s *Service) hostFiles(_ context.Context, c *Call, req *HostFilesRequest) (*HostFiles, error) {
	agentID, err := needAgent(c)
	if err != nil {
		return nil, err
	}
	if s.links == nil {
		return nil, Errorf(apierror.CodeNotConfigured, "agent links not configured")
	}
	sess, ok := s.links.Get(agentID)
	if !ok {
		if req.GoesOn {
			c.skipAudit()
		}
		return nil, Errorf(apierror.CodeOffline, "agent %s not connected", agentID)
	}
	allowed := map[v2pb.StreamType]bool{}
	for _, t := range streamTypes[c.Spec.Action] {
		allowed[t] = true
	}
	work := transferWork[c.Spec.Name]
	if req.GoesOn {
		work = "" // the upload has a row of its own
	}
	return &HostFiles{
		Host: c.Host, allowed: allowed, sess: sess, as: c.hostAs(), hostAccess: s.newHostAccess(c, work),
		StopsOnClose: plugincompat.Resolve(c.Host.AgentSupport).HasFeature(plugincompat.FeatureFileReadStops),
	}, nil
}

func (s *Service) hostGrant(_ context.Context, c *Call, _ *HostFilesRequest) (*HostGrant, error) {
	return &HostGrant{Host: c.Host, As: c.hostAs()}, nil
}
