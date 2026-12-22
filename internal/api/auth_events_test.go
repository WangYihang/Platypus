package api

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/mcpserver"
	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// loginsAgent answers the login collector's calls: btmp has n failed
// logins, every other with a password as its name, wtmp one login of
// "=alice", a name a spreadsheet would run.
func loginsAgent(n int) func(*v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
	now := time.Now()
	return func(pc *v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
		if pc.GetPluginId() != SysLoginsPluginID {
			return &v2pb.PluginCallResponse{Error: "plugin_not_installed"}
		}
		var req struct{ Sources []string }
		_ = json.Unmarshal(pc.GetPayload(), &req)
		events, statuses := []map[string]any{}, []map[string]any{}
		for _, src := range req.Sources {
			statuses = append(statuses, map[string]any{"source": src, "path": "/log/" + src, "available": src != "auth_log", "covers_from_ts": 1})
			switch src {
			case "wtmp":
				events = append(events, map[string]any{"event_key": "w", "source": src, "kind": "login", "user": "=alice", "user_known": true,
					"ts_us": now.Add(-time.Hour).UnixMicro(), "remote_ip": "192.0.2.1", "key_fingerprint": "SHA256:k"})
			case "btmp":
				for i := range n {
					user, known := "root", true
					if i%2 == 1 {
						user, known = "hunter2", false
					}
					events = append(events, map[string]any{"event_key": fmt.Sprint("b", i), "source": src, "kind": "login_failed", "user": user, "user_known": known,
						"success": false, "ts_us": now.Add(-time.Duration(i+1) * time.Second).UnixMicro(), "remote_ip": "192.0.2.9"})
				}
			}
		}
		payload, _ := json.Marshal(map[string]any{"events": events, "done": true, "errors": []string{}, "sources_status": statuses})
		return &v2pb.PluginCallResponse{Payload: payload}
	}
}

func TestREST_AuthEvents(t *testing.T) {
	_, db := hostsTestSetup(t)
	ctx := context.Background()
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	viewer := seedUserForAPITest(t, db, "viewer", user.RoleViewer)
	proj := seedProjectForAPITest(t, db, "prod", admin)
	if err := db.Projects().AddMember(ctx, proj.ID, viewer.ID, user.RoleViewer); err != nil {
		t.Fatal(err)
	}
	host := seedHostForSecurityTest(t, db, proj, "alpha")
	if _, err := db.ExecContext(ctx, `UPDATE hosts SET agent_id = ? WHERE id = ?`, "agent-logins", host.ID); err != nil {
		t.Fatal(err)
	}
	h := NewHostsHandler(db).WithAgentLinks(fakePluginAgent(t, "agent-logins", loginsAgent(60)))
	r := hostsRouterWithHandler(t, db, h)
	base := "/api/v1/projects/" + proj.ID
	do := func(who *user.User, method, path string, want int, out any) (string, func(string) string) {
		t.Helper()
		w := probeReqWithPath(r, method, base+path, mintSessionForTest(t, db, who), nil)
		if w.Code != want {
			t.Fatalf("%s %s: %d %s; want %d", method, path, w.Code, w.Body, want)
		}
		if out != nil {
			if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
		return w.Body.String(), w.Header().Get
	}
	events := "/hosts/" + host.ID + "/auth-events"
	search, export := "/inventory/auth-events/search", "/inventory/auth-events/export"

	do(viewer, "POST", events+"/refresh", 403, nil)
	var done operations.AuthEventsRefreshed
	do(admin, "POST", events+"/refresh", 200, &done)
	if done.NewEvents != 61 || done.Coverage.CompleteFromUnix == nil {
		t.Fatalf("refreshed = %+v", done)
	}
	for _, path := range []string{events, events + "/summary", search, export} {
		do(viewer, "GET", path, 403, nil)
	}

	for _, path := range []string{events + "?", search + "?"} {
		var page operations.AuthEventSearchResult
		do(admin, "GET", path, 200, &page)
		if len(page.Events) != 50 || page.NextCursor == "" || page.Events[0].Hostname != "alpha" {
			t.Fatalf("%s: %d events, next %q", path, len(page.Events), page.NextCursor)
		}
		next := page.NextCursor
		page = operations.AuthEventSearchResult{}
		if do(admin, "GET", path+"&cursor="+next, 200, &page); len(page.Events) != 11 || page.NextCursor != "" {
			t.Fatalf("%s page 2: %d events", path, len(page.Events))
		}
		page = operations.AuthEventSearchResult{}
		if do(admin, "GET", path+"&kind=login_failed&result=failure&user=root&remote=192.0.2.9&source=btmp&since=1&limit=200", 200, &page); len(page.Events) != 30 {
			t.Fatalf("%s filtered: %d events", path, len(page.Events))
		}
		for _, bad := range []string{"cursor=nope", "limit=ten", "kind=nope", "result=nope", "source=nope", "since=yesterday", "until=x"} {
			do(admin, "GET", path+"&"+bad, 400, nil)
		}
	}
	var sum operations.AuthEventsSummary
	do(admin, "GET", events+"/summary?days=7", 200, &sum)
	if sum.Counts["login_failed"] != 60 || len(sum.TopFailedUsers) != 2 || len(sum.LastLogins) != 1 {
		t.Fatalf("summary = %+v", sum)
	}
	do(admin, "GET", events+"/summary?days=x", 400, nil)
	do(admin, "GET", events+"/summary?days=400", 400, nil)

	body, header := do(admin, "GET", export+"?limit=1&fingerprint=k", 200, nil)
	rows, err := csv.NewReader(strings.NewReader(body)).ReadAll()
	if err != nil || len(rows) != 2 || len(rows[0]) != len(rows[1]) || rows[1][5] != "'=alice" || header("X-Inventory-Truncated") != "false" {
		t.Fatalf("csv = %q, %v", rows, err)
	}
	var page operations.AuthEventSearchResult
	_, header = do(admin, "GET", export+"?format=json&limit=55", 200, &page)
	if len(page.Events) != 55 || header("X-Inventory-Truncated") != "true" || header("X-Inventory-Next-Cursor") != page.NextCursor || page.NextCursor == "" {
		t.Fatalf("json: %d events, next %q", len(page.Events), page.NextCursor)
	}
	do(admin, "GET", export+"?format=xml", 400, nil)
	do(admin, "GET", export+"?limit=10001", 400, nil)
}

func TestMCP_AuthEvents(t *testing.T) {
	agent := func(req *v2pb.RpcRequest) *v2pb.RpcResponse {
		if pc := req.GetPluginCall(); pc != nil {
			return &v2pb.RpcResponse{Payload: &v2pb.RpcResponse_PluginCall{PluginCall: loginsAgent(4)(pc)}}
		}
		return echoAgent(req)
	}
	for _, allow := range []bool{false, true} {
		e := setupMCP(t, mcpserver.Options{AllowActions: true, AllowSecretValues: allow}, agent, nil)
		recordActivity(t, e.fixture.DB)
		cs := e.connect(t, e.fixture.Token)
		host := map[string]any{"host": e.fixture.HostID(t)}
		var done operations.AuthEventsRefreshed
		if res := call(t, cs, "refresh_auth_events", host, &done); res.IsError || done.NewEvents != 5 {
			t.Fatalf("refresh: %s", toolText(res))
		}
		for _, name := range []string{"list_auth_events", "get_auth_events_summary", "search_auth_events"} {
			args := host
			if name == "search_auth_events" {
				args = map[string]any{"project": e.fixture.ProjectID, "kind": "login_failed"}
			}
			res := call(t, cs, name, args, nil)
			if text := toolText(res); res.IsError || strings.Contains(text, "hunter2") != allow || strings.Contains(text, `"names_hidden_by_mcp":true`) == allow {
				t.Errorf("%s, secret values %v: %s", name, allow, text)
			}
		}
		var found operations.AuthEventSearchResult
		call(t, cs, "search_auth_events", map[string]any{"project": e.fixture.ProjectID, "user": "hunter2"}, &found)
		if (len(found.Events) == 2) != allow || len(found.Events) != 0 && !allow {
			t.Errorf("secret values %v: a search for the name found %d", allow, len(found.Events))
		}
		activityRow(t, e.fixture.DB, "inventory.auth.refresh", storage.OutcomeSuccess, `"new_events":5`)
		activityRow(t, e.fixture.DB, "inventory.auth.search", storage.OutcomeSuccess, `"user_query":true`)
	}
}
