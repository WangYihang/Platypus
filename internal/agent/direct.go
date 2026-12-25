package agent

import (
	"context"
	"errors"
	"io"
	"sync/atomic"
	"time"

	"github.com/quic-go/quic-go"
	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/direct"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/log"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

const (
	directReportEvery = time.Second
	directOpenWait    = 5 * time.Second
	// maxDirect is how many connections there may be at once. A client that
	// gets none copies through the server.
	maxDirect = 32
)

var directNow atomic.Int32

// directHandler serves STREAM_TYPE_DIRECT, the order of the server to let one
// computer connect directly, for one file. All ends with the stream of the
// server.
func directHandler(hdr *v2pb.StreamHeader, deps AgentHandlerDeps) func(context.Context, io.ReadWriteCloser, *v2pb.DirectRequest) error {
	return func(ctx context.Context, stream io.ReadWriteCloser, req *v2pb.DirectRequest) error {
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		defer func() { _ = stream.Close() }()
		defer directNow.Add(-1)
		if directNow.Add(1) > maxDirect {
			return link.WriteFrame(stream, &v2pb.DirectReport{Code: "no_way", Message: "the host has too many direct connections"})
		}
		// Not the plugins that a manifest claims other types for: only files.
		d := &directHost{hdr: hdr, req: req, deps: AgentHandlerDeps{PluginStream: deps.PluginStream}}
		conn, err := d.meet(ctx, stream, deps.Direct)
		if err != nil {
			return link.WriteFrame(stream, &v2pb.DirectReport{Code: "no_way", Message: err.Error()})
		}
		defer conn.Close(false)
		go func() { // the server says nothing more: this waits for its end
			_, _ = stream.Read(make([]byte, 1))
			cancel()
			conn.Close(false)
		}()
		if err := link.WriteFrame(stream, &v2pb.DirectReport{Connected: conn.To.String()}); err != nil {
			return err
		}
		go d.serve(ctx, conn)
		return d.report(conn, stream)
	}
}

// directHost is the agent's side of one direct connection.
type directHost struct {
	hdr      *v2pb.StreamHeader
	req      *v2pb.DirectRequest
	deps     AgentHandlerDeps
	position atomic.Int64
}

// meet exchanges addresses with the server and connects.
func (d *directHost) meet(ctx context.Context, stream io.ReadWriter, server string) (*direct.Conn, error) {
	end, err := direct.New()
	if err != nil {
		return nil, err
	}
	defer end.Close()
	first := &v2pb.DirectReport{Key: end.Key(), Addresses: &v2pb.DirectAddresses{}}
	first.Addresses.Seen, first.Addresses.Own = end.Addresses(ctx, direct.Servers(d.req.GetStunServers(), server)).Strings()
	if err := link.WriteFrame(stream, first); err != nil {
		return nil, err
	}
	var peer v2pb.DirectPeer
	if err := link.ReadFrame(stream, &peer); err != nil {
		return nil, err
	}
	m := direct.Meeting{Secret: d.req.GetSecret(), Key: d.req.GetPeerKey()}
	if m.Peer, err = direct.ParseAddresses(peer.GetAddresses().GetSeen(), peer.GetAddresses().GetOwn()); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, direct.Patience)
	defer cancel()
	return end.Connect(ctx, direct.Host, m)
}

// report tells the server how far it is until the connection ends.
func (d *directHost) report(conn *direct.Conn, stream io.Writer) error {
	t := time.NewTicker(directReportEvery)
	defer t.Stop()
	for told := int64(-1); ; {
		select {
		case <-conn.Context().Done():
			cause := context.Cause(conn.Context())
			last := &v2pb.DirectReport{Position: d.position.Load(), Done: direct.Done(cause)}
			if !last.Done {
				last.Code, last.Message = "ended", cause.Error()
			}
			return link.WriteFrame(stream, last)
		case <-t.C:
			if at := d.position.Load(); at != told {
				told = at
				if err := link.WriteFrame(stream, &v2pb.DirectReport{Position: at}); err != nil {
					return err
				}
			}
		}
	}
}

func (d *directHost) serve(ctx context.Context, conn *direct.Conn) {
	for {
		s, err := conn.AcceptStream(ctx)
		if err != nil {
			return
		}
		go d.stream(ctx, s)
	}
}

// stream does what the computer opened s for, as the server allowed it.
func (d *directHost) stream(ctx context.Context, s *quic.Stream) {
	var open v2pb.DirectOpen
	_ = s.SetReadDeadline(time.Now().Add(directOpenWait))
	err := link.ReadFrame(s, &open)
	_ = s.SetReadDeadline(time.Time{})
	w := &directStream{Stream: s, position: &d.position}
	if err != nil {
		_ = w.Close()
		return
	}
	if open.GetProbe() {
		_, _ = io.Copy(io.Discard, s)
		_ = w.Close()
		return
	}
	hdr, err := d.header(open.GetOffset())
	if err != nil {
		rejectStream(w, "malformed_metadata", err.Error())
		return
	}
	w.at = open.GetOffset()
	log.L.Debug("direct.stream", "type", hdr.GetType().String(), "correlation_id", hdr.GetCorrelationId(), "offset", w.at)
	dispatchStream(ctx, hdr, w, d.deps)
}

// header is that of the stream that the server would have opened.
func (d *directHost) header(offset int64) (*v2pb.StreamHeader, error) {
	hdr := proto.CloneOf(d.hdr)
	var what proto.Message
	switch a := d.req.GetAllowed().(type) {
	case *v2pb.DirectRequest_Read:
		read := proto.CloneOf(a.Read)
		read.Offset = offset
		hdr.Type, what = v2pb.StreamType_STREAM_TYPE_FILE_READ, read
	case *v2pb.DirectRequest_UploadId:
		hdr.Type, what = v2pb.StreamType_STREAM_TYPE_FILE_UPLOAD, &v2pb.FileUploadRequest{UploadId: a.UploadId,
			Step: &v2pb.FileUploadRequest_Part{Part: &v2pb.FileUploadPart{Offset: offset}}}
	default:
		return nil, errors.New("the server allowed nothing that this agent knows")
	}
	meta, err := proto.Marshal(what)
	if err == nil && d.req.GetUser() != "" {
		meta, err = proto.Marshal(&v2pb.AsUserRequest{User: d.req.GetUser(), SignedIn: d.req.GetSignedIn(), Type: hdr.GetType(), Metadata: meta})
		hdr.Type = v2pb.StreamType_STREAM_TYPE_AS_USER
	}
	hdr.Metadata = meta
	return hdr, err
}

// directStream counts what it sends.
type directStream struct {
	*quic.Stream
	at       int64
	position *atomic.Int64
}

func (s *directStream) Write(p []byte) (int, error) {
	n, err := s.Stream.Write(p)
	s.at += int64(n)
	s.position.Store(s.at)
	return n, err
}

// Close ends both directions; that of a QUIC stream ends the sending only.
func (s *directStream) Close() error {
	s.CancelRead(0)
	return s.Stream.Close()
}
