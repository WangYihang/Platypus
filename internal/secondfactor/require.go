package secondfactor

import (
	"slices"
	"strings"

	"github.com/WangYihang/Platypus/internal/user"
)

// Whom the setting auth.require_second_factor asks for a second factor.
const (
	RequireNobody         = "nobody"
	RequireAdministrators = "administrators"
	RequireEverybody      = "everybody"
)

// RequiredOf reports whether require asks it of a user with this role on the
// server and its permissions.
func RequiredOf(require string, role user.Role, permissions []string) bool {
	switch require {
	case RequireEverybody:
		return true
	case RequireAdministrators:
		return role == user.RoleAdmin || slices.ContainsFunc(permissions, func(p string) bool {
			return strings.HasPrefix(p, "admin:")
		})
	}
	return false
}
