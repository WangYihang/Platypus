package forward

import (
	"context"
	"errors"
	"fmt"
	"io"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Opener opens a stream to an agent; *link.Session implements it.
type Opener interface {
	OpenContext(ctx context.Context, t v2pb.StreamType, metadata []byte, correlationID string) (io.ReadWriteCloser, error)
}

// Agent is the server's side of the link to one agent. All connections of
// the link belong to one Agent, as they share its budget.
type Agent struct {
	link   Opener
	budget *budget
}

// NewAgent returns the Agent on a new link.
func NewAgent(link Opener) *Agent { return &Agent{link: link, budget: newBudget()} }

// Open has the agent connect to host and port
// under g. The connection and the wait for it end with ctx, so ctx is the
// place for whatever may take the access away. address is what the agent
// dialed. An error may be a *Refusal.
func (a *Agent) Open(ctx context.Context, host string, port uint16, g Grant, correlationID string) (conn *Conn, address string, err error) {
	req := &v2pb.TcpConnectRequest{Host: host, Port: uint32(port), Named: g.Named, ThisHost: g.ThisHost}
	for _, n := range g.Networks {
		req.Networks = append(req.Networks, n.String())
	}
	meta, err := proto.Marshal(req)
	if err != nil {
		return nil, "", err
	}
	stream, err := a.link.OpenContext(ctx, v2pb.StreamType_STREAM_TYPE_TCP_CONNECT, meta, correlationID)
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
		err = &Refusal{resp.RejectCode, resp.RejectMessage}
	}
	if err != nil {
		release()
		_ = closeStream(stream)
		return nil, "", err
	}
	conn = newConn(stream, a.budget)
	conn.release = release
	return conn, resp.Address, nil
}
