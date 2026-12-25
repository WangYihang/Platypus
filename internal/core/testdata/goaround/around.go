// Package goaround opens streams to an agent without package core, in every
// way that TestAgentsAreCalledThroughCore has to find.
package goaround

import (
	"context"
	"io"

	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

type opener interface {
	OpenContext(ctx context.Context, t v2pb.StreamType, metadata []byte, correlationID string) (io.ReadWriteCloser, error)
}

func use(opener) {}

// All of them.
func All(ctx context.Context, sess *link.Session) {
	_, _ = sess.Open(v2pb.StreamType_STREAM_TYPE_RPC, nil, "")
	_, _ = sess.OpenContext(ctx, v2pb.StreamType_STREAM_TYPE_RPC, nil, "")
	_, _ = link.CallRPC(ctx, sess, nil, "")
	use(sess)
}
