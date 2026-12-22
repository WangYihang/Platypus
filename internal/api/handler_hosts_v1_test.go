package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

func hostsTestSetup(t *testing.T) (*gin.Engine, *storage.DB) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	cache := optoken.NewCache(64, 30*time.Second)
	verifier := NewTokenVerifier(db, cache)
	rbac := NewRBAC(db, verifier)
	h := NewHostsHandler(db)

	r := gin.New()
	RegisterV1HostsRoutes(r, h, rbac)
	return r, db
}

func TestHosts_ListEmpty(t *testing.T) {
	r, db := hostsTestSetup(t)
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	proj := seedProjectForAPITest(t, db, "prod", admin)

	tok := mintBearerForUserID(t, db, admin.ID, user.RoleAdmin)
	w := probeReqWithPath(r, "GET", "/api/v1/projects/"+proj.ID+"/hosts", tok, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var resp struct {
		Hosts []hostResponse `json:"hosts"`
	}
	_ = json.NewDecoder(w.Body).Decode(&resp)
	if len(resp.Hosts) != 0 {
		t.Fatalf("empty list should return []; got %+v", resp.Hosts)
	}
}

func TestHosts_ListFiltersByProject(t *testing.T) {
	r, db := hostsTestSetup(t)
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	prod := seedProjectForAPITest(t, db, "prod", admin)
	stag := seedProjectForAPITest(t, db, "staging", admin)

	now := time.Now().UTC()
	ctx := context.Background()
	_, _ = db.Hosts().Upsert(ctx, &storage.HostIdentity{
		ProjectID: prod.ID, MachineID: "m-1", Fingerprint: "fp-1",
		Hostname: "alpha", OS: "linux", SeenAt: now,
	})
	_, _ = db.Hosts().Upsert(ctx, &storage.HostIdentity{
		ProjectID: stag.ID, MachineID: "m-2", Fingerprint: "fp-2",
		Hostname: "beta", OS: "linux", SeenAt: now,
	})

	tok := mintBearerForUserID(t, db, admin.ID, user.RoleAdmin)
	w := probeReqWithPath(r, "GET", "/api/v1/projects/"+prod.ID+"/hosts", tok, nil)
	var resp struct {
		Hosts []hostResponse `json:"hosts"`
	}
	_ = json.NewDecoder(w.Body).Decode(&resp)
	if len(resp.Hosts) != 1 || resp.Hosts[0].Hostname != "alpha" {
		t.Fatalf("hosts: %+v", resp.Hosts)
	}
}

// GET /hosts?tag=... keeps the hosts carrying every tag (#503), shows
// each host's tags, and gives each filter its own ETag.
func TestHosts_ListFiltersByTag(t *testing.T) {
	r, db := hostsTestSetup(t)
	ctx := context.Background()
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	proj := seedProjectForAPITest(t, db, "prod", admin)
	ids := map[string]string{}
	for _, name := range []string{"alpha", "beta", "gamma"} {
		h, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{
			ProjectID: proj.ID, MachineID: "m-" + name, Fingerprint: "fp-" + name,
			Hostname: name, OS: "linux", SeenAt: time.Now().UTC(),
		})
		if err != nil {
			t.Fatal(err)
		}
		ids[name] = h.ID
	}
	for _, tag := range []struct{ host, key, value string }{
		{"alpha", "env", "prod"}, {"alpha", "role", "dc"},
		{"beta", "env", "prod"}, {"gamma", "env", "dev"},
	} {
		if err := db.HostAnnotations().SetTag(ctx, ids[tag.host], proj.ID, tag.key, tag.value, admin.ID, 1); err != nil {
			t.Fatal(err)
		}
	}
	tok := mintBearerForUserID(t, db, admin.ID, user.RoleAdmin)
	list := func(query string) (int, []hostResponse, string) {
		t.Helper()
		w := probeReqWithPath(r, "GET", "/api/v1/projects/"+proj.ID+"/hosts"+query, tok, nil)
		var resp struct {
			Hosts []hostResponse `json:"hosts"`
		}
		_ = json.NewDecoder(w.Body).Decode(&resp)
		var names []string
		for _, h := range resp.Hosts {
			names = append(names, h.Hostname)
		}
		return w.Code, resp.Hosts, strings.Join(names, ",")
	}

	for _, c := range []struct{ query, want string }{
		{"", "alpha,beta,gamma"},
		{"?tag=env", "alpha,beta,gamma"},
		{"?tag=env=prod", "alpha,beta"},
		{"?tag=env=prod&tag=role", "alpha"},
		{"?tag=env=dev&tag=role", ""},
		{"?tag=env=PROD", ""},
		{"?tag=nope", ""},
	} {
		code, _, got := list(c.query)
		if code != http.StatusOK || got != c.want {
			t.Errorf("%q: status %d hosts %q; want %q", c.query, code, got, c.want)
		}
	}
	_, hosts, _ := list("?tag=role=dc")
	if len(hosts) != 1 || len(hosts[0].Tags) != 2 || hosts[0].Tags[0].Key != "env" || hosts[0].Tags[1].Key != "role" {
		t.Fatalf("alpha's tags = %+v", hosts)
	}
	if code, _, _ := list("?tag=bad%20key"); code != http.StatusBadRequest {
		t.Fatalf("invalid tag key: status %d; want 400", code)
	}

	etag := func(query string) string {
		return probeReqWithPath(r, "GET", "/api/v1/projects/"+proj.ID+"/hosts"+query, tok, nil).Header().Get("ETag")
	}
	if all, env := etag(""), etag("?tag=env"); all == "" || all == env {
		t.Fatalf("filtered and unfiltered ETags must differ: %q %q", all, env)
	}
}

// Sort, search and the filters of GET /hosts, the values of
// /hosts/filters, and POST /hosts/bulk/tags showing up in both.
func TestHosts_SortFilterAndBulkTag(t *testing.T) {
	r, db := hostsTestSetup(t)
	ctx := context.Background()
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	proj := seedProjectForAPITest(t, db, "prod", admin)
	var ids []string
	for i, name := range []string{"alpha", "beta", "gamma"} {
		ident := &storage.HostIdentity{
			ProjectID: proj.ID, MachineID: "m-" + name, Fingerprint: "fp-" + name, Hostname: name, OS: "linux",
			Platform: []string{"ubuntu", "debian", "ubuntu"}[i], NumCPU: []int{4, 16, 8}[i], MemTotalBytes: int64(i+1) << 30,
			MachineType: "vm", BuildVersion: "2.0", SeenAt: time.Now().UTC().Add(-time.Duration(i) * time.Hour),
			InitialApproval: storage.HostApprovalApproved,
		}
		if name == "gamma" {
			ident.InitialApproval = storage.HostApprovalPending
		}
		h, err := db.Hosts().Upsert(ctx, ident)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, h.ID)
	}
	tok := mintBearerForUserID(t, db, admin.ID, user.RoleAdmin)
	base := "/api/v1/projects/" + proj.ID + "/hosts"
	list := func(query string) (int, string, string) {
		t.Helper()
		w := probeReqWithPath(r, "GET", base+query, tok, nil)
		var resp hostListResponse
		_ = json.NewDecoder(w.Body).Decode(&resp)
		var names []string
		for _, h := range resp.Hosts {
			names = append(names, h.Hostname)
		}
		return w.Code, strings.Join(names, ","), resp.NextCursor
	}
	for _, c := range []struct{ query, want string }{
		{"?sort=cpu&desc=true", "beta,gamma,alpha"},
		{"?sort=os", "beta,alpha,gamma"},
		{"?sort=last_seen", "gamma,beta,alpha"},
		{"?q=ALP", "alpha"},
		{"?status=online&status=offline&sort=memory&desc=1", "beta,alpha"},
		{"?os=ubuntu&machine_type=vm&status=pending", "gamma"},
	} {
		if code, got, _ := list(c.query); code != http.StatusOK || got != c.want {
			t.Errorf("%s: status %d hosts %q; want %q", c.query, code, got, c.want)
		}
	}
	_, _, cursor := list("?sort=cpu&limit=1")
	if _, got, _ := list("?sort=cpu&limit=1&cursor=" + cursor); got != "gamma" {
		t.Errorf("second page by cpu: %q, want gamma", got)
	}
	for _, bad := range []string{"?sort=egress_ip", "?status=up", "?agent=new", "?sort=os&cursor=" + cursor} {
		if code, _, _ := list(bad); code != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", bad, code)
		}
	}

	filters := func() *httptest.ResponseRecorder { return probeReqWithPath(r, "GET", base+"/filters", tok, nil) }
	before := filters()
	if got := before.Body.String(); !strings.Contains(got, `{"status":[{"value":"offline","count":1},{"value":"online","count":1},{"value":"pending","count":1}],"os":[{"value":"debian","count":1},{"value":"ubuntu","count":1}]`) {
		t.Fatalf("filters = %s", got)
	}
	w := probeReqWithPath(r, "POST", base+"/bulk/tags", tok, map[string]any{"host_ids": ids[:2], "key": "env", "value": "prod"})
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"hosts":2,"changed":2}` {
		t.Fatalf("bulk tag: %d %s", w.Code, w.Body.String())
	}
	after := filters()
	if !strings.Contains(after.Body.String(), `"tag":[{"value":"env=prod","count":2}]`) || after.Header().Get("ETag") == before.Header().Get("ETag") {
		t.Fatalf("filters after bulk tag = %s", after.Body.String())
	}
	if w := probeReqWithPath(r, "POST", base+"/bulk/tags", tok, map[string]any{"host_ids": []string{ids[0], "nope"}, "key": "env", "remove": true}); w.Code != http.StatusNotFound {
		t.Fatalf("bulk tag of an unknown host: %d %s", w.Code, w.Body.String())
	}
}

// GET /hosts/by-tag leaves archived hosts out (#502): bulk actions
// select their targets from it, and an archived host has no agent.
func TestHosts_ByTagExcludesArchived(t *testing.T) {
	r, db := hostsTestSetup(t)
	ctx := context.Background()
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	proj := seedProjectForAPITest(t, db, "prod", admin)
	ids := map[string]string{}
	for _, name := range []string{"alpha", "beta"} {
		h, err := db.Hosts().Upsert(ctx, &storage.HostIdentity{
			ProjectID: proj.ID, MachineID: "m-" + name, Fingerprint: "fp-" + name,
			Hostname: name, OS: "linux", SeenAt: time.Now().UTC(),
		})
		if err != nil {
			t.Fatal(err)
		}
		ids[name] = h.ID
		if err := db.HostAnnotations().SetTag(ctx, h.ID, proj.ID, "env", "prod", admin.ID, 1); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Hosts().Archive(ctx, ids["beta"], admin.ID, "gone", time.Now()); err != nil {
		t.Fatal(err)
	}
	tok := mintBearerForUserID(t, db, admin.ID, user.RoleAdmin)
	w := probeReqWithPath(r, "GET", "/api/v1/projects/"+proj.ID+"/hosts/by-tag?key=env&value=prod", tok, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var resp struct {
		HostIDs []string `json:"host_ids"`
	}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.HostIDs) != 1 || resp.HostIDs[0] != ids["alpha"] {
		t.Fatalf("host_ids = %v; want only alpha %s", resp.HostIDs, ids["alpha"])
	}
}

func TestHosts_ViewerBlocked_NonMember(t *testing.T) {
	r, db := hostsTestSetup(t)
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	stranger := seedUserForAPITest(t, db, "stranger", user.RoleViewer)
	proj := seedProjectForAPITest(t, db, "prod", admin)

	tok := mintBearerForUserID(t, db, stranger.ID, user.RoleViewer)
	w := probeReqWithPath(r, "GET", "/api/v1/projects/"+proj.ID+"/hosts", tok, nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("status=%d; want 403", w.Code)
	}
}

func TestHosts_Get404(t *testing.T) {
	r, db := hostsTestSetup(t)
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	proj := seedProjectForAPITest(t, db, "prod", admin)

	tok := mintBearerForUserID(t, db, admin.ID, user.RoleAdmin)
	w := probeReqWithPath(r, "GET",
		"/api/v1/projects/"+proj.ID+"/hosts/missing-id", tok, nil)
	if w.Code != http.StatusNotFound {
		t.Fatalf("status=%d; want 404", w.Code)
	}
}

// A host in one project is not accessible via another project's URL.
func TestHosts_GetCrossProjectIsolated(t *testing.T) {
	r, db := hostsTestSetup(t)
	admin := seedUserForAPITest(t, db, "admin", user.RoleAdmin)
	prod := seedProjectForAPITest(t, db, "prod", admin)
	stag := seedProjectForAPITest(t, db, "staging", admin)

	now := time.Now().UTC()
	h, _ := db.Hosts().Upsert(context.Background(), &storage.HostIdentity{
		ProjectID: prod.ID, MachineID: "m-1", Fingerprint: "fp-1",
		Hostname: "alpha", OS: "linux", SeenAt: now,
	})
	tok := mintBearerForUserID(t, db, admin.ID, user.RoleAdmin)
	// GET stag/hosts/<prod_host_id> must 404.
	w := probeReqWithPath(r, "GET",
		"/api/v1/projects/"+stag.ID+"/hosts/"+h.ID, tok, nil)
	if w.Code != http.StatusNotFound {
		t.Fatalf("status=%d; want 404 (cross-project leak)", w.Code)
	}
}
