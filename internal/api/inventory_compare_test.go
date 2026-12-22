package api

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/user"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

func TestREST_CompareHosts(t *testing.T) {
	_, db := hostsTestSetup(t)
	ctx := context.Background()
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	viewer := seedUserForAPITest(t, db, "viewer", user.RoleViewer)
	proj := seedProjectForAPITest(t, db, "prod", admin)
	if err := db.Projects().AddMember(ctx, proj.ID, viewer.ID, user.RoleViewer); err != nil {
		t.Fatal(err)
	}
	a, b := seedHostForSecurityTest(t, db, proj, "=alpha"), seedHostForSecurityTest(t, db, proj, "beta")
	if _, err := db.ExecContext(ctx, `UPDATE hosts SET agent_id = ? WHERE id = ?`, "agent-a", a.ID); err != nil {
		t.Fatal(err)
	}
	h := NewHostsHandler(db).WithAgentLinks(fakePluginAgent(t, "agent-a", func(*v2pb.PluginCallRequest) *v2pb.PluginCallResponse {
		return &v2pb.PluginCallResponse{Payload: []byte(`{"backend":"apt","packages":[{"name":"bash","version":"5.2"}]}`)}
	}))
	r := hostsRouterWithHandler(t, db, h)
	base := "/api/v1/projects/" + proj.ID + "/inventory/compare"
	do := func(who *user.User, method, path string, body any, want int) (string, http.Header) {
		t.Helper()
		w := probeReqWithPath(r, method, base+path, mintSessionForTest(t, db, who), body)
		if w.Code != want {
			t.Fatalf("%s %s: %d %s; want %d", method, path, w.Code, w.Body, want)
		}
		return w.Body.String(), w.Header()
	}
	hosts := url.Values{"host": {a.ID, b.ID}}.Encode()

	read := readHostListsBody{Section: "packages", HostIDs: []string{a.ID, b.ID}}
	do(viewer, "POST", "/read", read, 403)
	do(admin, "POST", "/read", "x", 400)
	raw, _ := do(admin, "POST", "/read", read, 200)
	var done operations.HostListsRead
	if err := json.Unmarshal([]byte(raw), &done); err != nil || done.Hosts[0].Error != "" || done.Hosts[1].Error == "" {
		t.Fatalf("read: %s", raw)
	}

	do(viewer, "GET", "?section=packages&"+hosts, nil, 403)
	do(viewer, "GET", "?section=facts&host="+a.ID, nil, 400)
	do(viewer, "GET", "?section=tags&"+hosts, nil, 200)
	raw, _ = do(admin, "GET", "?section=packages&status=unknown&status=same&q=BAS&"+hosts, nil, 200)
	var res operations.Comparison
	if err := json.Unmarshal([]byte(raw), &res); err != nil || len(res.Rows) != 1 || res.Rows[0].Status != "unknown" || res.Hosts[1].Collected {
		t.Fatalf("compare: %s", raw)
	}

	do(admin, "GET", "/export?format=x&section=packages&"+hosts, nil, 400)
	raw, head := do(admin, "GET", "/export?section=packages&"+hosts, nil, 200)
	rows, err := csv.NewReader(strings.NewReader(raw)).ReadAll()
	if err != nil || len(rows) != 3 || head.Get("X-Inventory-Truncated") != "false" || !strings.Contains(head.Get("Content-Disposition"), "compare-packages") {
		t.Fatalf("export: %s, %v", raw, head)
	}
	// Host names come from the hosts, too.
	if rows[0][4] != "'=alpha ("+a.ID+")" || rows[1][5] != "(no data)" || strings.Join(rows[2], "|") != "||bash|unknown|5.2|(not known)" {
		t.Errorf("rows = %q", rows)
	}
}
