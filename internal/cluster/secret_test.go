package cluster

import (
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/core"
)

// TestNewRefusesShortSecret: a replica does not start its channel with
// an empty or short secret, whatever the caller validated.
func TestNewRefusesShortSecret(t *testing.T) {
	for _, s := range []string{"", "0123456789abcdef", strings.Repeat("s", MinSecret-1)} {
		_, err := New(nil, core.NewAgentLinkService(), LocalBus{}, Config{
			ReplicaID: "r", Listen: "127.0.0.1:0", Advertise: "127.0.0.1:1", Secret: []byte(s),
		})
		if err == nil || !strings.Contains(err.Error(), "secret") {
			t.Errorf("secret of %d bytes: err = %v, want refused", len(s), err)
		}
	}
}
