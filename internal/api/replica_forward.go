package api

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/cluster"
)

// AgentRequestForwarder sends an HTTP request about an agent to the
// replica holding that agent's link, for the endpoints whose state
// lives next to the link rather than in the database (#425): the
// forwarded-log window today. *cluster.Node in production.
type AgentRequestForwarder interface {
	// OwnerOf returns the channel address of the other replica holding
	// agentID's link; false when this replica holds it or nobody does.
	OwnerOf(agentID string) (addr string, ok bool)
	// ForwardHTTP proxies the request to the replica at addr.
	ForwardHTTP(w http.ResponseWriter, r *http.Request, addr string)
}

// forwardToAgentReplica proxies c to the replica holding agentID when
// that is another replica, and reports whether it did. A request that
// was itself forwarded is always served here.
func forwardToAgentReplica(c *gin.Context, fwd AgentRequestForwarder, agentID string) bool {
	if fwd == nil || agentID == "" || cluster.IsForwarded(c.Request.Context()) {
		return false
	}
	addr, ok := fwd.OwnerOf(agentID)
	if !ok {
		return false
	}
	fwd.ForwardHTTP(c.Writer, c.Request, addr)
	c.Abort()
	return true
}
