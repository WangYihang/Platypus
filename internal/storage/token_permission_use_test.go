package storage_test

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

func TestPermissionUses(t *testing.T) {
	t.Parallel()
	db := newAuthDB(t)
	ctx := context.Background()
	owner := seedUser(t, db, "owner", user.RoleAdmin)
	now := time.Now().UTC()
	for _, id := range []string{"a", "b"} {
		if err := db.AuthTokens().CreatePAT(ctx, &storage.PAT{TokenID: id, SecretHash: []byte("x"), UserID: owner.ID, Name: id, Scopes: []string{"hosts:read"}, Projects: storage.TokenProjects{All: true}, CreatedAt: now, ExpiresAt: now.Add(time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}
	uses := db.PermissionUses()
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for range 50 {
				uses.Refused("a", "hosts:exec")
				uses.Used("a", "hosts:read")
				uses.Used("deleted", "hosts:read")
				if err := uses.Flush(ctx); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	list, err := uses.List(ctx, "a")
	if err != nil || len(list) != 2 {
		t.Fatalf("%v, %v", list, err)
	}
	exec, read := list[0], list[1]
	if exec.Permission != "hosts:exec" || exec.Refused != 200 || !exec.UsedAt.IsZero() || time.Since(exec.RefusedAt) > time.Minute {
		t.Errorf("%+v", exec)
	}
	if read.Permission != "hosts:read" || read.Refused != 0 || !read.RefusedAt.IsZero() || time.Since(read.UsedAt) > time.Minute {
		t.Errorf("%+v", read)
	}
	if list, err := uses.List(ctx, "b"); err != nil || len(list) != 0 {
		t.Errorf("of the other token: %v, %v", list, err)
	}

	// What could not be written stays for the next time.
	gone, cancel := context.WithCancel(ctx)
	cancel()
	uses.Refused("b", "hosts:exec")
	if uses.Flush(gone) == nil {
		t.Error("wrote with a context that is done")
	}
	uses.Refused("b", "hosts:exec")
	if list, err := uses.List(ctx, "b"); err != nil || len(list) != 1 || list[0].Refused != 2 {
		t.Errorf("after an error: %v, %v", list, err)
	}

	// The migration that Since asks for is the one of the table.
	if since, err := uses.Since(ctx); err != nil || since.IsZero() || time.Since(since) > 24*time.Hour || since.After(time.Now().Add(time.Second)) {
		t.Errorf("since %v, %v", since, err)
	}
	if _, err := os.Stat("migrations/000119_token_permission_use.sql"); err != nil {
		t.Errorf("change permissionUseMigration, too: %v", err)
	}
}
