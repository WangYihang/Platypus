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

// LinkSessionID is link.Session.LinkSessionID.
func (a *AgentStreams) LinkSessionID() string { return a.sess.LinkSessionID() }

// Closed is link.Session.Closed.
func (a *AgentStreams) Closed() bool { return a.sess.Closed() }

// OpenContext is link.Session.OpenContext. As a user of the host it opens only
// what the agent does as one. The first read may give a *HostUserError or a
// *PluginMissingError; for a plugin that is being installed it waits a little.
func (a *AgentStreams) OpenContext(ctx context.Context, typ v2pb.StreamType, metadata []byte, correlationID string) (io.ReadWriteCloser, error) {
	ofPlugin := slices.Contains(streamsOfPlugins, typ)
	typ, metadata, err := asUser(a.as, typ, metadata)
	if err != nil {
		return nil, &link.NotSentError{Err: err}
	}
	for until := time.Now().Add(pluginWait); ; {
		coming := a.sess.Preparing()
		stream, err := a.sess.OpenContext(ctx, typ, metadata, correlationID)
		if err != nil || a.as.Name() == "" && !ofPlugin {
			return stream, err
		}
		s := &answerStream{ReadWriteCloser: stream}
		// Asked twice: it may end meanwhile, and another replica's is known now.
		if !ofPlugin || !coming && !a.sess.Preparing() {
			return s, nil
		}
		s.begin()
		missing, ok := errors.AsType[*PluginMissingError](s.err)
		if !ok {
			return s, nil
		}
		_ = stream.Close()
		if !pluginPause(ctx, until) {
			missing.Coming = true
			return s, nil
		}
	}
}

// CallRPC is link.CallRPC. An agent that cannot do it as the user of the host
// did not do it at all, and the error is a *HostUserError. For a plugin that is
// being installed it waits a little; if that was not enough, the error is a
// *PluginMissingError.
func (a *AgentStreams) CallRPC(ctx context.Context, req *v2pb.RpcRequest, correlationID string) (*v2pb.RpcResponse, error) {
	if err := checkRPC(req); err != nil {
		return nil, &link.NotSentError{Err: err}
	}
	for until := time.Now().Add(pluginWait); ; {
		coming := a.sess.Preparing()
		resp, err := a.callOnce(ctx, req, correlationID)
		if err != nil || !rpcAsUser(req) || !lacksPlugin(resp) || !coming && !a.sess.Preparing() {
			return resp, err
		}
		if !pluginPause(ctx, until) {
			return nil, &PluginMissingError{Coming: true}
		}
	}
}

func (a *AgentStreams) callOnce(ctx context.Context, req *v2pb.RpcRequest, correlationID string) (*v2pb.RpcResponse, error) {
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
	if refused := refusalAsAnswer(resp); refused != nil {
		return nil, refused
	}
	return resp, nil
}

// streamsAsUser and rpcAsUser are what an agent does as a user of its host:
// programs and files. It refuses all else by itself too.
var streamsAsUser = []v2pb.StreamType{
	v2pb.StreamType_STREAM_TYPE_RPC, v2pb.StreamType_STREAM_TYPE_PROCESS_OPEN,
	v2pb.StreamType_STREAM_TYPE_FILE_READ, v2pb.StreamType_STREAM_TYPE_FILE_SCAN, v2pb.StreamType_STREAM_TYPE_FILE_ARCHIVE,
	v2pb.StreamType_STREAM_TYPE_FILE_WRITE, v2pb.StreamType_STREAM_TYPE_FILE_UPLOAD, v2pb.StreamType_STREAM_TYPE_SSH,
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
	wrapped, err := proto.Marshal(&v2pb.AsUserRequest{User: as.Name(), Type: typ, Metadata: metadata, SignedIn: as.SignedIn()})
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

// answerStream is a stream that begins with an answer. Its first read fails with
// a *HostUserError or a *PluginMissingError if the agent refused.
type answerStream struct {
	io.ReadWriteCloser
	begun bool
	ahead []byte // read but not given to the caller yet
	err   error  // what comes after ahead, once
	// refused: err is the answer, and stays.
	refused bool
}

func (s *answerStream) begin() {
	if !s.begun {
		s.begun = true
		s.readFirst()
	}
}

func (s *answerStream) Read(p []byte) (int, error) {
	s.begin()
	if len(s.ahead) > 0 {
		n := copy(p, s.ahead)
		s.ahead = s.ahead[n:]
		return n, nil
	}
	if err := s.err; err != nil {
		if !s.refused {
			s.err = nil // such as a deadline, which may move
		}
		return 0, err
	}
	return s.ReadWriteCloser.Read(p)
}

// readFirst looks at the first frame, unless it is too big for a refusal.
func (s *answerStream) readFirst() {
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
		s.ahead, s.err, s.refused = nil, refused, true
		return
	}
	s.ahead, s.err = append(s.ahead, frame[:n]...), err
}

// The deadlines are for link.EndStream and for whoever ends a read or a write.

// SetDeadline passes the deadline on.
func (s *answerStream) SetDeadline(t time.Time) error {
	if d, ok := s.ReadWriteCloser.(interface{ SetDeadline(time.Time) error }); ok {
		return d.SetDeadline(t)
	}
	return errors.ErrUnsupported
}

// SetReadDeadline passes the deadline on.
func (s *answerStream) SetReadDeadline(t time.Time) error {
	if d, ok := s.ReadWriteCloser.(interface{ SetReadDeadline(time.Time) error }); ok {
		return d.SetReadDeadline(t)
	}
	return errors.ErrUnsupported
}

// SetWriteDeadline passes the deadline on.
func (s *answerStream) SetWriteDeadline(t time.Time) error {
	if d, ok := s.ReadWriteCloser.(interface{ SetWriteDeadline(time.Time) error }); ok {
		return d.SetWriteDeadline(t)
	}
	return errors.ErrUnsupported
}

// refusalAsAnswer finds a StreamReject that was read as answer. The fields that
// answer does not have are still in it.
func refusalAsAnswer(answer proto.Message) error {
	raw, err := proto.Marshal(answer)
	if err != nil {
		return nil
	}
	return refusalIn(raw)
}

// refusalIn is the refusal in a frame, or nil.
func refusalIn(frame []byte) error {
	var rej v2pb.StreamReject
	if proto.Unmarshal(frame, &rej) != nil {
		return nil
	}
	if rej.GetCode() == noPlugin {
		return &PluginMissingError{Message: rej.GetMessage()}
	}
	if !hostuser.IsCode(rej.GetCode()) {
		return nil
	}
	return &HostUserError{Code: rej.GetCode(), Message: rej.GetMessage()}
}

// Rejected is the code and the message of a StreamReject that was read as
// answer, if that is what it was.
func Rejected(answer proto.Message) (code, message string) {
	var rej v2pb.StreamReject
	if raw, err := proto.Marshal(answer); err != nil || proto.Unmarshal(raw, &rej) != nil {
		return "", ""
	}
	return rej.GetCode(), rej.GetMessage()
}
