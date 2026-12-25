package authz_test

import (
	"errors"
	"testing"

	"github.com/WangYihang/Platypus/internal/authz"
	"github.com/WangYihang/Platypus/internal/user"
)

// Whoever makes a principal of a token without SetToken gets a token that
// may do nothing.
func TestTokenWithoutLimitsIsRefused(t *testing.T) {
	az := authz.New(nil)
	p := &authz.Principal{UserID: "u", Role: user.RoleAdmin, Token: true}
	for name, res := range map[string]authz.Resource{
		"project": {ProjectID: "p"}, "server": {Server: true}, "all": {Global: true}, "nothing": {},
	} {
		for _, action := range []authz.Action{authz.HostsRead, authz.Authenticated, authz.AdminUsers} {
			if _, err := az.Authorize(t.Context(), p, action, res); !errors.Is(err, authz.ErrForbidden) {
				t.Errorf("%s on %s: %v", action, name, err)
			}
		}
	}
}
