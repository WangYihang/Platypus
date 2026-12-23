package forward

import (
	"errors"
	"io"

	"google.golang.org/protobuf/proto"

	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// ReadTarget reads the target from the metadata of a
// STREAM_TYPE_TCP_CONNECT stream. The error is a *Refusal.
func ReadTarget(metadata []byte) (host string, port uint16, err error) {
	_, host, port, err = readRequest(metadata)
	return host, port, err
}

func readRequest(metadata []byte) (*v2pb.TcpConnectRequest, string, uint16, error) {
	req := &v2pb.TcpConnectRequest{}
	if err := proto.Unmarshal(metadata, req); err != nil {
		return nil, "", 0, &Refusal{CodeMalformed, "the request cannot be read"}
	}
	host, err := NormalHost(req.Host)
	if err != nil || req.Port == 0 || req.Port > 65535 {
		return nil, "", 0, &Refusal{CodeMalformed, "the target is not a host and a port"}
	}
	return req, host, uint16(req.Port), nil
}

// Reject answers a stream that gets no connection with err, which may be
// a *Refusal.
func Reject(stream io.Writer, err error) error {
	var r *Refusal
	if !errors.As(err, &r) {
		r = &Refusal{CodeUnreachable, err.Error()}
	}
	return link.WriteFrame(stream, &v2pb.TcpConnectResponse{RejectCode: r.Code, RejectMessage: r.Message})
}

// Accept answers a stream whose connection to address is there, and
// returns the stream to carry it.
func Accept(stream io.ReadWriteCloser, address string) (*Conn, error) {
	if err := link.WriteFrame(stream, &v2pb.TcpConnectResponse{Address: address}); err != nil {
		return nil, err
	}
	return newConn(stream), nil
}

// Metered is a Conn that tells what is read from it.
type Metered struct {
	*Conn
	Moved func(n int)
}

func (m Metered) Read(p []byte) (int, error) {
	n, err := m.Conn.Read(p)
	if n > 0 {
		m.Moved(n)
	}
	return n, err
}
