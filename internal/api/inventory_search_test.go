package api

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/operations"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

func TestInventorySearchAndExportRoutes(t *testing.T) {
	r, db := hostsTestSetup(t)
	ctx := context.Background()
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	proj := seedProjectForAPITest(t, db, "prod", admin)
	alpha := seedHostForSecurityTest(t, db, proj, "alpha")
	beta := seedHostForSecurityTest(t, db, proj, "beta")
	tok := mintBearerForUserID(t, db, admin.ID, user.RoleAdmin)
	for _, h := range []*storage.Host{alpha, beta} {
		if err := db.EnvSnapshots().Save(ctx, &storage.EnvSnapshot{
			HostID: h.ID, ProjectID: proj.ID, CollectedAtUnix: 1000, UpdatedAtUnix: 1000,
			Payload: []byte(`{"processes":[{"pid":7,"name":"app","environment":{"DB_HOST":"db.internal","LANG":"C"}}],"files":[]}`),
		}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.CommandHistory().UpsertEntries(ctx, beta.ID, proj.ID, []*storage.CommandHistoryEntry{
		{Username: "root", Shell: "bash", SourcePath: "/root/.bash_history", LineNo: 3, OccurredAtUnix: 1700000000, Command: "=HYPERLINK(\"x\")"},
		{Username: "root", Shell: "bash", SourcePath: "/root/.bash_history", EntryIndex: 1, LineNo: 4, Command: "uptime"},
	}, 500); err != nil {
		t.Fatal(err)
	}
	base := "/api/v1/projects/" + proj.ID + "/inventory"

	w := probeReqWithPath(r, "GET", base+"/env/search?name=db_&host="+beta.ID, tok, nil)
	var env operations.EnvSearchResult
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &env) != nil {
		t.Fatalf("env search: %d %s", w.Code, w.Body.String())
	}
	if len(env.Matches) != 1 || env.Matches[0].HostID != beta.ID || env.Matches[0].Value != "db.internal" {
		t.Fatalf("env search matches: %+v", env)
	}

	// Its pages follow next_cursor and end without one.
	var hosts []string
	for cursor, pages := "", 0; pages == 0 || cursor != ""; pages++ {
		w = probeReqWithPath(r, "GET", base+"/env/search?name=db_&limit=1&cursor="+cursor, tok, nil)
		env = operations.EnvSearchResult{}
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &env) != nil || len(env.Matches) != 1 || pages > 2 {
			t.Fatalf("env page %d: %d %s", pages, w.Code, w.Body.String())
		}
		hosts, cursor = append(hosts, env.Matches[0].HostID), env.NextCursor
	}
	if len(hosts) != 2 || hosts[0] == hosts[1] {
		t.Fatalf("env pages: %v", hosts)
	}

	w = probeReqWithPath(r, "GET", base+"/command-history/search?q=uptime", tok, nil)
	var hist operations.HistorySearchResult
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &hist) != nil {
		t.Fatalf("history search: %d %s", w.Code, w.Body.String())
	}
	if hist.Total != 1 || hist.Entries[0].Hostname != beta.Hostname {
		t.Fatalf("history search: %+v", hist)
	}

	w = probeReqWithPath(r, "GET", base+"/command-history/export", tok, nil)
	if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/csv") ||
		!strings.Contains(w.Header().Get("Content-Disposition"), "attachment;") {
		t.Fatalf("csv export: %d %v", w.Code, w.Header())
	}
	rows, err := csv.NewReader(strings.NewReader(w.Body.String())).ReadAll()
	if err != nil || len(rows) != 3 || rows[0][9] != "command" {
		t.Fatalf("csv rows: %v %v", rows, err)
	}
	if rows[1][9] != `'=HYPERLINK("x")` || rows[1][6] != "2023-11-14T22:13:20Z" {
		t.Fatalf("csv formula cell not neutralised: %q", rows[1])
	}

	w = probeReqWithPath(r, "GET", base+"/env/export?format=json&limit=1", tok, nil)
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &env) != nil || len(env.Matches) != 1 ||
		!env.Truncated || w.Header().Get("X-Inventory-Truncated") != "true" {
		t.Fatalf("json export: %d %s", w.Code, w.Body.String())
	}
	if w = probeReqWithPath(r, "GET", base+"/env/export?format=xml", tok, nil); w.Code != http.StatusBadRequest {
		t.Fatalf("bad format: %d", w.Code)
	}
	if w = probeReqWithPath(r, "GET", base+"/env/search?source=disk", tok, nil); w.Code != http.StatusBadRequest {
		t.Fatalf("bad source: %d", w.Code)
	}
}
