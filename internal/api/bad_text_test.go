package api

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/gin-gonic/gin"
)

func TestNULInJSON(t *testing.T) {
	ran := false
	engine := gin.New()
	engine.Use(limitBodies(time.Minute))
	engine.POST("/json", func(c *gin.Context) {
		var body struct{ Name string }
		_ = c.ShouldBindJSON(&body)
		ran = true
	})
	for body, refused := range map[string]bool{
		`{"name":"a\u0000b"}`:       true,
		`{"name":"\\\u0000"}`:       true, // a backslash, then a NUL
		`{"a\u0000":1}`:             true,
		`{"name":"a\\u0000b"}`:      false, // the text \u0000
		`{"name":"\u00e9\u0001 0"}`: false,
		`{"name":"u0000"}`:          false,
	} {
		for how, r := range map[string]io.Reader{"whole": strings.NewReader(body), "in bytes": iotest.OneByteReader(strings.NewReader(body))} {
			ran = false
			w := httptest.NewRecorder()
			engine.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/json", r))
			if refused != (w.Code == http.StatusBadRequest && strings.Contains(w.Body.String(), "holds a NUL")) || refused == ran {
				t.Errorf("%s %s: %d %s, handler ran: %v", body, how, w.Code, w.Body, ran)
			}
		}
	}
}

// What is written to a host, and what an agent sealed, may hold any bytes.
func TestBinaryBodiesStay(t *testing.T) {
	file := []byte("\x00\xff\\u0000")
	engine := gin.New()
	engine.Use(limitBodies(time.Minute))
	for route, rule := range bodyRules {
		if !rule.streamed && !rule.sealed {
			continue
		}
		method, path, _ := strings.Cut(route, " ")
		engine.Handle(method, path, func(c *gin.Context) {
			if got, err := io.ReadAll(c.Request.Body); err != nil || !bytes.Equal(got, file) {
				t.Errorf("%s: %q, %v", route, got, err)
			}
		})
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, httptest.NewRequest(method, path, bytes.NewReader(file)))
		if w.Code != http.StatusOK {
			t.Errorf("%s: %d %s", route, w.Code, w.Body)
		}
	}
}
