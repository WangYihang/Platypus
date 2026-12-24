package api

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// activitiesTestSetup stands up a minimal router that exercises both the
// project-scoped and global activity endpoints, plus a token issuer so we
// can mint Bearer tokens for the RBAC middleware.
func activitiesTestSetup(t *testing.T) (*gin.Engine, *storage.DB, string, string) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	cache := optoken.NewCache(64, 30*time.Second)
	verifier := NewTokenVerifier(db, cache)

	// Admin user + one project, so the project-scoped route resolves.
	ctx := context.Background()
	adminID := uuid.NewString()
	if err := db.Users().Create(ctx, &user.User{
		ID: adminID, Username: "admin", PasswordHash: "x", Role: user.RoleAdmin,
	}); err != nil {
		t.Fatalf("Users.Create: %v", err)
	}
	projectID := uuid.NewString()
	if err := db.Projects().Create(ctx, &storage.Project{
		ID: projectID, Name: "P1", Slug: "p1", CreatedBy: adminID,
	}); err != nil {
		t.Fatalf("Projects.Create: %v", err)
	}

	rbac := NewRBAC(db, verifier)
	h := NewActivitiesHandler(db)
	r := gin.New()
	RegisterV1ActivitiesRoutes(r, h, rbac)
	return r, db, adminID, projectID
}

// TestActivities_ListProject exercises the happy path of the project-scoped
// list endpoint: the handler surfaces seeded rows, newest first.
func TestActivities_ListProject(t *testing.T) {
	r, db, adminID, pid := activitiesTestSetup(t)
	ctx := context.Background()

	now := time.Now().UTC()
	for i, act := range []string{"command.exec", "file.read", "tunnel.create"} {
		if err := db.Activities().Record(ctx, &storage.Activity{
			At:        now.Add(time.Duration(i) * time.Second),
			ProjectID: &pid,
			ActorType: storage.ActorTypeUser,
			ActorUser: adminID,
			Category:  "test",
			Action:    act,
			Outcome:   storage.OutcomeSuccess,
		}); err != nil {
			t.Fatalf("Record: %v", err)
		}
	}

	token := mintBearerForUserID(t, db, adminID, user.RoleAdmin)

	w := probeReqWithPath(r, "GET", "/api/v1/projects/"+pid+"/activities", token, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("List status=%d body=%s", w.Code, w.Body.String())
	}
	var resp listActivitiesResponse
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(resp.Items) != 3 {
		t.Fatalf("items=%d; want 3", len(resp.Items))
	}
	if resp.Items[0].Action != "tunnel.create" {
		t.Fatalf("newest item action=%q; want tunnel.create", resp.Items[0].Action)
	}
}

// RBAC: a caller without a project membership and without global-admin is
// 403'd on the project-scoped endpoint.
func TestActivities_ListProject_DeniesNonMember(t *testing.T) {
	r, db, _, pid := activitiesTestSetup(t)
	ctx := context.Background()

	viewerID := uuid.NewString()
	if err := db.Users().Create(ctx, &user.User{
		ID: viewerID, Username: "viewer", PasswordHash: "x", Role: user.RoleViewer,
	}); err != nil {
		t.Fatalf("Users.Create: %v", err)
	}
	token := mintBearerForUserID(t, db, viewerID, user.RoleViewer)

	w := probeReqWithPath(r, "GET", "/api/v1/projects/"+pid+"/activities", token, nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("status=%d; want 403 body=%s", w.Code, w.Body.String())
	}
}

// TestActivities_ListProject_SourceFilter covers the source/actor_type
// segment that powers the activities page: ?source=human surfaces user
// + api_token rows; ?source=agent surfaces agent rows only; the
// explicit ?actor_type= override hits the raw column. Catches drift
// between expandSourceAlias and the storage filter.
func TestActivities_ListProject_SourceFilter(t *testing.T) {
	r, db, adminID, pid := activitiesTestSetup(t)
	ctx := context.Background()

	rows := []struct {
		actorType string
		actor     string
		action    string
	}{
		{storage.ActorTypeUser, adminID, "file.delete"},
		{storage.ActorTypeAPIToken, "tok-1", "command.exec"},
		{storage.ActorTypeAgent, "agent-1", "session.start"},
		{storage.ActorTypeSystem, "", "server.start"},
	}
	for i, r := range rows {
		if err := db.Activities().Record(ctx, &storage.Activity{
			At:        time.Now().UTC().Add(time.Duration(i) * time.Second),
			ProjectID: &pid,
			ActorType: r.actorType,
			ActorUser: r.actor,
			Category:  storage.CategoryCommand,
			Action:    r.action,
			Outcome:   storage.OutcomeSuccess,
		}); err != nil {
			t.Fatalf("Record: %v", err)
		}
	}

	token := mintBearerForUserID(t, db, adminID, user.RoleAdmin)

	cases := []struct {
		name  string
		query string
		want  int
	}{
		{"source=human", "?source=human", 2},
		{"source=agent", "?source=agent", 1},
		{"source=system", "?source=system", 1},
		{"actor_type=user", "?actor_type=user", 1},
		{"actor_type=user,agent", "?actor_type=user,agent", 2},
		{"unknown source falls through to all", "?source=mystery", 4},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := probeReqWithPath(r, "GET", "/api/v1/projects/"+pid+"/activities"+tc.query, token, nil)
			if w.Code != http.StatusOK {
				t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
			}
			var resp listActivitiesResponse
			if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if len(resp.Items) != tc.want {
				t.Fatalf("items=%d; want %d (rows=%+v)", len(resp.Items), tc.want, resp.Items)
			}
		})
	}
}

// actor_name is a field of the JSON rows and the last column of the CSV,
// so what read the older columns by position still does.
func TestActivities_ActorName(t *testing.T) {
	r, db, adminID, pid := activitiesTestSetup(t)
	if err := db.Activities().Record(context.Background(), &storage.Activity{
		At: time.Now().UTC(), ProjectID: &pid, ActorType: storage.ActorTypeUser, ActorUser: adminID,
		Category: "test", Action: "file.read", Outcome: storage.OutcomeSuccess,
	}); err != nil {
		t.Fatal(err)
	}
	token := mintBearerForUserID(t, db, adminID, user.RoleAdmin)
	base := "/api/v1/projects/" + pid + "/activities"

	w := probeReqWithPath(r, "GET", base+"?actor=admin", token, nil)
	var resp listActivitiesResponse
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil || len(resp.Items) != 1 {
		t.Fatalf("list: %v, %d rows", err, len(resp.Items))
	}
	if it := resp.Items[0]; it.ActorName != "admin" || it.ActorUser != adminID {
		t.Errorf("actor = %q (%q)", it.ActorName, it.ActorUser)
	}

	w = probeReqWithPath(r, "GET", base+"/export?format=csv&actor=admin&action=file.read", token, nil)
	rows, err := csv.NewReader(w.Body).ReadAll()
	if err != nil || len(rows) != 2 {
		t.Fatalf("csv: %v, %v", rows, err)
	}
	last := slices.Index(rows[0], "actor_name")
	if rows[0][last-1] != "last_at" || rows[1][last] != "admin" || rows[1][4] != adminID {
		t.Errorf("csv = %v", rows)
	}
}

func TestActivities_ExportQuotesFormulas(t *testing.T) {
	r, db, adminID, pid := activitiesTestSetup(t)
	if err := db.Activities().Record(context.Background(), &storage.Activity{
		At: time.Now().UTC(), ProjectID: &pid, ActorType: storage.ActorTypeUser, ActorUser: adminID, ActorUA: "@SUM(1)",
		Category: "test", Action: "csv.cells", TargetLabel: `=HYPERLINK("x")`, Outcome: storage.OutcomeError, Error: "-1", FullCommand: "=1+1",
	}); err != nil {
		t.Fatal(err)
	}
	w := probeReqWithPath(r, "GET", "/api/v1/projects/"+pid+"/activities/export?format=csv&action=csv.cells",
		mintBearerForUserID(t, db, adminID, user.RoleAdmin), nil)
	rows, err := csv.NewReader(w.Body).ReadAll()
	if err != nil || len(rows) != 2 {
		t.Fatalf("csv: %v, %v", rows, err)
	}
	for col, want := range map[string]string{"actor_ua": "'@SUM(1)", "target_label": `'=HYPERLINK("x")`, "error": "'-1", "full_command": "'=1+1"} {
		if got := rows[1][slices.Index(rows[0], col)]; got != want {
			t.Errorf("%s = %q, want %q", col, got, want)
		}
	}
}
