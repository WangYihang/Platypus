package api

import (
	"io"
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/metrics"
	"github.com/WangYihang/Platypus/internal/ops"
)

// CreateRESTfulAPIServer assembles the bare gin engine with the HTTP
// metrics and CORS middleware.
// Routes are registered separately via RegisterWebSocketRoutes and
// RegisterV1Routes — both wired up by the caller.
//
// The engine trusts no proxy: c.ClientIP() is the TCP peer, whatever
// X-Forwarded-For says, until SetTrustedProxies names the proxies in
// front of the server.
func CreateRESTfulAPIServer() *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	gin.DefaultWriter = io.Discard
	engine := gin.New()
	engine.Use(gin.CustomRecovery(func(c *gin.Context, _ any) {
		apierror.Write(c, apierror.CodeInternal, "")
	}))
	// nil cannot fail: it only clears gin's trust-everyone default.
	_ = engine.SetTrustedProxies(nil)

	// First, so every request (including CORS preflights and the
	// NoRoute fallback) is counted under its route template.
	engine.Use(metrics.GinMiddleware())
	engine.Use(TracingMiddleware())
	engine.Use(SecurityHeaders())

	engine.Use(cors.New(cors.Config{
		AllowOrigins:  []string{"*"},
		AllowMethods:  []string{"GET", "POST", "DELETE", "PUT", "PATCH"},
		AllowHeaders:  []string{"Origin", "Content-Type", "Authorization", "If-None-Match"},
		ExposeHeaders: []string{"Content-Disposition", "Content-Length", "ETag", "Retry-After", "X-Transfer-Id"},
		MaxAge:        12 * time.Hour,
	}))
	engine.Use(refuseBadText())
	engine.Use(limitBodies(defaultBodyTimeout))

	return engine
}

// RegisterProbeRoutes mounts the Kubernetes-style probes on the public
// listener: /livez (and its alias /healthz) always answer 200 while
// the process serves HTTP; /readyz runs probes' checks and answers 503
// when any fails. All three are unauthenticated and reveal nothing
// beyond per-check status.
func RegisterProbeRoutes(engine *gin.Engine, probes *ops.Probes) {
	live := gin.WrapF(ops.LivezHandler)
	engine.GET(ops.PathLivez, live)
	engine.GET(ops.PathHealthz, live)
	engine.GET(ops.PathReadyz, gin.WrapH(probes))
}

// SetTrustedProxies makes c.ClientIP() read the client address from
// X-Forwarded-For / X-Real-IP, but only on requests whose TCP peer is
// one of proxies (IP addresses or CIDR ranges, --trusted-proxy).
// Empty trusts no proxy.
func SetTrustedProxies(engine *gin.Engine, proxies []string) error {
	if len(proxies) == 0 {
		return engine.SetTrustedProxies(nil)
	}
	return engine.SetTrustedProxies(proxies)
}
