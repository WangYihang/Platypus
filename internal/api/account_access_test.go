package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/optoken"
	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// The answer is the authorizer's for each permission: the project role
// where it applies, the global role for the server, within a token's
// scopes.
func TestAccountAccess(t *testing.T) {
	onEachBackend(t, func(t *testing.T, db *storage.DB) {
		ctx := context.Background()
		root := seedUserForAPITest(t, db, "root", user.RoleAdmin)
		p := seedProjectForAPITest(t, db, "p", root)
		other := seedProjectForAPITest(t, db, "other", root)
		now := time.Now().UTC()
		if err := db.Roles().Create(ctx, &storage.Role{Slug: "shell", Name: "Shell", IsProject: true, CreatedAt: now, UpdatedAt: now},
			[]string{"projects:read", "hosts:read", "hosts:exec"}); err != nil {
			t.Fatal(err)
		}
		member := func(name string, role user.Role) *user.User {
			u := seedUserForAPITest(t, db, name, user.RoleViewer)
			if err := db.Projects().AddMember(ctx, p.ID, u.ID, role); err != nil {
				t.Fatal(err)
			}
			return u
		}
		lead := member("lead", user.RoleAdmin)
		shell := member("shell", "shell")

		verifier := NewTokenVerifier(db, optoken.NewCache(64, 30*time.Second))
		r := gin.New()
		RegisterV1AccountPATRoutes(r, NewAccountPATHandler(db, verifier), NewRBAC(db, verifier))
		srv := httptest.NewServer(r)
		t.Cleanup(srv.Close)

		for name, tc := range map[string]struct {
			token, project string
			held, not      []string
		}{
			"global admin":           {mintSessionForTest(t, db, root), p.ID, []string{"hosts:exec", "files:delete", "admin:users", "projects:create"}, nil},
			"global admin, server":   {mintSessionForTest(t, db, root), "", []string{"admin:users", "activity:read"}, []string{"hosts:exec"}},
			"global admin, no such":  {mintSessionForTest(t, db, root), "nope", []string{"admin:users"}, []string{"hosts:exec"}},
			"a token, server":        {mintPATForTest(t, db, root, []string{"hosts:read"}), "", nil, []string{"activity:read"}},
			"project admin, server":  {mintSessionForTest(t, db, lead), "", nil, []string{"activity:read"}},
			"project admin":          {mintSessionForTest(t, db, lead), p.ID, []string{"projects:settings", "files:delete"}, []string{"projects:delete", "admin:users"}},
			"project admin, another": {mintSessionForTest(t, db, lead), other.ID, nil, []string{"hosts:read", "projects:settings"}},
			"custom role":            {mintSessionForTest(t, db, shell), p.ID, []string{"hosts:exec"}, []string{"files:delete", "files:write"}},
			"scoped token":           {mintPATForTest(t, db, root, []string{"hosts:read"}), p.ID, []string{"hosts:read"}, []string{"hosts:exec", "admin:users"}},
		} {
			held := heldPermissions(t, srv.URL, tc.token, tc.project)
			for _, perm := range tc.held {
				if !slices.Contains(held, perm) {
					t.Errorf("%s: %s is not held", name, perm)
				}
			}
			for _, perm := range tc.not {
				if slices.Contains(held, perm) {
					t.Errorf("%s: %s is held", name, perm)
				}
			}
		}
	})
}

func heldPermissions(t *testing.T, url, token, project string) []string {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url+"/api/v1/account/access?project="+project, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	var out struct {
		Permissions []permissionAccess `json:"permissions"`
	}
	if err := json.Unmarshal(body, &out); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d, %v: %s", resp.StatusCode, err, body)
	}
	var held []string
	for _, p := range out.Permissions {
		if p.Description == "" {
			t.Errorf("%s has no description", p.Slug)
		}
		if p.Held {
			held = append(held, p.Slug)
		}
	}
	return held
}
