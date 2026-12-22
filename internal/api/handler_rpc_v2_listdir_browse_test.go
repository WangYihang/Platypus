package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// browseBody is the /fs/list JSON of a browse page as a client sees it;
// pointers tell an absent field from a zero one.
type browseBody struct {
	Entries []struct {
		Name string `json:"name"`
	} `json:"entries"`
	NextCursor *string `json:"next_cursor"`
	Paged      bool    `json:"paged"`
	Complete   bool    `json:"complete"`
	Browse     bool    `json:"browse"`
	Snapshot   string  `json:"snapshot"`
	Total      *uint64 `json:"total"`
	DirTotal   *uint64 `json:"dir_total"`
	Offset     uint64  `json:"offset"`
	HasMore    bool    `json:"has_more"`
	TakenAt    string  `json:"taken_at"`
	TooLarge   bool    `json:"too_large"`
}

func getBrowse(t *testing.T, env *rpcTestEnv, q url.Values) (int, browseBody, string) {
	t.Helper()
	resp := env.do(t, http.MethodGet, "/fs/list?"+q.Encode(), nil)
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var body browseBody
	if resp.StatusCode == http.StatusOK {
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatalf("decode %s: %v", raw, err)
		}
	}
	return resp.StatusCode, body, string(raw)
}

// A browse query is forwarded field by field, and the snapshot page
// comes back with its id, totals, offset and taken_at.
func TestRPCv2_ListDir_BrowseForwardsAndReturnsSnapshot(t *testing.T) {
	var rec recordListDir
	taken := time.Date(2026, 12, 16, 10, 11, 12, 0, time.UTC)
	env := setupRPCAgent(t, "a1", func(req *v2pb.RpcRequest) *v2pb.RpcResponse {
		rec.add(req.GetListDir())
		return listDirReply(&v2pb.ListDirResponse{
			Entries: fileEntries("x", "y"), Paged: true, Browse: true, Snapshot: "b1.s",
			Total: 289_113, DirTotal: 300_000, Offset: 200, HasMore: true, TakenAtUnixNano: taken.UnixNano(),
		})
	})

	status, body, raw := getBrowse(t, env, url.Values{
		"path": {"/big"}, "snapshot": {"b1.s"}, "offset": {"200"}, "limit": {"100"}, "sort": {"mtime"},
		"desc": {"1"}, "dirs_first": {"true"}, "hide_hidden": {"1"}, "q": {"log"}, "cursor": {"ignored"},
	})
	if status != http.StatusOK {
		t.Fatalf("status %d: %s", status, raw)
	}
	got := rec.last(t)
	if !got.GetBrowse() || got.GetSnapshot() != "b1.s" || got.GetOffset() != 200 || got.GetLimit() != 100 ||
		got.GetSort() != "mtime" || !got.GetDesc() || !got.GetDirsFirst() || !got.GetHideHidden() ||
		got.GetFilter() != "log" || got.GetCursor() != "" || got.GetFsOrder() {
		t.Fatalf("agent request = %+v", got)
	}
	if !body.Browse || body.Snapshot != "b1.s" || body.Total == nil || *body.Total != 289_113 ||
		body.DirTotal == nil || *body.DirTotal != 300_000 || body.Offset != 200 || !body.HasMore || body.Complete ||
		body.TakenAt != "2026-12-16T10:11:12Z" || body.NextCursor != nil || len(body.Entries) != 2 {
		t.Fatalf("body = %s", raw)
	}
}

// ?browse=1 alone asks for a first browse page.
func TestRPCv2_ListDir_BrowseFlagAlone(t *testing.T) {
	var rec recordListDir
	env := setupRPCAgent(t, "a1", func(req *v2pb.RpcRequest) *v2pb.RpcResponse {
		rec.add(req.GetListDir())
		return listDirReply(&v2pb.ListDirResponse{Entries: fileEntries("a"), Paged: true, Browse: true, Snapshot: "b1.s", Total: 1, DirTotal: 1})
	})
	status, body, raw := getBrowse(t, env, url.Values{"path": {"/d"}, "browse": {"1"}})
	if status != http.StatusOK || !rec.last(t).GetBrowse() || !body.Complete || body.Total == nil || *body.Total != 1 {
		t.Fatalf("status %d body %s", status, raw)
	}
}

// Over the agent's caps there is no snapshot and no total; the page
// says too_large, and fs_order paging is forwarded.
func TestRPCv2_ListDir_BrowseTooLarge(t *testing.T) {
	var rec recordListDir
	env := setupRPCAgent(t, "a1", func(req *v2pb.RpcRequest) *v2pb.RpcResponse {
		rec.add(req.GetListDir())
		return listDirReply(&v2pb.ListDirResponse{Entries: fileEntries("a"), Paged: true, Browse: true, TooLarge: true, HasMore: true, Offset: 500})
	})
	status, body, raw := getBrowse(t, env, url.Values{"path": {"/huge"}, "fs_order": {"1"}, "offset": {"500"}})
	if status != http.StatusOK {
		t.Fatalf("status %d: %s", status, raw)
	}
	if !rec.last(t).GetFsOrder() {
		t.Fatal("fs_order not forwarded")
	}
	if !body.TooLarge || body.Total != nil || body.DirTotal != nil || body.Snapshot != "" || !body.HasMore || body.Offset != 500 {
		t.Fatalf("body = %s", raw)
	}
}

// An agent without browse snapshots answers a first-page browse request
// with a plain page: browse=false tells the client sort and filter were
// not applied, and the cursor fields keep working.
func TestRPCv2_ListDir_BrowseAgainstOldAgent(t *testing.T) {
	env := setupRPCAgent(t, "a1", func(req *v2pb.RpcRequest) *v2pb.RpcResponse {
		return listDirReply(&v2pb.ListDirResponse{Entries: fileEntries("a", "b"), NextCursor: "c1", Paged: true})
	})
	status, body, raw := getBrowse(t, env, url.Values{"path": {"/d"}, "sort": {"size"}, "q": {"x"}})
	if status != http.StatusOK {
		t.Fatalf("status %d: %s", status, raw)
	}
	if body.Browse || body.Total != nil || body.NextCursor == nil || *body.NextCursor != "c1" || !body.Paged || body.Complete {
		t.Fatalf("body = %s", raw)
	}

	// A later page or a snapshot id cannot be answered by such an agent.
	for _, q := range []url.Values{
		{"path": {"/d"}, "offset": {"100"}},
		{"path": {"/d"}, "snapshot": {"b1.s"}},
		{"path": {"/d"}, "browse": {"1"}, "fs_order": {"1"}},
	} {
		status, _, raw := getBrowse(t, env, q)
		if status != http.StatusNotImplemented || !strings.Contains(raw, `"error":"`+listDirCannotBrowsePrefix) {
			t.Fatalf("%v: status %d body %q, want 501 %s", q, status, raw, listDirCannotBrowsePrefix)
		}
	}
}

// The agent bridge's refusal (sys-files-read too old) maps to 501.
func TestRPCv2_ListDir_BrowseRefusedByBridge(t *testing.T) {
	env := setupRPCAgent(t, "a1", func(req *v2pb.RpcRequest) *v2pb.RpcResponse {
		return listDirReply(&v2pb.ListDirResponse{Error: "list_dir_cannot_browse: upgrade sys-files-read"})
	})
	status, _, raw := getBrowse(t, env, url.Values{"path": {"/d"}, "offset": {"100"}})
	if status != http.StatusNotImplemented || !strings.Contains(raw, "upgrade sys-files-read") {
		t.Fatalf("status %d body %q", status, raw)
	}
}

func TestRPCv2_ListDir_BrowseBadQuery(t *testing.T) {
	env := setupRPCAgent(t, "a1", func(req *v2pb.RpcRequest) *v2pb.RpcResponse {
		t.Error("agent called for a bad query")
		return listDirReply(&v2pb.ListDirResponse{})
	})
	for _, q := range []url.Values{
		{"path": {"/d"}, "sort": {"owner"}},
		{"path": {"/d"}, "offset": {"-1"}},
		{"path": {"/d"}, "offset": {"x"}},
	} {
		if status, _, raw := getBrowse(t, env, q); status != http.StatusBadRequest {
			t.Fatalf("%v: status %d body %q, want 400", q, status, raw)
		}
	}
}
