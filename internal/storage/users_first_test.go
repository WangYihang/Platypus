package storage_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage"
	"github.com/WangYihang/Platypus/internal/user"
)

// TestCreateFirst_ConcurrentOnlyOneWins: concurrent first-admin
// creations (concurrent bootstraps) create exactly one user; the rest
// get ErrUsersExist. Runs on SQLite and, through pgtest, PostgreSQL.
func TestCreateFirst_ConcurrentOnlyOneWins(t *testing.T) {
	db := newTestDBFile(t)
	ctx := context.Background()
	const n = 16
	var (
		wg      sync.WaitGroup
		start   = make(chan struct{})
		mu      sync.Mutex
		won     int
		refused int
		other   []error
	)
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			err := db.Users().CreateFirst(ctx, &user.User{
				ID: fmt.Sprintf("u-%d", i), Username: fmt.Sprintf("admin%d", i),
				PasswordHash: "x", Role: user.RoleAdmin, CreatedAt: time.Now().UTC(),
			})
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				won++
			case errors.Is(err, storage.ErrUsersExist):
				refused++
			default:
				other = append(other, err)
			}
		}()
	}
	close(start)
	wg.Wait()
	if won != 1 || refused != n-1 || len(other) != 0 {
		t.Fatalf("won=%d refused=%d errors=%v; want 1 winner, %d refused", won, refused, other, n-1)
	}
	if c, err := db.Users().Count(ctx); err != nil || c != 1 {
		t.Fatalf("users = %d (%v), want 1", c, err)
	}
}

// TestCreateFirst_RefusedOnceAUserExists: the system user does not
// count; any human user does.
func TestCreateFirst_RefusedOnceAUserExists(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	first := &user.User{ID: "u-1", Username: "first", PasswordHash: "x", Role: user.RoleAdmin, CreatedAt: time.Now().UTC()}
	if err := db.Users().CreateFirst(ctx, first); err != nil {
		t.Fatalf("first: %v", err)
	}
	second := &user.User{ID: "u-2", Username: "second", PasswordHash: "x", Role: user.RoleAdmin, CreatedAt: time.Now().UTC()}
	if err := db.Users().CreateFirst(ctx, second); !errors.Is(err, storage.ErrUsersExist) {
		t.Fatalf("second: err = %v, want ErrUsersExist", err)
	}
	if _, err := db.Users().GetByID(ctx, "u-2"); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("second user exists: %v", err)
	}
}
