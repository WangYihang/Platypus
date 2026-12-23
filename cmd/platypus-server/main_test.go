package main

import (
	"os"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"github.com/WangYihang/Platypus/internal/cryptobox"
	"github.com/WangYihang/Platypus/internal/objstore/objstoretest"
	"github.com/WangYihang/Platypus/internal/storage/pgtest"
	"github.com/WangYihang/Platypus/internal/user"
)

// TestMain hashes passwords at bcrypt's minimum cost (internal/user tests
// the real one), sets one key encryption key, as parallel tests cannot each
// set their own, and removes the MinIO and PostgreSQL containers the S3 and
// migrate-to-postgres tests may start.
func TestMain(m *testing.M) {
	user.PasswordHashCost = bcrypt.MinCost
	_ = os.Setenv(cryptobox.EnvVar, strings.Repeat("7e", 32))
	code := m.Run()
	objstoretest.Cleanup()
	pgtest.Cleanup()
	os.Exit(code)
}
