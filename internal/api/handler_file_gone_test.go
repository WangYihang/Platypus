package api

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// A download whose client goes away says so, in words of its own: the web UI
// starts it again, but not one that somebody canceled.
func TestArchiveClientGone(t *testing.T) {
	for name, more := range map[string]bool{"while the agent is silent": false, "while the agent sends": true} {
		t.Run(name, func(t *testing.T) {
			over := make(chan struct{})
			defer close(over)
			a := setupArchiveAgent(t, "agent-gone",
				func(_ *v2pb.FileScanRequest, s io.ReadWriteCloser) {
					defer s.Close()
					_ = link.WriteFrame(s, &v2pb.FileScanResponse{FileCount: 1, TotalBytes: 1 << 30})
				},
				func(_ *v2pb.FileArchiveRequest, s io.ReadWriteCloser) {
					defer s.Close()
					_ = link.WriteFrame(s, &v2pb.FileArchiveResponse{})
					chunk := &v2pb.FileChunk{Data: bytes.Repeat([]byte("X"), 4096)}
					for link.WriteFrame(s, chunk) == nil && more {
					}
					<-over
				})
			gin.SetMode(gin.TestMode)
			r := gin.New()
			a.registerArchiveRoutes(r)
			srv := httptest.NewServer(r)
			defer srv.Close()

			ctx, leave := context.WithCancel(t.Context())
			defer leave()
			req, _ := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+a.fixture.URL("/fs/archive"),
				bytes.NewReader([]byte(`{"paths":["/big"],"format":"tar"}`)))
			req.Header.Set("Authorization", "Bearer "+a.fixture.Token)
			req.Header.Set("Content-Type", "application/json")
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if _, err := io.ReadFull(resp.Body, make([]byte, 1024)); err != nil {
				t.Fatal(err)
			}
			leave()
			if f := a.recorder.waitFinals(t, 1)[0]; f.Status != storage.TransferStatusCanceled || f.Error != errClientGone.Error() {
				t.Errorf("transfer: %+v", f)
			}
		})
	}
}
