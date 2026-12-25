package api

import (
	"bytes"
	"context"
	"io"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/core"
	"github.com/WangYihang/Platypus/internal/drain"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// The link of the agent is handed over while a file is read from it: the parts
// of the file that are still missing come, and only then the link is given away.
// If they do not come, the transfer says why.
func TestDownloadWhileTheLinkIsHandedOver(t *testing.T) {
	content := bytes.Repeat([]byte("0123456789abcde"), (readPiece+readFrame)/15)
	for name, c := range map[string]struct {
		limit          int64
		fails          string // what the agent says
		status, reason string
	}{
		"all comes":        {limit: readPiece, status: storage.TransferStatusDone},
		"cut off":          {limit: readFrame, status: storage.TransferStatusFailed, reason: drain.MovedMessage},
		"the agent failed": {fails: "input/output error", status: storage.TransferStatusFailed, reason: "input/output error"},
	} {
		t.Run(name, func(t *testing.T) {
			var a *archiveTestAgent
			handed := make(chan struct{})
			a, srv := readServer(t, true, func(typ v2pb.StreamType, req *v2pb.FileReadRequest, s io.ReadWriteCloser) {
				if typ == v2pb.StreamType_STREAM_TYPE_LINK_DRAIN {
					return
				}
				if req.Offset == 0 {
					sess, _, _ := a.svc.GetLocal("agent-r")
					go func() {
						defer close(handed)
						a.svc.Handover(context.Background(), core.HandoverOptions{IdleBy: time.Now().Add(time.Hour)})
					}()
					<-sess.MoveBegun()
				}
				if c.fails != "" {
					_ = link.WriteFrame(s, &v2pb.FileReadResponse{Size: 10})
					_ = link.WriteFrame(s, &v2pb.FileChunk{Data: []byte("01")})
					_ = link.WriteFrame(s, &v2pb.FileChunk{Error: c.fails})
					return
				}
				_ = sendFile(s, req, content, c.limit)
			})
			got, err := io.ReadAll(get(t.Context(), t, a, srv, "/fs/read", "").Body)
			if done := c.status == storage.TransferStatusDone; done != (err == nil && bytes.Equal(got, content)) {
				t.Errorf("%d bytes, %v", len(got), err)
			}
			if f := a.recorder.waitFinals(t, 1)[0]; f.Status != c.status || f.Error != c.reason {
				t.Errorf("transfer: %+v", f)
			}
			select {
			case <-handed:
			case <-time.After(10 * time.Second):
				t.Error("the link was not given away")
			}
		})
	}
}
