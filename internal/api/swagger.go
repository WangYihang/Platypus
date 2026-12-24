package api

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"sync"

	"github.com/gin-gonic/gin"
	"github.com/swaggo/swag"

	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"

	"github.com/WangYihang/Platypus/internal/httpgzip"
)

// RegisterSwaggerRoutes mounts the interactive swagger UI at /swagger/*any.
// Call after CreateRESTfulAPIServer. Placed outside any auth group so the
// docs themselves are browsable without a token — the endpoints they describe
// still require Bearer auth, which is what matters for security.
func RegisterSwaggerRoutes(engine *gin.Engine) {
	ui := ginSwagger.WrapHandler(swaggerFiles.Handler)
	engine.GET("/swagger/*any", func(c *gin.Context) {
		if c.Param("any") != "/doc.json" {
			ui(c)
			return
		}
		// Help loads it, and it is a twelfth of its size compressed.
		c.Header("Vary", "Accept-Encoding")
		if !httpgzip.Accepted(c.GetHeader("Accept-Encoding")) {
			ui(c)
			return
		}
		body, err := gzippedDescription()
		if err != nil {
			c.AbortWithStatus(http.StatusInternalServerError)
			return
		}
		c.Header("Content-Encoding", "gzip")
		c.Data(http.StatusOK, "application/json; charset=utf-8", body)
	})
}

var gzippedDescription = sync.OnceValues(func() ([]byte, error) {
	doc, err := swag.ReadDoc()
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	zw := gzip.NewWriter(&out)
	if _, err := io.WriteString(zw, doc); err != nil {
		return nil, err
	}
	err = zw.Close()
	return out.Bytes(), err
})
