//go:build !linux

package neighbours

import (
	"errors"
	"strings"
)

// Only Linux is read (#490). The server does not ask others.
func table() ([]neighbour, error) { return nil, errors.New("neighbours: not supported on this system") }

func gateways() map[string]bool { return nil }

func onDefaultRoute(string) bool { return false }

// onCard goes by names: it is for the host's own addresses, where one too many
// does no harm.
func onCard(name string) bool {
	return !strings.HasPrefix(name, "vEthernet") && !strings.HasPrefix(name, "bridge") && !strings.HasPrefix(name, "utun")
}
