package operations

import (
	"context"
	"strconv"
	"strings"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// The one-shot file RPCs: stat, remove, rename, mkdir and chmod. Each
// sends one RpcRequest to the host's agent. What the agent may touch
// (path limits, its own user's rights) is still enforced on the agent.

// FsStatRequest stats one path on a host.
type FsStatRequest struct {
	HostTarget
	Path string `json:"path" jsonschema:"Absolute path on the host."`
}

func (r *FsStatRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// FsStatResult is the entry the agent reported.
type FsStatResult struct {
	Entry FileEntry `json:"entry"`
	// Raw is the agent's entry as the HTTP API renders it.
	Raw *v2pb.FileEntry `json:"-"`
	// LinkTo is the file that an upload would write, when the path itself
	// is a link to one.
	LinkTo string `json:"-"`
}

// FsRemoveRequest deletes a path on a host.
type FsRemoveRequest struct {
	HostTarget
	Path      string `json:"path" jsonschema:"Absolute path on the host."`
	Recursive bool   `json:"recursive,omitempty" jsonschema:"Delete a directory and everything in it."`
}

func (r *FsRemoveRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// FsRenameRequest renames (moves) a path on a host.
type FsRenameRequest struct {
	HostTarget
	From string `json:"from" jsonschema:"Absolute path to move."`
	To   string `json:"to" jsonschema:"Absolute destination path."`
}

func (r *FsRenameRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// FsMkdirRequest creates a directory on a host.
type FsMkdirRequest struct {
	HostTarget
	Path   string `json:"path" jsonschema:"Absolute directory path on the host."`
	Mode   uint32 `json:"mode,omitempty" jsonschema:"Permission bits, e.g. 493 for 0755."`
	Mkdirs bool   `json:"mkdirs,omitempty" jsonschema:"Create missing parent directories too."`
}

func (r *FsMkdirRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// FsChmodRequest changes the permission bits of a path on a host.
type FsChmodRequest struct {
	HostTarget
	Path string `json:"path" jsonschema:"Absolute path on the host."`
	// Mode is the decimal permission bits, as text: the HTTP API
	// passes its query value through and the operation validates it.
	Mode string `json:"mode" jsonschema:"Permission bits in decimal, e.g. 420 for 0644. At most 511 (0777): setuid, setgid and sticky cannot be set."`
}

func (r *FsChmodRequest) scope() Scope { return Scope{Host: &r.HostTarget} }

// Done is the result of an operation that returns nothing.
type Done struct{}

func fileAudit(action string) *AuditSpec {
	return &AuditSpec{Category: storage.CategoryFile, Action: action}
}

func (s *Service) registerFileRPCs() {
	s.FsStat = define(s, Spec{
		Name: "fs_stat", Action: authz.FilesRead, Reach: ReachHost, HostUser: HostUserRuns, Audit: fileAudit("file.stat"),
	}, s.fsStat)
	s.FsRemove = define(s, Spec{
		Name: "fs_remove", Action: authz.FilesDelete, Reach: ReachHost, HostUser: HostUserRuns, SideEffect: Destructive,
		RateLimited: true, Audit: fileAudit("file.delete"),
	}, s.fsRemove)
	s.FsRename = define(s, Spec{
		Name: "fs_rename", Action: authz.FilesWrite, Reach: ReachHost, HostUser: HostUserRuns, SideEffect: Destructive,
		RateLimited: true, Audit: fileAudit("file.rename"),
	}, s.fsRename)
	s.FsMkdir = define(s, Spec{
		Name: "fs_mkdir", Action: authz.FilesWrite, Reach: ReachHost, HostUser: HostUserRuns, SideEffect: Additive,
		RateLimited: true, Audit: fileAudit("file.mkdir"),
	}, s.fsMkdir)
	s.FsChmod = define(s, Spec{
		Name: "fs_chmod", Action: authz.FilesWrite, Reach: ReachHost, HostUser: HostUserRuns, SideEffect: Destructive,
		RateLimited: true, Audit: fileAudit("file.chmod"),
	}, s.fsChmod)
}

// fileRPC sends req to the call's host and returns the reply.
func (s *Service) fileRPC(ctx context.Context, c *Call, req *v2pb.RpcRequest) (*v2pb.RpcResponse, error) {
	agentID, err := needAgent(c)
	if err != nil {
		return nil, err
	}
	return s.callAgent(ctx, c, agentID, req, true)
}

// agentFailed turns the error text of a file RPC reply into an error.
func agentFailed(msg string) error {
	if msg == "" {
		return nil
	}
	return AgentError(msg)
}

// noSuchFile tells from an agent's text, all it sends, that a path does not
// exist: what Go says on unix, and on Windows of a file or its folder.
func noSuchFile(msg string) bool {
	return strings.HasSuffix(msg, "no such file or directory") ||
		strings.HasSuffix(msg, "The system cannot find the file specified.") ||
		strings.HasSuffix(msg, "The system cannot find the path specified.")
}

func (s *Service) fsStat(ctx context.Context, c *Call, req *FsStatRequest) (*FsStatResult, error) {
	c.setMeta("path", req.Path)
	resp, err := s.fileRPC(ctx, c, &v2pb.RpcRequest{
		Payload: &v2pb.RpcRequest_Stat{Stat: &v2pb.StatRequest{Path: req.Path}},
	})
	if err != nil {
		return nil, err
	}
	st := resp.GetStat()
	if err := agentFailed(st.GetError()); err != nil {
		if noSuchFile(st.GetError()) {
			err = Errorf(apierror.CodeNotFound, "%s", st.GetError())
		}
		return nil, err
	}
	return &FsStatResult{Entry: fileEntry(st.GetEntry()), Raw: st.GetEntry(), LinkTo: st.GetLinkTo()}, nil
}

func (s *Service) fsRemove(ctx context.Context, c *Call, req *FsRemoveRequest) (*Done, error) {
	c.setMeta("path", req.Path)
	c.setMeta("recursive", req.Recursive)
	resp, err := s.fileRPC(ctx, c, &v2pb.RpcRequest{
		Payload: &v2pb.RpcRequest_Delete{Delete: &v2pb.DeleteRequest{Path: req.Path, Recursive: req.Recursive}},
	})
	if err != nil {
		return nil, err
	}
	return &Done{}, agentFailed(resp.GetDelete().GetError())
}

func (s *Service) fsRename(ctx context.Context, c *Call, req *FsRenameRequest) (*Done, error) {
	c.setMeta("from", req.From)
	c.setMeta("to", req.To)
	resp, err := s.fileRPC(ctx, c, &v2pb.RpcRequest{
		Payload: &v2pb.RpcRequest_Rename{Rename: &v2pb.RenameRequest{From: req.From, To: req.To}},
	})
	if err != nil {
		return nil, err
	}
	return &Done{}, agentFailed(resp.GetRename().GetError())
}

func (s *Service) fsMkdir(ctx context.Context, c *Call, req *FsMkdirRequest) (*Done, error) {
	c.setMeta("path", req.Path)
	c.setMeta("mode", req.Mode)
	c.setMeta("mkdirs", req.Mkdirs)
	resp, err := s.fileRPC(ctx, c, &v2pb.RpcRequest{
		Payload: &v2pb.RpcRequest_Mkdir{Mkdir: &v2pb.MkdirRequest{Path: req.Path, Mode: req.Mode, Mkdirs: req.Mkdirs}},
	})
	if err != nil {
		return nil, err
	}
	return &Done{}, agentFailed(resp.GetMkdir().GetError())
}

func (s *Service) fsChmod(ctx context.Context, c *Call, req *FsChmodRequest) (*Done, error) {
	mode, err := strconv.ParseUint(req.Mode, 10, 32)
	if err != nil {
		return nil, Errorf(apierror.CodeInvalidArgument, "mode must be numeric")
	}
	if mode > 0o777 {
		// The agent would drop the other bits and report success.
		return nil, Errorf(apierror.CodeInvalidArgument, "mode %o (octal) has bits beyond 777; setuid, setgid and sticky cannot be set", mode)
	}
	c.setMeta("path", req.Path)
	c.setMeta("mode", uint32(mode))
	resp, err := s.fileRPC(ctx, c, &v2pb.RpcRequest{
		Payload: &v2pb.RpcRequest_Chmod{Chmod: &v2pb.ChmodRequest{Path: req.Path, Mode: uint32(mode)}},
	})
	if err != nil {
		return nil, err
	}
	return &Done{}, agentFailed(resp.GetChmod().GetError())
}
