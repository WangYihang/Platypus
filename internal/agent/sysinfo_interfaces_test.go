package agent

import "testing"

// The loopback of Windows has the MTU -1.
func TestNetworkInterfaces_MTU(t *testing.T) {
	for _, i := range networkInterfaces() {
		if i.Mtu > 1<<20 {
			t.Errorf("%s: MTU %d", i.Name, i.Mtu)
		}
	}
}
