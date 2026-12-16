package metrics

import (
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus"
)

// RouteUnmatched labels requests no registered route matched (the SPA
// fallback, scanners, typos). Never the raw path.
const RouteUnmatched = "unmatched"

// knownMethods bounds the method label; anything else is "other".
var knownMethods = map[string]string{
	http.MethodGet: http.MethodGet, http.MethodHead: http.MethodHead,
	http.MethodPost: http.MethodPost, http.MethodPut: http.MethodPut,
	http.MethodPatch: http.MethodPatch, http.MethodDelete: http.MethodDelete,
	http.MethodOptions: http.MethodOptions,
}

// statusText caches the code label for every valid HTTP status.
var statusText = func() []string {
	out := make([]string, 600)
	for i := range out {
		out[i] = strconv.Itoa(i)
	}
	return out
}()

type routeKey struct {
	route, method string
	code          int
}

// Label-bound children, cached per (route, method[, code]) so a
// request does a sync.Map lookup instead of hashing label values.
// Bounded by the number of registered routes.
var (
	requestCounters sync.Map // routeKey -> prometheus.Counter
	durationObs     sync.Map // routeKey{code: 0} -> prometheus.Observer
)

// GinMiddleware records platypus_http_* for every request, labelled
// by the gin route template (c.FullPath()), never the raw path.
func GinMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		httpInFlight.Inc()
		defer httpInFlight.Dec()
		c.Next()
		ObserveHTTP(c.FullPath(), c.Request.Method, c.Writer.Status(), time.Since(start))
	}
}

// ObserveHTTP records one served request. route is the route
// template ("" when nothing matched).
func ObserveHTTP(route, method string, code int, elapsed time.Duration) {
	if route == "" {
		route = RouteUnmatched
	}
	m, ok := knownMethods[method]
	if !ok {
		m = labelOther
	}
	if code < 100 || code >= len(statusText) {
		code = 0
	}
	requestCounter(routeKey{route, m, code}).Inc()
	if code != http.StatusSwitchingProtocols {
		durationObserver(routeKey{route: route, method: m}).Observe(elapsed.Seconds())
	}
}

func requestCounter(k routeKey) prometheus.Counter {
	if c, ok := requestCounters.Load(k); ok {
		return c.(prometheus.Counter)
	}
	c, _ := requestCounters.LoadOrStore(k, httpRequests.WithLabelValues(k.route, k.method, statusText[k.code]))
	return c.(prometheus.Counter)
}

func durationObserver(k routeKey) prometheus.Observer {
	if o, ok := durationObs.Load(k); ok {
		return o.(prometheus.Observer)
	}
	o, _ := durationObs.LoadOrStore(k, httpDuration.WithLabelValues(k.route, k.method))
	return o.(prometheus.Observer)
}
