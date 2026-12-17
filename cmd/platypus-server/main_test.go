package main

import (
	"os"
	"testing"

	"github.com/WangYihang/Platypus/internal/objstore/objstoretest"
	"github.com/WangYihang/Platypus/internal/storage/pgtest"
)

// TestMain removes the MinIO and PostgreSQL containers the S3 and
// migrate-to-postgres tests may start.
func TestMain(m *testing.M) {
	code := m.Run()
	objstoretest.Cleanup()
	pgtest.Cleanup()
	os.Exit(code)
}
