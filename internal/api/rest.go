package api

import (
	"io"
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/confirmation"
	"github.com/WangYihang/Platypus/internal/metrics"
	"github.com/WangYihang/Platypus/internal/ops"
)

// CreateRESTfulAPIServer returns the gin engine with metrics and CORS; the
// caller registers the routes.
//
// It trusts no proxy: c.ClientIP() is the TCP peer, whatever X-Forwarded-For
// says, until SetTrustedProxies names the proxies.
func CreateRESTfulAPIServer() *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	gin.DefaultWriter = io.Discard
	engine := gin.New()
	engine.Use(gin.CustomRecovery(func(c *gin.Context, _ any) {
		apierror.Write(c, apierror.CodeInternal, "")
	}))
	// nil cannot fail: it only clears gin's trust-everyone default.
	_ = engine.SetTrustedProxies(nil)

	engine.Use(oneClientHeader)

	// First, so every request (including CORS preflights and the
	// NoRoute fallback) is counted under its route template.
	engine.Use(metrics.GinMiddleware())
	engine.Use(TracingMiddleware())
	engine.Use(SecurityHeaders())

	engine.Use(cors.New(cors.Config{
		AllowOrigins:  []string{"*"},
		AllowMethods:  []string{"GET", "POST", "DELETE", "PUT", "PATCH"},
		AllowHeaders:  []string{"Origin", "Content-Type", "Authorization", "If-None-Match", "If-Match", "Range", "X-Transfer-Id", "X-Platypus-Sign-In-Proof", confirmation.Header},
		ExposeHeaders: []string{"Content-Disposition", "Content-Length", "Content-Range", "ETag", "Retry-After", "X-Transfer-Id"},
		MaxAge:        12 * time.Hour,
	}))
	engine.Use(cleanUserAgent)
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

// oneClientHeader drops X-Real-IP beside X-Forwarded-For. The proxy wrote one
// of them, and gin takes the other when it cannot read that one.
func oneClientHeader(c *gin.Context) {
	if len(c.Request.Header.Values("X-Forwarded-For")) > 0 {
		c.Request.Header.Del("X-Real-Ip")
	}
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
