package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// Connecting needs no sign-in, so it is limited by address.
func TestTunnelConnect_RateLimit(t *testing.T) {
	r, _ := mountAPI(t)
	connect := func(from string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/tunnels/none/ws", http.NoBody)
		req.Header.Set("Authorization", "Bearer WRONG")
		req.RemoteAddr = from
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}
	for i := range tunnelConnectRateConfig.burst {
		if w := connect("192.0.2.1:1000"); w.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: %d %s", i+1, w.Code, w.Body)
		}
	}
	var w *httptest.ResponseRecorder
	for range 5 { // a token may have come back meanwhile
		w = connect("192.0.2.1:2000")
	}
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") == "" {
		t.Errorf("after the last allowed: %d %v", w.Code, w.Header())
	}
	if w := connect("192.0.2.2:1000"); w.Code != http.StatusUnauthorized {
		t.Errorf("from another address: %d", w.Code)
	}
}
