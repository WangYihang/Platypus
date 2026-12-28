package api

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

// A client that reads nothing does not hold up what answers it, and a
// connection that was in time can be used again.
func TestNDJSON_SlowClient(t *testing.T) {
	was := ndjsonPatience
	ndjsonPatience = 50 * time.Millisecond
	ended := make(chan struct{}, 1)
	router := gin.New()
	router.GET("/much", func(c *gin.Context) {
		lines := ndjson{c: c}
		for part := strings.Repeat("x", 1<<20); c.Request.Context().Err() == nil; {
			lines.send(part)
		}
		select {
		case ended <- struct{}{}:
		default: // the client asks again if it got nothing at all
		}
	})
	router.GET("/one", func(c *gin.Context) { (&ndjson{c: c}).send("x") })
	router.GET("/later", func(c *gin.Context) {
		<-time.After(2 * ndjsonPatience)
		c.String(http.StatusOK, "x")
	})
	srv := httptest.NewServer(router)
	t.Cleanup(func() { srv.Close(); ndjsonPatience = was })
	get := func(path string) *http.Response {
		t.Helper()
		res, err := srv.Client().Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	for _, path := range []string{"/one", "/later"} {
		res := get(path)
		if _, err := io.Copy(io.Discard, res.Body); err != nil {
			t.Errorf("%s: %v", path, err)
		}
		res.Body.Close()
	}
	// On a busy machine the server can give up before the client has the headers.
	if res, err := srv.Client().Get(srv.URL + "/much"); err == nil {
		defer res.Body.Close()
	}
	select {
	case <-ended:
	case <-time.After(20 * time.Second):
		t.Error("the answer still waits for the client")
	}
}
