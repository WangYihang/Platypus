package storage

import (
	"context"
	"testing"
)

func TestHolding(t *testing.T) {
	db := openTestDB(t, ":memory:")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	held := func(want bool, when string) {
		t.Helper()
		if got := db.Pool.held.holds(); got != want {
			t.Errorf("%s: holds = %v", when, got)
		}
	}
	held(false, "at first")
	for _, end := range []string{"commit", "rollback"} {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		held(true, "in a transaction")
		other := make(chan bool)
		go func() { other <- db.Pool.held.holds() }()
		if <-other {
			t.Error("another goroutine holds it")
		}
		if end == "commit" {
			err = tx.Commit()
		} else {
			err = tx.Rollback()
		}
		if err != nil {
			t.Fatal(err)
		}
		held(false, "after "+end)
	}
	if _, err := db.BeginTx(ctx, nil); err != nil {
		t.Fatal(err)
	}
	cancel()
	held(false, "after its context")
}
