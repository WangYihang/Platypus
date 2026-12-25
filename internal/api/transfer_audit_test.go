package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// A finished upload writes exactly one activity row, its outcome, when
// the routes are wired with a TransferAudit as in production:
// the opening operation records only refusals and failures.
func TestFileTransferCompletionAudited(t *testing.T) {
	a := setupUploadAgent(t, "agent-up-audit", func(_ *v2pb.FileWriteRequest, stream io.ReadWriteCloser) {
		defer stream.Close()
		_ = link.WriteFrame(stream, &v2pb.FileWriteResponse{})
		var n int64
		for {
			var ch v2pb.FileChunk
			if err := link.ReadFrame(stream, &ch); err != nil {
				break
			}
			n += int64(len(ch.Data))
			if ch.Eof {
				break
			}
		}
		_ = link.WriteFrame(stream, &v2pb.FileWriteResult{BytesWritten: n})
	})
	rec := activity.New(a.fixture.DB)
	activity.SetRecorder(rec)
	t.Cleanup(func() { activity.SetRecorder(nil) })

	gin.SetMode(gin.TestMode)
	r := gin.New()
	RegisterV2FileArchiveRoutes(r, FileArchiveDeps{
		Service: a.svc, RBAC: a.fixture.RBAC, Recorder: a.recorder, Cancels: a.cancels,
		IDGenerator: func() string { return "ft-audit-1" },
		Activity:    operations.NewTransferAudit(rec),
	})
	srv := httptest.NewServer(r)
	defer srv.Close()

	resp := a.authedPut(t, srv.URL, "/fs/upload?path=/dest/a.bin&total_bytes=3", []byte("abc"))
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("upload status = %d", resp.StatusCode)
	}
	rec.Close()

	pid := a.fixture.ProjectID
	rows, _, err := a.fixture.DB.Activities().List(context.Background(), storage.AllHosts(), storage.ActivityFilter{
		ProjectID: &pid, Categories: []string{storage.CategoryFile},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("file rows = %+v, want one", rows)
	}
	if r := rows[0]; r.Action != "upload.file" || r.Outcome != storage.OutcomeSuccess || r.TargetLabel != "/dest/a.bin" {
		t.Fatalf("row = %+v", r)
	}
}
