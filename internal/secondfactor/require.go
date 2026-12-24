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
		return Administrator(role, permissions)
	}
	return false
}

// Administrator reports whether a role on the server makes one.
func Administrator(role user.Role, permissions []string) bool {
	return role == user.RoleAdmin || slices.ContainsFunc(permissions, AdminPermission)
}

// AdminPermission reports whether a permission makes its holder an
// administrator.
func AdminPermission(p string) bool { return strings.HasPrefix(p, "admin:") }
