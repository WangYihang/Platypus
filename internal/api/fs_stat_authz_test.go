package api

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// The permission is checked before the host is asked: without it the answer is
// the same for a path that exists and one that does not.
func TestStatAnswersAlikeWithoutPermission(t *testing.T) {
	var asked atomic.Int64
	e := setupFileAuthzEnvWith(t, func(req *v2pb.RpcRequest) *v2pb.RpcResponse {
		asked.Add(1)
		st := &v2pb.StatResponse{Entry: &v2pb.FileEntry{Name: "x"}}
		if strings.HasSuffix(req.GetStat().GetPath(), "missing") {
			st = &v2pb.StatResponse{Error: "stat: lstat /missing: no such file or directory"}
		}
		return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_Stat{Stat: st}}
	})
	url := func(path string) string {
		return e.agentURL(e.fixture.ProjectID, e.fixture.AgentID, "/fs/stat?path="+path)
	}
	for _, role := range []string{"viewer", "non-member"} {
		there, body := e.call(t, role, http.MethodGet, url("/there"))
		missing, other := e.call(t, role, http.MethodGet, url("/missing"))
		if there != http.StatusForbidden || missing != there || !isAnswer(missing, other, `{"error":"insufficient project role"}`) || !isAnswer(there, body, `{"error":"insufficient project role"}`) {
			t.Errorf("%s: %d %s, %d %s", role, there, body, missing, other)
		}
	}
	if n := asked.Load(); n != 0 {
		t.Errorf("the host was asked %d times", n)
	}
	if status, _ := e.call(t, "operator", http.MethodGet, url("/missing")); status != http.StatusNotFound {
		t.Errorf("operator: %d", status)
	}
}
