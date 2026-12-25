package plugin

import (
	"slices"
	"testing"
)

// That the others are refused is in as_user_integration_test.go.
func TestUserHostFuncs(t *testing.T) {
	have := HostFunctionNames()
	for _, name := range userHostFuncs {
		if !slices.Contains(have, name) {
			t.Errorf("no host function %s", name)
		}
	}
}
