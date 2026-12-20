package operations

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Deps are what operations work with.
type Deps struct {
	DB *storage.DB
	// Links reaches agents (local or, with --cluster, on another
	// replica). Nil disables the operations that need an agent.
	Links *core.AgentLinkService
	// Limiter is the per-user RPC budget for RateLimited operations.
	// Nil disables rate limiting.
	Limiter Limiter
	// Cancels tears down in-flight file transfers. Nil disables
	// cancel_transfer.
	Cancels TransferCanceler
}

// Service holds every registered operation. Construct it with New;
// adapters call the exported Op fields.
type Service struct {
	db      *storage.DB
	links   *core.AgentLinkService
	authz   *authz.Authorizer
	limiter Limiter
	cancels TransferCanceler
	chain   []Interceptor
	specs   []Spec

	ListProjects  *Op[ListProjectsRequest, ListProjectsResult]
	ListHosts     *Op[ListHostsRequest, ListHostsResult]
	HostsRevision *Op[HostsRevisionRequest, HostsRevisionResult]
	GetHost       *Op[GetHostRequest, HostView]
	ListProcesses *Op[ListProcessesRequest, ListProcessesResult]
	FsList        *Op[FsListRequest, FsListResult]
	FsRead        *Op[FsReadRequest, FsReadResult]
	Exec          *Op[ExecRequest, ExecResult]

	FsStat   *Op[FsStatRequest, FsStatResult]
	FsRemove *Op[FsRemoveRequest, Done]
	FsRename *Op[FsRenameRequest, Done]
	FsMkdir  *Op[FsMkdirRequest, Done]
	FsChmod  *Op[FsChmodRequest, Done]

	FsDownload     *Op[HostFilesRequest, HostFiles]
	FsArchive      *Op[HostFilesRequest, HostFiles]
	FsScan         *Op[HostFilesRequest, HostFiles]
	FsUpload       *Op[HostFilesRequest, HostFiles]
	FsPreviewToken *Op[HostFilesRequest, HostGrant]

	ListTransfers    *Op[ListTransfersRequest, ListTransfersResult]
	ListAllTransfers *Op[ListAllTransfersRequest, ListTransfersResult]
	CancelTransfer   *Op[CancelTransferRequest, Done]
}

// New registers every operation.
func New(d Deps) *Service {
	s := &Service{db: d.DB, links: d.Links, authz: authz.New(d.DB), limiter: d.Limiter, cancels: d.Cancels}
	s.chain = s.defaultChain()
	s.registerProjects()
	s.registerHosts()
	s.registerFiles()
	s.registerFileRPCs()
	s.registerFileStreams()
	s.registerTransfers()
	s.registerExec()
	return s
}

// Specs lists every registered operation's declaration.
func (s *Service) Specs() []Spec { return append([]Spec(nil), s.specs...) }

// callAgent runs one RPC on agentID and classifies failures:
// offline → KindOffline, transport error → KindUpstream (Err set),
// agent-reported error → KindUpstream, or KindUnsupported when
// classifyUnsupported and the text says so.
func (s *Service) callAgent(ctx context.Context, agentID string, req *v2pb.RpcRequest, classifyUnsupported bool) (*v2pb.RpcResponse, error) {
	if s.links == nil {
		return nil, Errorf(KindUnsupported, "agent links not configured")
	}
	resp, err := core.CallAgentRPC(ctx, s.links, agentID, req)
	if err != nil {
		var nc *core.ErrAgentNotConnected
		if errors.As(err, &nc) {
			return nil, &Error{Kind: KindOffline, Msg: fmt.Sprintf("agent %s not connected", agentID), Err: err}
		}
		return nil, &Error{Kind: KindUpstream, Msg: "agent call: " + err.Error(), Err: err}
	}
	if resp.Error != "" {
		if classifyUnsupported && (strings.Contains(resp.Error, "not supported") || strings.Contains(resp.Error, "unsupported")) {
			return nil, Errorf(KindUnsupported, "%s", resp.Error)
		}
		return nil, Errorf(KindUpstream, "%s", resp.Error)
	}
	return resp, nil
}

// needAgent returns the resolved host's agent id.
func needAgent(c *Call) (string, error) {
	if c.Host == nil || c.Host.AgentID == "" {
		return "", Errorf(KindNotFound, "host has no registered agent")
	}
	return c.Host.AgentID, nil
}

// pageBounds are the default and maximum page sizes of a list for a
// bounded origin.
type pageBounds struct{ def, max int }

// page slices items by an offset cursor. Unbounded origins asking for
// no limit get everything.
func page[T any](items []T, cursor string, limit int, b pageBounds, bounded bool) ([]T, string, error) {
	start := 0
	if cursor != "" {
		n, err := strconv.Atoi(cursor)
		if err != nil || n < 0 {
			return nil, "", Errorf(KindInvalidArgument, "invalid cursor %q", cursor)
		}
		start = n
	}
	if limit <= 0 {
		if !bounded {
			limit = len(items)
		} else {
			limit = b.def
		}
	}
	if bounded && limit > b.max {
		limit = b.max
	}
	if start >= len(items) {
		return items[:0], "", nil
	}
	end := start + limit
	if end >= len(items) {
		return items[start:], "", nil
	}
	return items[start:end], strconv.Itoa(end), nil
}

// clipUTF8 cuts b to at most n bytes without splitting a rune.
func clipUTF8(b []byte, n int) []byte {
	if len(b) <= n {
		return b
	}
	return trimPartialRune(b[:n])
}

// trimPartialRune drops an incomplete UTF-8 sequence at the end of b,
// as left by cutting text at a byte boundary. b is returned unchanged
// when it is valid or invalid elsewhere.
func trimPartialRune(b []byte) []byte {
	if utf8.Valid(b) {
		return b
	}
	for cut := 1; cut < utf8.UTFMax && cut <= len(b); cut++ {
		if utf8.Valid(b[:len(b)-cut]) && !utf8.FullRune(b[len(b)-cut:]) {
			return b[:len(b)-cut]
		}
	}
	return b
}

func strconvQuote(s string) string { return strconv.Quote(s) }
