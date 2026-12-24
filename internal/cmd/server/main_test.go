package server

import (
	"os"
	"testing"

	"github.com/WangYihang/Platypus/internal/objstore/objstoretest"
	"github.com/WangYihang/Platypus/internal/storage/pgtest"
)

// TestMain removes the containers that the tests of the migrations start.
func TestMain(m *testing.M) {
	code := m.Run()
	objstoretest.Cleanup()
	pgtest.Cleanup()
	os.Exit(code)
}
