package api

import (
	"io"
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/metrics"
	"github.com/WangYihang/Platypus/internal/ops"
)

// CreateRESTfulAPIServer assembles the bare gin engine with the HTTP
// metrics and CORS middleware.
// Routes are registered separately via RegisterWebSocketRoutes and
// RegisterV1Routes — both wired up by the caller.
func CreateRESTfulAPIServer() *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	gin.DefaultWriter = io.Discard
	engine := gin.Default()

	// First, so every request (including CORS preflights and the
	// NoRoute fallback) is counted under its route template.
	engine.Use(metrics.GinMiddleware())
	engine.Use(TracingMiddleware())

	engine.Use(cors.New(cors.Config{
		AllowOrigins:  []string{"*"},
		AllowMethods:  []string{"GET", "POST", "DELETE", "PUT", "PATCH"},
		AllowHeaders:  []string{"Origin", "Content-Type", "Authorization", "If-None-Match"},
		ExposeHeaders: []string{"Content-Length", "ETag"},
		MaxAge:        12 * time.Hour,
	}))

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
