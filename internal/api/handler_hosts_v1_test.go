package api

import (
	"context"
	"encoding/json"
	"net/http"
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
