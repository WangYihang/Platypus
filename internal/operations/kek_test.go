package operations

import (
	"os"
	"strings"

	"github.com/WangYihang/Platypus/internal/cryptobox"
)

// A server always has a key-encryption key, and bulk tasks are stored
// sealed with it (#533). Tests that need none unset it with t.Setenv.
func init() {
	if os.Getenv(cryptobox.EnvVar) == "" {
		_ = os.Setenv(cryptobox.EnvVar, strings.Repeat("5a", 32))
	}
}
