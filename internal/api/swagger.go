package api

import (
	"bytes"
	"compress/gzip"
	"net/http"
	"sync"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/docs"
	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/httpgzip"
	"github.com/WangYihang/Platypus/internal/operations"
)

// helpAPIReference is the page of the web UI that shows the description.
const helpAPIReference = "/help/api-reference"

// RegisterSwaggerRoutes mounts the API description, for programs, outside any
// auth group: it is public, as the repository is. The address of the Swagger
// UI that was here leads to the API reference under Help.
func RegisterSwaggerRoutes(engine *gin.Engine) {
	engine.GET("/swagger/*any", func(c *gin.Context) {
		switch c.Param("any") {
		case "/doc.json":
			writeDescription(c)
		case "/", "/index.html":
			c.Redirect(http.StatusFound, helpAPIReference)
		default:
			writeError(c, operations.Errorf(apierror.CodeNotFound, "no such file"))
		}
	})
}

// writeDescription compresses it: a twelfth of its size, for each opening of Help.
func writeDescription(c *gin.Context) {
	const contentType = "application/json; charset=utf-8"
	c.Header("Vary", "Accept-Encoding")
	if !httpgzip.Accepted(c.GetHeader("Accept-Encoding")) {
		c.Data(http.StatusOK, contentType, docs.SwaggerJSON)
		return
	}
	body, err := gzippedDescription()
	if err != nil {
		writeError(c, err)
		return
	}
	c.Header("Content-Encoding", "gzip")
	c.Data(http.StatusOK, contentType, body)
}

var gzippedDescription = sync.OnceValues(func() ([]byte, error) {
	var out bytes.Buffer
	zw := gzip.NewWriter(&out)
	if _, err := zw.Write(docs.SwaggerJSON); err != nil {
		return nil, err
	}
	err := zw.Close()
	return out.Bytes(), err
})
