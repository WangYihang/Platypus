package storage

import (
	"testing"
	"time"

	"github.com/WangYihang/Platypus/internal/storage/pgtest"
)

// The suite runs on SQLite, then again on PostgreSQL when a server is
// available (see pgtest).
func TestMain(m *testing.M) {
	StuckForTest, RefuseNestedForTest = 10*time.Second, true
	pgtest.Main(m)
}
