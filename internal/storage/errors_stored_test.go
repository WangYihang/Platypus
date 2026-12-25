package storage_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/WangYihang/Platypus/internal/storage"
)

func TestNotStored(t *testing.T) {
	db := newTestDB(t)
	_, refused := db.ExecContext(t.Context(), `INSERT INTO sessions (id) VALUES ('s')`)
	if refused == nil || !storage.NotStored(fmt.Errorf("insert: %w", refused)) {
		t.Errorf("refused: %v", refused)
	}
	for _, err := range []error{nil, context.Canceled, context.DeadlineExceeded, fmt.Errorf("unexpected EOF")} {
		if storage.NotStored(err) {
			t.Errorf("%v is no answer", err)
		}
	}
}
