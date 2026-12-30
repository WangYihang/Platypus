package api

import (
	"testing"

	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
)

func TestHostSaysWhatItsAgentAnnounced(t *testing.T) {
	for feature, said := range map[string]func(hostResponse) bool{
		plugincompat.FeatureTCPConnect: func(h hostResponse) bool { return h.ForwardsPorts },
		plugincompat.FeatureSSH:        func(h hostResponse) bool { return h.ServesSSH },
		plugincompat.FeatureLookOnly:   func(h hostResponse) bool { return h.LookOnly },
	} {
		h := &storage.Host{}
		if said(toHostResponse(h)) {
			t.Errorf("an agent that announced nothing has %s", feature)
		}
		h.AgentSupport = &plugincompat.Advertisement{Features: []string{feature}}
		if !said(toHostResponse(h)) {
			t.Errorf("an agent that announced %s does not have it", feature)
		}
	}
}
