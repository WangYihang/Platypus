package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
)

// A read of a part of a file is in the activity log, whatever the part is;
// further parts of the same file share the row, with
// a second row when they become much. No transfer is listed.
func TestFileRead_Range_Audited(t *testing.T) {
	a := newRangeAgent(t, "agent-range-audit")
	signer := signerForTests(t)
	rec := activity.New(a.fixture.DB)
	gin.SetMode(gin.TestMode)
	r := gin.New()
	RegisterV2FileArchiveRoutes(r, FileArchiveDeps{
		Service: a.svc, RBAC: a.fixture.RBAC, Recorder: a.recorder, Cancels: a.cancels,
		PreviewSigner: signer, Activity: operations.NewTransferAudit(rec),
	})
	srv := httptest.NewServer(r)
	defer srv.Close()

	read := func(resp *http.Response, want int) {
		t.Helper()
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, resp.Body)
		if resp.StatusCode != want {
			t.Fatalf("status = %d, want %d", resp.StatusCode, want)
		}
	}
	get := func(path, rng string, want int) {
		t.Helper()
		read(fsReadGet(t, srv.URL, a.fixture.URL("/fs/read?path="+path), a.fixture.Token, rng), want)
	}
	get("/open", "bytes=1-", http.StatusPartialContent)
	for range 50 {
		get("/open", "bytes=20-29", http.StatusPartialContent)
	}
	get("/small-first&length=1", "", http.StatusOK)
	get("/small-first&offset=1", "", http.StatusOK)
	get("/last-first&offset=99", "", http.StatusOK)
	get("/last-first&offset=0&length=100", "", http.StatusOK)
	get("/past-first&offset=100", "", http.StatusOK)
	get("/past-first&offset=1", "", http.StatusOK)
	get("/both", "bytes=0-9", http.StatusPartialContent)
	get("/suffix", "bytes=-10", http.StatusPartialContent)
	get("/past-the-end", "bytes=100-", http.StatusRequestedRangeNotSatisfiable)

	// The same file by a link is another reader; its row names who made the link.
	link := previewLink(t, a, srv.URL, "/open")
	req, _ := http.NewRequest(http.MethodGet, srv.URL+link, nil)
	req.Header.Set("Range", "bytes=0-")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	read(resp, http.StatusPartialContent)
	rec.Close()

	rows, _, err := a.fixture.DB.Activities().List(context.Background(), storage.AllHosts(), storage.ActivityFilter{
		ProjectID: &a.fixture.ProjectID, Categories: []string{storage.CategoryFile},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, row := range rows {
		if row.Action != "download.file" || row.Outcome != storage.OutcomeSuccess || row.TargetType != "host" || row.TargetID == "" || row.ActorIP == "" {
			t.Errorf("row = %+v", row)
		}
		if row.ActorUser != "u-agent-route-admin" {
			t.Errorf("%s: read by %q", row.TargetLabel, row.ActorUser)
		}
		reader := "user "
		if row.TargetLabel == "/open" && strings.Contains(row.Meta, "bytes 0-99") {
			reader = "link "
		}
		got[reader+row.TargetLabel+" "+row.Meta] = true
	}
	want := []string{
		`user /open {"range":"bytes 1-99/100"}`, `user /open {"range":"bytes 20-29/100"}`,
		`user /small-first {"range":"bytes 0-0/100"}`, `user /small-first {"range":"bytes 1-99/100"}`,
		`user /last-first {"range":"bytes 99-99/100"}`, `user /last-first {"range":"bytes 0-99/100"}`,
		`user /past-first {"range":"bytes */100"}`, `user /past-first {"range":"bytes 1-99/100"}`,
		`user /both {"range":"bytes 0-9/100"}`, `user /suffix {"range":"bytes 90-99/100"}`, `link /open {"range":"bytes 0-99/100"}`,
	}
	if len(rows) != len(want) {
		t.Errorf("%d rows, want %d: %v", len(rows), len(want), got)
	}
	for _, row := range want {
		if !got[row] {
			t.Errorf("no row %s in %v", row, got)
		}
	}
	if n := len(a.recorder.created); n != 0 {
		t.Errorf("%d transfers listed, want none", n)
	}
}
