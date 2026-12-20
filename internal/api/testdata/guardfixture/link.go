package guardfixture

import "github.com/WangYihang/Platypus/internal/core"

// AgentLink reaches an agent directly.
func AgentLink(svc *core.AgentLinkService) {
	_, _ = svc.Get("a")
}
