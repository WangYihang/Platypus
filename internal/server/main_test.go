package server

import (
	"os"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"github.com/WangYihang/Platypus/internal/cryptobox"
	"github.com/WangYihang/Platypus/internal/objstore/objstoretest"
	"github.com/WangYihang/Platypus/internal/user"
)

// TestMain hashes passwords at bcrypt's minimum cost (internal/user tests
// the real one) and sets a key encryption key.
func TestMain(m *testing.M) {
	user.PasswordHashCost = bcrypt.MinCost
	_ = os.Setenv(cryptobox.EnvVar, strings.Repeat("7e", 32))
	objstoretest.Main(m)
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
