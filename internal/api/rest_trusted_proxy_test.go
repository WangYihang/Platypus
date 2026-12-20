package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func clientIPOf(t *testing.T, eng *gin.Engine, remote, xff string) string {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/ip", nil)
	req.RemoteAddr = remote
	if xff != "" {
		req.Header.Set("X-Forwarded-For", xff)
		req.Header.Set("X-Real-IP", xff)
	}
	w := httptest.NewRecorder()
	eng.ServeHTTP(w, req)
	return w.Body.String()
}

// The production engine trusts no proxy unless told to: a client can
// not choose the address the login throttle, audit rows and enrollment
// records see by sending X-Forwarded-For.
func TestRESTEngine_IgnoresForwardedForByDefault(t *testing.T) {
	eng := CreateRESTfulAPIServer()
	eng.GET("/ip", func(c *gin.Context) { c.String(http.StatusOK, c.ClientIP()) })
	if got := clientIPOf(t, eng, "203.0.113.9:1234", "1.2.3.4"); got != "203.0.113.9" {
		t.Fatalf("ClientIP = %q, want the TCP peer 203.0.113.9", got)
	}
}

// With --trusted-proxy, X-Forwarded-For counts only from the proxies
// it names.
func TestRESTEngine_TrustedProxies(t *testing.T) {
	eng := CreateRESTfulAPIServer()
	if err := SetTrustedProxies(eng, []string{"10.0.0.0/8"}); err != nil {
		t.Fatal(err)
	}
	eng.GET("/ip", func(c *gin.Context) { c.String(http.StatusOK, c.ClientIP()) })
	if got := clientIPOf(t, eng, "10.1.2.3:1234", "198.51.100.4"); got != "198.51.100.4" {
		t.Errorf("from a trusted proxy: ClientIP = %q, want the forwarded 198.51.100.4", got)
	}
	if got := clientIPOf(t, eng, "203.0.113.9:1234", "198.51.100.4"); got != "203.0.113.9" {
		t.Errorf("from an untrusted peer: ClientIP = %q, want the peer 203.0.113.9", got)
	}
	if err := SetTrustedProxies(eng, nil); err != nil {
		t.Fatal(err)
	}
	if got := clientIPOf(t, eng, "10.1.2.3:1234", "198.51.100.4"); got != "10.1.2.3" {
		t.Errorf("after clearing: ClientIP = %q, want the peer 10.1.2.3", got)
	}
}
