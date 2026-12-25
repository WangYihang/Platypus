package api

import (
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

// The address of a link counts as the host's only when nothing is between.
func TestHostAddress(t *testing.T) {
	const host, cdn, proxy = "198.51.100.7", "203.0.113.9", "10.0.0.2:443"
	for name, c := range map[string]struct {
		peer    string
		headers map[string]string
		plain   bool
		want    string
	}{
		"direct":                      {peer: host + ":5000", want: host},
		"direct, IPv6":                {peer: "[2001:4860::7]:5000", want: "2001:4860::7"},
		"mapped":                      {peer: "[::ffff:198.51.100.7]:5000", want: host},
		"private":                     {peer: "172.17.0.1:5000"},
		"carrier NAT":                 {peer: "100.64.3.4:5000"},
		"unknown proxy":               {peer: cdn + ":5000", headers: map[string]string{"X-Forwarded-For": host}},
		"unknown CDN":                 {peer: cdn + ":5000", headers: map[string]string{"CF-Connecting-IP": host}},
		"plain, silent proxy":         {peer: cdn + ":5000", plain: true},
		"trusted proxy":               {peer: proxy, headers: map[string]string{"X-Forwarded-For": host}, plain: true, want: host},
		"trusted proxy, says nothing": {peer: proxy},
		"CDN before trusted proxy":    {peer: proxy, headers: map[string]string{"X-Forwarded-For": host + ", " + cdn}},
		"CDN hidden by trusted proxy": {peer: proxy, headers: map[string]string{"X-Forwarded-For": cdn, "CF-Connecting-IP": host}},
	} {
		t.Run(name, func(t *testing.T) {
			engine := gin.New()
			if err := SetTrustedProxies(engine, []string{"10.0.0.0/8"}); err != nil {
				t.Fatal(err)
			}
			got := "not called"
			engine.GET("/", func(gc *gin.Context) { got = hostAddress(gc.Request, gc.ClientIP(), c.plain) })
			req := httptest.NewRequest("GET", "/", nil)
			req.RemoteAddr = c.peer
			for k, v := range c.headers {
				req.Header.Set(k, v)
			}
			engine.ServeHTTP(httptest.NewRecorder(), req)
			if got != c.want {
				t.Errorf("got %q; want %q", got, c.want)
			}
		})
	}
}
