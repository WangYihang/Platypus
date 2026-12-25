package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// auditedFiles serves every file route of a with an activity log; rows ends it
// and returns what it has.
func auditedFiles(t *testing.T, a *fileTestAgent) (url string, rows func() []*storage.Activity) {
	t.Helper()
	rec := activity.New(a.fixture.DB)
	audit := operations.NewTransferAudit(rec)
	gin.SetMode(gin.TestMode)
	r := gin.New()
	RegisterV2FileRoutes(r, a.svc, a.fixture.RBAC, audit)
	RegisterV2FileArchiveRoutes(r, FileArchiveDeps{
		Service: a.svc, RBAC: a.fixture.RBAC, Recorder: NewDBTransferRecorder(a.fixture.DB), Activity: audit,
	})
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return srv.URL + a.fixture.URL(""), func() []*storage.Activity {
		srv.Close() // waits for the handlers
		rec.Close()
		found, _, err := a.fixture.DB.Activities().List(context.Background(), storage.AllHosts(), storage.ActivityFilter{Categories: []string{storage.CategoryFile}})
		if err != nil {
			t.Fatal(err)
		}
		return found
	}
}

func askFiles(t *testing.T, a *fileTestAgent, method, url, rng string, body io.Reader) int {
	t.Helper()
	req, _ := http.NewRequestWithContext(t.Context(), method, url, body)
	req.Header.Set("Authorization", "Bearer "+a.fixture.Token)
	if rng != "" {
		req.Header.Set("Range", rng)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode
}

// PUT /fs/write is in no list of transfers, so the activity log is the only
// place that shows it.
func TestFileWrite_Audited(t *testing.T) {
	a := setupFileAgent(t, "agent-write-audit", nil, func(req *v2pb.FileWriteRequest, s io.ReadWriteCloser) {
		defer s.Close()
		if req.Path == "/refused" {
			_ = link.WriteFrame(s, &v2pb.FileWriteResponse{Error: "no space left"})
			return
		}
		takeAll(s)
	})
	url, rows := auditedFiles(t, a)
	for path, want := range map[string]int{"/written": http.StatusOK, "/refused": http.StatusBadGateway} {
		if got := askFiles(t, a, http.MethodPut, url+"/fs/write?path="+path, "", bytes.NewReader([]byte("12345"))); got != want {
			t.Errorf("%s: status = %d, want %d", path, got, want)
		}
	}
	found := map[string]*storage.Activity{"/written": {}, "/refused": {}}
	for _, row := range rows() {
		if row.Action != "upload.file" || row.ActorUser == "" || row.ActorIP == "" || row.TargetType != "host" || row.TargetID == "" {
			t.Errorf("row = %+v", row)
		}
		found[row.TargetLabel] = row
	}
	var meta struct {
		Bytes int64 `json:"bytes_transferred"`
	}
	_ = json.Unmarshal([]byte(found["/written"].Meta), &meta)
	if len(found) != 2 || found["/written"].Outcome != storage.OutcomeSuccess || meta.Bytes != 5 {
		t.Errorf("rows = %+v", found)
	}
	if row := found["/refused"]; row.Outcome != storage.OutcomeError || !strings.Contains(row.Error, "no space left") {
		t.Errorf("refused = %+v", row)
	}
}

// A read that the agent refuses has a row with the reason, a whole file and
// each form of a range.
func TestFileRead_RefusalAudited(t *testing.T) {
	a := setupFileAgent(t, "agent-read-refused", func(_ *v2pb.FileReadRequest, s io.ReadWriteCloser) {
		defer s.Close()
		_ = link.WriteFrame(s, &v2pb.FileReadResponse{Error: "permission denied"})
	}, nil)
	url, rows := auditedFiles(t, a)
	reads := []string{"", "bytes=0-9", "bytes=-5"}
	for _, rng := range reads {
		if got := askFiles(t, a, http.MethodGet, url+"/fs/read?path=/etc/shadow", rng, nil); got < 400 {
			t.Errorf("range %q: status = %d", rng, got)
		}
	}
	found := rows()
	if len(found) != len(reads) {
		t.Errorf("%d rows, want %d", len(found), len(reads))
	}
	for _, row := range found {
		if row.Action != "download.file" || row.Outcome != storage.OutcomeError || row.TargetLabel != "/etc/shadow" ||
			!strings.Contains(row.Error, "permission denied") || row.ActorUser == "" || row.ActorIP == "" || row.Meta == "null" {
			t.Errorf("row = %+v", row)
		}
	}
}

// A finished download names the address, and the token when one was used, as
// every other row does.
func TestFileRead_RowNamesTheAddress(t *testing.T) {
	a := setupFileAgent(t, "agent-read-address", func(_ *v2pb.FileReadRequest, s io.ReadWriteCloser) {
		defer s.Close()
		_ = link.WriteFrame(s, &v2pb.FileReadResponse{Size: 2})
		_ = link.WriteFrame(s, &v2pb.FileChunk{Data: []byte("ok"), Eof: true})
	}, nil)
	url, rows := auditedFiles(t, a)
	if got := askFiles(t, a, http.MethodGet, url+"/fs/read?path=/a", "", nil); got != http.StatusOK {
		t.Fatalf("status = %d", got)
	}
	if found := rows(); len(found) != 1 || found[0].ActorIP == "" || found[0].ActorUser == "" || found[0].Outcome != storage.OutcomeSuccess {
		t.Errorf("rows = %+v", found)
	}
}
