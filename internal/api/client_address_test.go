package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

// Behind a proxy the header that it wrote counts, and nothing else.
func TestClientAddressBehindProxy(t *testing.T) {
	const proxy, client, claimed = "10.1.1.1", "198.51.100.1", "203.0.113.9"
	engine := CreateRESTfulAPIServer()
	if err := SetTrustedProxies(engine, []string{proxy}); err != nil {
		t.Fatal(err)
	}
	engine.GET("/address", func(c *gin.Context) { c.String(http.StatusOK, c.ClientIP()) })
	for _, c := range []struct{ peer, forwarded, real, want string }{
		{proxy, client, "", client},
		{proxy, "", client, client},
		{proxy, claimed + ", " + client, claimed, client},
		{proxy, client + ":5555", claimed, proxy}, // it cannot be read
		{client, claimed, claimed, client},
	} {
		r := httptest.NewRequest(http.MethodGet, "/address", nil)
		r.RemoteAddr = c.peer + ":4000"
		if c.forwarded != "" {
			r.Header.Set("X-Forwarded-For", c.forwarded)
		}
		if c.real != "" {
			r.Header.Set("X-Real-IP", c.real)
		}
		w := httptest.NewRecorder()
		if engine.ServeHTTP(w, r); w.Body.String() != c.want {
			t.Errorf("%+v: got %s", c, w.Body)
		}
	}
}
