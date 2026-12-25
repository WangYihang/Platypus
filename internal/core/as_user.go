package core

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/hostuser"
	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Every stream to an agent is opened here, and whoever opens one says as whom:
// the agent itself, or a user of its host (docs/design/run-as-user.md).
// TestAgentsAreCalledThroughCore finds code that goes around it.

// AgentStreams opens streams to an agent as one user.
type AgentStreams struct {
	sess *link.Session
	as   authz.HostUser
}

// Streams opens streams on sess as the user as.
func Streams(sess *link.Session, as authz.HostUser) *AgentStreams { return &AgentStreams{sess, as} }

// OpenContext is link.Session.OpenContext. As a user of the host it opens only
// what the agent does as one, and the first read may give a *HostUserError.
func (a *AgentStreams) OpenContext(ctx context.Context, typ v2pb.StreamType, metadata []byte, correlationID string) (io.ReadWriteCloser, error) {
	typ, metadata, err := asUser(a.as, typ, metadata)
	if err != nil {
		return nil, &link.NotSentError{Err: err}
	}
	stream, err := a.sess.OpenContext(ctx, typ, metadata, correlationID)
	if err != nil || a.as.Name() == "" {
		return stream, err
	}
	return &userStream{ReadWriteCloser: stream}, nil
}

// CallRPC is link.CallRPC. An agent that cannot do it as the user of the host
// did not do it at all, and the error is a *HostUserError.
func (a *AgentStreams) CallRPC(ctx context.Context, req *v2pb.RpcRequest, correlationID string) (*v2pb.RpcResponse, error) {
	if a.as.Name() != "" && !rpcAsUser(req) {
		return nil, &link.NotSentError{Err: fmt.Errorf("core: %T is not done as a user of the host", req.GetPayload())}
	}
	typ, metadata, err := asUser(a.as, v2pb.StreamType_STREAM_TYPE_RPC, nil)
	if err != nil {
		return nil, &link.NotSentError{Err: err}
	}
	if typ == v2pb.StreamType_STREAM_TYPE_RPC {
		return link.CallRPC(ctx, a.sess, req, correlationID)
	}
	resp, err := link.CallRPCOn(ctx, a.sess, typ, metadata, req, correlationID)
	if err != nil {
		return nil, err
	}
	if refused := hostUserError(resp); refused != nil {
		return nil, refused
	}
	return resp, nil
}

// streamsAsUser and rpcAsUser are what an agent does as a user of its host:
// programs and files. It refuses all else by itself too.
var streamsAsUser = []v2pb.StreamType{
	v2pb.StreamType_STREAM_TYPE_RPC, v2pb.StreamType_STREAM_TYPE_PROCESS_OPEN,
	v2pb.StreamType_STREAM_TYPE_FILE_READ, v2pb.StreamType_STREAM_TYPE_FILE_SCAN, v2pb.StreamType_STREAM_TYPE_FILE_ARCHIVE,
	v2pb.StreamType_STREAM_TYPE_FILE_WRITE, v2pb.StreamType_STREAM_TYPE_FILE_UPLOAD,
}

func rpcAsUser(req *v2pb.RpcRequest) bool {
	switch req.GetPayload().(type) {
	case *v2pb.RpcRequest_Exec, *v2pb.RpcRequest_ListDir, *v2pb.RpcRequest_Stat, *v2pb.RpcRequest_Delete,
		*v2pb.RpcRequest_Rename, *v2pb.RpcRequest_Mkdir, *v2pb.RpcRequest_Chmod:
		return true
	}
	return false
}

// asUser wraps a stream for a user of the host. An agent that does not know the
// wrapping refuses it.
func asUser(as authz.HostUser, typ v2pb.StreamType, metadata []byte) (v2pb.StreamType, []byte, error) {
	switch {
	case !as.Decided():
		return 0, nil, errors.New("core: nobody said as whom to call the agent")
	case as.Name() == "":
		return typ, metadata, nil
	case !slices.Contains(streamsAsUser, typ):
		return 0, nil, fmt.Errorf("core: %s is not done as a user of the host", typ)
	}
	wrapped, err := proto.Marshal(&v2pb.AsUserRequest{User: as.Name(), Type: typ, Metadata: metadata})
	return v2pb.StreamType_STREAM_TYPE_AS_USER, wrapped, err
}

// HostUserError is the answer of an agent that could not become the user of the
// host. It did nothing.
type HostUserError struct {
	// Code is one of package hostuser.
	Code    string
	Message string
}

func (e *HostUserError) Error() string {
	if e.Code == hostuser.CodeUnsupported {
		return "the agent of this host is too old to work as a chosen user: upgrade the agent"
	}
	return e.Message
}

// maxReject is more than a StreamReject has.
const maxReject = 64 << 10

// userStream is a stream of a user of the host. Its first read fails with a
// *HostUserError if the agent refused to work as that user.
type userStream struct {
	io.ReadWriteCloser
	begun bool
	ahead []byte // read but not given to the caller yet
	err   error  // what comes after ahead, once
}

func (s *userStream) Read(p []byte) (int, error) {
	if !s.begun {
		s.begun = true
		s.readFirst()
	}
	if len(s.ahead) > 0 {
		n := copy(p, s.ahead)
		s.ahead = s.ahead[n:]
		return n, nil
	}
	if err := s.err; err != nil {
		if _, refused := errors.AsType[*HostUserError](err); !refused {
			s.err = nil // such as a deadline, which may move
		}
		return 0, err
	}
	return s.ReadWriteCloser.Read(p)
}

// readFirst looks at the first frame, unless it is too big for a refusal.
func (s *userStream) readFirst() {
	var size [4]byte
	n, err := io.ReadFull(s.ReadWriteCloser, size[:])
	s.ahead, s.err = size[:n], err
	length := binary.BigEndian.Uint32(size[:])
	if err != nil || length > maxReject {
		return
	}
	frame := make([]byte, length)
	n, err = io.ReadFull(s.ReadWriteCloser, frame)
	if refused := refusalIn(frame[:n]); err == nil && refused != nil {
		s.ahead, s.err = nil, refused
		return
	}
	s.ahead, s.err = append(s.ahead, frame[:n]...), err
}

// The deadlines are for link.EndStream and for whoever ends a read or a write.

// SetDeadline passes the deadline on.
func (s *userStream) SetDeadline(t time.Time) error {
	if d, ok := s.ReadWriteCloser.(interface{ SetDeadline(time.Time) error }); ok {
		return d.SetDeadline(t)
	}
	return errors.ErrUnsupported
}

// SetReadDeadline passes the deadline on.
func (s *userStream) SetReadDeadline(t time.Time) error {
	if d, ok := s.ReadWriteCloser.(interface{ SetReadDeadline(time.Time) error }); ok {
		return d.SetReadDeadline(t)
	}
	return errors.ErrUnsupported
}

// SetWriteDeadline passes the deadline on.
func (s *userStream) SetWriteDeadline(t time.Time) error {
	if d, ok := s.ReadWriteCloser.(interface{ SetWriteDeadline(time.Time) error }); ok {
		return d.SetWriteDeadline(t)
	}
	return errors.ErrUnsupported
}

// hostUserError finds a StreamReject that was read as answer. The fields that
// answer does not have are still in it.
func hostUserError(answer proto.Message) *HostUserError {
	raw, err := proto.Marshal(answer)
	if err != nil {
		return nil
	}
	return refusalIn(raw)
}

// refusalIn is the refusal in a frame, or nil.
func refusalIn(frame []byte) *HostUserError {
	var rej v2pb.StreamReject
	if proto.Unmarshal(frame, &rej) != nil || !hostuser.IsCode(rej.GetCode()) {
		return nil
	}
	return &HostUserError{Code: rej.GetCode(), Message: rej.GetMessage()}
}
