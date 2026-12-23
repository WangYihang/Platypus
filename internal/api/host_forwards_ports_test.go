package api

import (
	"testing"

	"github.com/WangYihang/Platypus/internal/plugincompat"
	"github.com/WangYihang/Platypus/internal/storage"
)

func TestHostSaysWhetherItsAgentForwardsPorts(t *testing.T) {
	h := &storage.Host{}
	if toHostResponse(h).ForwardsPorts {
		t.Error("an agent that announced nothing forwards ports")
	}
	h.AgentSupport = &plugincompat.Advertisement{Features: []string{plugincompat.FeatureTCPConnect}}
	if !toHostResponse(h).ForwardsPorts {
		t.Error("an agent that announced it does not forward ports")
	}
}
