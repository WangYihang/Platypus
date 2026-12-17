package storage

import (
	"testing"

	"github.com/WangYihang/Platypus/internal/storage/pgtest"
)

// The suite runs on SQLite, then again on PostgreSQL when a server is
// available (see pgtest).
func TestMain(m *testing.M) { pgtest.Main(m) }
