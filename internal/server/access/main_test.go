// Package access tests who may do what on the whole server: every route
// and MCP tool, with the engine that a server runs.
package access

import (
	"os"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"github.com/WangYihang/Platypus/internal/backup"
	"github.com/WangYihang/Platypus/internal/cryptobox"
	"github.com/WangYihang/Platypus/internal/storage/pgtest"
	"github.com/WangYihang/Platypus/internal/user"
)

// TestMain hashes passwords at bcrypt's minimum cost (internal/user tests
// the real one) and sets one key encryption key, as parallel tests cannot
// each set their own.
func TestMain(m *testing.M) {
	user.PasswordHashCost = bcrypt.MinCost
	backup.WorkFactor = 1
	_ = os.Setenv(cryptobox.EnvVar, strings.Repeat("7e", 32))
	pgtest.Main(m)
}
