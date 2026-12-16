package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"

	"google.golang.org/protobuf/proto"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// listDirBody is the /fs/list JSON as a client sees it.
type listDirBody struct {
	Entries []struct {
		Name string `json:"name"`
	} `json:"entries"`
	NextCursor *string `json:"next_cursor"`
	Paged      bool    `json:"paged"`
	Complete   bool    `json:"complete"`
}

func getListDir(t *testing.T, env *rpcTestEnv, q url.Values) (int, listDirBody, string) {
	t.Helper()
	resp := env.do(t, http.MethodGet, "/fs/list?"+q.Encode(), nil)
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var body listDirBody
	if resp.StatusCode == http.StatusOK {
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatalf("decode %s: %v", raw, err)
		}
	}
	return resp.StatusCode, body, string(raw)
}

func fileEntries(names ...string) []*v2pb.FileEntry {
	out := make([]*v2pb.FileEntry, 0, len(names))
	for _, n := range names {
		out = append(out, &v2pb.FileEntry{Name: n})
	}
	return out
}

func listDirReply(ld *v2pb.ListDirResponse) *v2pb.RpcResponse {
	return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_ListDir{ListDir: ld}}
}

// recordListDir captures the ListDirRequests the stub agent receives.
type recordListDir struct {
	mu   sync.Mutex
	reqs []*v2pb.ListDirRequest
}

func (r *recordListDir) add(req *v2pb.ListDirRequest) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reqs = append(r.reqs, proto.Clone(req).(*v2pb.ListDirRequest))
}

func (r *recordListDir) last(t *testing.T) *v2pb.ListDirRequest {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.reqs) == 0 {
		t.Fatal("agent saw no list_dir request")
	}
	return r.reqs[len(r.reqs)-1]
}

// Without a cursor the handler asks for the first page and passes the
// agent's next_cursor on; the listing is not complete.
func TestRPCv2_ListDir_FirstPageWithoutCursor(t *testing.T) {
	var rec recordListDir
	env := setupRPCAgent(t, "a1", func(req *v2pb.RpcRequest) *v2pb.RpcResponse {
		rec.add(req.GetListDir())
		return listDirReply(&v2pb.ListDirResponse{Entries: fileEntries("a", "b"), NextCursor: "c1", Paged: true})
	})

	status, body, raw := getListDir(t, env, url.Values{"path": {"/big"}})
	if status != http.StatusOK {
		t.Fatalf("status %d: %s", status, raw)
	}
	got := rec.last(t)
	if got.GetPath() != "/big" || got.GetCursor() != "" || got.GetLimit() != 0 {
		t.Fatalf("agent request = %+v; want path only", got)
	}
	if len(body.Entries) != 2 || body.NextCursor == nil || *body.NextCursor != "c1" || !body.Paged || body.Complete {
		t.Fatalf("body = %s", raw)
	}
}

// With a cursor and limit the handler forwards both; the last page has
// no next_cursor and is complete.
func TestRPCv2_ListDir_WithCursorAndLimit(t *testing.T) {
	var rec recordListDir
	env := setupRPCAgent(t, "a1", func(req *v2pb.RpcRequest) *v2pb.RpcResponse {
		rec.add(req.GetListDir())
		return listDirReply(&v2pb.ListDirResponse{Entries: fileEntries("c"), Paged: true})
	})

	status, body, raw := getListDir(t, env, url.Values{"path": {"/big"}, "cursor": {"c1"}, "limit": {"500"}})
	if status != http.StatusOK {
		t.Fatalf("status %d: %s", status, raw)
	}
	got := rec.last(t)
	if got.GetCursor() != "c1" || got.GetLimit() != 500 {
		t.Fatalf("agent request = %+v; want cursor c1 limit 500", got)
	}
	if body.NextCursor != nil || !body.Complete || !body.Paged || len(body.Entries) != 1 {
		t.Fatalf("body = %s", raw)
	}
}

func TestRPCv2_ListDir_BadLimit(t *testing.T) {
	env := setupRPCAgent(t, "a1", func(*v2pb.RpcRequest) *v2pb.RpcResponse {
		t.Error("agent must not be called")
		return listDirReply(&v2pb.ListDirResponse{})
	})
	if status, _, raw := getListDir(t, env, url.Values{"path": {"/"}, "limit": {"-1"}}); status != http.StatusBadRequest {
		t.Fatalf("status %d (%s); want 400", status, raw)
	}
}

// An agent built before #409 never sets paged. Its single page is
// complete unless it holds exactly the host maximum, where the agent
// may have cut the directory.
func TestRPCv2_ListDir_AgentThatCannotPage(t *testing.T) {
	full := make([]string, listDirAgentPageMax)
	for i := range full {
		full[i] = fmt.Sprintf("f%05d", i)
	}
	for _, tc := range []struct {
		name     string
		entries  []string
		complete bool
	}{
		{"small", []string{"a", "b"}, true},
		{"exactly the cap", full, false},
		{"over the cap (agent without one)", append(append([]string{}, full...), "zz"), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := setupRPCAgent(t, "a1", func(*v2pb.RpcRequest) *v2pb.RpcResponse {
				return listDirReply(&v2pb.ListDirResponse{Entries: fileEntries(tc.entries...)})
			})
			status, body, raw := getListDir(t, env, url.Values{"path": {"/d"}})
			if status != http.StatusOK {
				t.Fatalf("status %d: %s", status, raw)
			}
			if body.Paged || body.NextCursor != nil || body.Complete != tc.complete || len(body.Entries) != len(tc.entries) {
				t.Fatalf("paged=%v next=%v complete=%v entries=%d; want complete=%v",
					body.Paged, body.NextCursor, body.Complete, len(body.Entries), tc.complete)
			}
		})
	}
}

// Continuing a listing on an agent that cannot page is refused rather
// than answered with the first page again.
func TestRPCv2_ListDir_CursorOnAgentThatCannotPage(t *testing.T) {
	t.Run("old agent drops the cursor", func(t *testing.T) {
		env := setupRPCAgent(t, "a1", func(*v2pb.RpcRequest) *v2pb.RpcResponse {
			return listDirReply(&v2pb.ListDirResponse{Entries: fileEntries("a")})
		})
		status, _, raw := getListDir(t, env, url.Values{"path": {"/d"}, "cursor": {"c1"}})
		if status != http.StatusNotImplemented || !strings.Contains(raw, "cannot continue") {
			t.Fatalf("status %d (%s); want 501", status, raw)
		}
	})
	t.Run("new agent with an old plugin", func(t *testing.T) {
		env := setupRPCAgent(t, "a1", func(*v2pb.RpcRequest) *v2pb.RpcResponse {
			return listDirReply(&v2pb.ListDirResponse{Error: listDirCannotPagePrefix + ": upgrade sys-files-read"})
		})
		status, _, raw := getListDir(t, env, url.Values{"path": {"/d"}, "cursor": {"c1"}})
		if status != http.StatusNotImplemented || !strings.Contains(raw, "upgrade sys-files-read") {
			t.Fatalf("status %d (%s); want 501", status, raw)
		}
	})
}
