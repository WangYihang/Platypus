package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/activity"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// Repeated /fs/list and /fs/stat calls fold into one row each, while
// every /exec keeps its own row.
func TestRPCv2_ReadsCoalesceExecDoesNot(t *testing.T) {
	env := setupRPCAgent(t, "coalesce-agent", func(req *v2pb.RpcRequest) *v2pb.RpcResponse {
		switch {
		case req.GetListDir() != nil:
			return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_ListDir{ListDir: &v2pb.ListDirResponse{}}}
		case req.GetStat() != nil:
			return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_Stat{Stat: &v2pb.StatResponse{Entry: &v2pb.FileEntry{Name: "x"}}}}
		case req.GetExec() != nil:
			return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_Exec{Exec: &v2pb.ExecResponse{}}}
		}
		return &v2pb.RpcResponse{Error: "unexpected"}
	})
	rec := activity.New(env.fixture.DB)
	activity.SetRecorder(rec)
	t.Cleanup(func() { activity.SetRecorder(nil) })

	for range 3 {
		mustOK(t, env.do(t, http.MethodGet, "/fs/list?path=/tmp", nil))
		mustOK(t, env.do(t, http.MethodGet, "/fs/stat?path=/tmp/x", nil))
		mustOK(t, env.do(t, http.MethodPost, "/exec", bytes.NewReader([]byte(`{"command":"id"}`))))
	}
	rec.Close() // drain the queue

	rows, _, err := env.fixture.DB.Activities().List(context.Background(), storage.AllHosts(), storage.ActivityFilter{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	byAction := map[string][]int64{}
	for _, a := range rows {
		byAction[a.Action] = append(byAction[a.Action], a.Count)
	}
	want := map[string][]int64{
		"file.list":    {3},
		"file.stat":    {3},
		"command.exec": {1, 1, 1},
	}
	for action, counts := range want {
		if got := byAction[action]; len(got) != len(counts) || got[0] != counts[0] {
			t.Errorf("%s row counts = %v; want %v", action, got, counts)
		}
	}
}

func mustOK(t *testing.T, resp *http.Response) {
	t.Helper()
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
}

// The list API adds count / first_at / last_at to every item and marks
// a capped total; CSV export appends the same three columns.
func TestActivities_ListExposesCoalescedFields(t *testing.T) {
	r, db, adminID, pid := activitiesTestSetup(t)
	ctx := context.Background()
	first := time.Date(2026, 3, 1, 10, 1, 0, 0, time.UTC)
	for i := range 3 {
		if err := db.Activities().Record(ctx, &storage.Activity{
			At: first.Add(time.Duration(i) * 2 * time.Minute), ProjectID: &pid,
			ActorType: storage.ActorTypeUser, ActorUser: adminID,
			Category: storage.CategoryFile, Action: "file.list",
			TargetType: "agent", TargetID: "h1", Meta: `{"path":"/srv"}`,
		}); err != nil {
			t.Fatalf("Record: %v", err)
		}
	}
	token := mintBearerForUserID(t, db, adminID, user.RoleAdmin)

	w := probeReqWithPath(r, "GET", "/api/v1/projects/"+pid+"/activities?include_total=true&q=srv", token, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var resp listActivitiesResponse
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(resp.Items) != 1 {
		t.Fatalf("items=%d; want 1", len(resp.Items))
	}
	it := resp.Items[0]
	if it.Count != 3 || !it.FirstAt.Equal(first) || !it.LastAt.Equal(first.Add(4*time.Minute)) || !it.At.Equal(first) {
		t.Fatalf("item count=%d at=%v first=%v last=%v", it.Count, it.At, it.FirstAt, it.LastAt)
	}
	if resp.Total == nil || *resp.Total != 1 || resp.TotalCapped {
		t.Fatalf("total=%v capped=%v; want 1, false", resp.Total, resp.TotalCapped)
	}

	w = probeReqWithPath(r, "GET", "/api/v1/projects/"+pid+"/activities/export?format=csv", token, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("export status=%d", w.Code)
	}
	lines := strings.Split(strings.TrimSpace(w.Body.String()), "\n")
	if !strings.HasSuffix(lines[0], ",meta,count,first_at,last_at,actor_name,full_command") {
		t.Fatalf("csv header = %q", lines[0])
	}
	if !strings.Contains(w.Body.String(), ",3,2026-03-01T10:01:00Z,2026-03-01T10:05:00Z") {
		t.Fatalf("csv body missing coalesced columns:\n%s", w.Body.String())
	}
}
