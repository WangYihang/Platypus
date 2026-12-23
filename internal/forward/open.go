package forward

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Opener opens a stream to an agent; *link.Session implements it.
type Opener interface {
	OpenContext(ctx context.Context, t v2pb.StreamType, metadata []byte, correlationID string) (io.ReadWriteCloser, error)
}

// MaxWaiting is how many connections of a tunnel wait to be accepted by the
// server. The CLI keeps to it.
const MaxWaiting = 32

// maxMessage bounds what the other end says about a refusal, in bytes.
const maxMessage = 256

// refusalFrom reads a refusal of the other end, which may say anything:
// the result has a known code and one short line.
func refusalFrom(resp *v2pb.TcpConnectResponse) *Refusal {
	r := &Refusal{Code: CodeUnreachable, Message: strings.Map(func(c rune) rune {
		if unicode.IsPrint(c) {
			return c
		}
		return '?'
	}, resp.RejectMessage)}
	if slices.Contains(codes, resp.RejectCode) {
		r.Code = resp.RejectCode
	}
	if len(r.Message) > maxMessage {
		r.Message = strings.ToValidUTF8(r.Message[:maxMessage], "") + "…"
	}
	return r
}

// Open has the agent at the other end of agent connect to host and port under
// g. The connection and the wait for it end with ctx, so ctx is the
// place for whatever may take the access away. address is what the agent
// dialed. An error may be a *Refusal.
func Open(ctx context.Context, agent Opener, host string, port uint16, g Grant, correlationID string) (conn *Conn, address string, err error) {
	req := &v2pb.TcpConnectRequest{Host: host, Port: uint32(port), Named: g.Named, ThisHost: g.ThisHost}
	for _, n := range g.Networks {
		req.Networks = append(req.Networks, n.String())
	}
	meta, err := proto.Marshal(req)
	if err != nil {
		return nil, "", err
	}
	stream, err := agent.OpenContext(ctx, v2pb.StreamType_STREAM_TYPE_TCP_CONNECT, meta, correlationID)
	if err != nil {
		return nil, "", err
	}
	release := context.AfterFunc(ctx, func() { _ = closeStream(stream) })
	var resp v2pb.TcpConnectResponse
	err = link.ReadFrame(stream, &resp)
	switch {
	case err != nil:
		err = errors.Join(ctx.Err(), fmt.Errorf("the agent did not answer: %w", err))
	case resp.RejectCode != "":
		err = refusalFrom(&resp)
	}
	if err != nil {
		release()
		_ = closeStream(stream)
		return nil, "", err
	}
	conn = newConn(stream)
	conn.release = release
	return conn, resp.Address, nil
}
