package api

import (
	"compress/gzip"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/codec/json"

	"github.com/WangYihang/Platypus/internal/apierror"
	"github.com/WangYihang/Platypus/internal/httpgzip"
)

// inventoryGzipMin: smaller bodies are not worth compressing.
const inventoryGzipMin = 4 << 10

// writeInventoryJSON writes v as a 200 JSON response, gzip-compressed
// when the client accepts gzip and the body is large (#465). Env
// snapshots run to several MiB and compress about tenfold. It encodes as
// c.JSON does, so the tests check these answers too (spec_answers_test.go).
func writeInventoryJSON(c *gin.Context, v any) {
	body, err := json.API.Marshal(v)
	if err != nil {
		writeCode(c, apierror.CodeInternal, "encode response: %s", err)
		return
	}
	writeInventoryBody(c, "application/json; charset=utf-8", body)
}

// writeInventoryBody writes body as writeInventoryJSON does.
func writeInventoryBody(c *gin.Context, contentType string, body []byte) {
	c.Header("Vary", "Accept-Encoding")
	if len(body) < inventoryGzipMin || !httpgzip.Accepted(c.GetHeader("Accept-Encoding")) {
		c.Data(http.StatusOK, contentType, body)
		return
	}
	c.Header("Content-Encoding", "gzip")
	c.Header("Content-Type", contentType)
	c.Status(http.StatusOK)
	zw := gzip.NewWriter(c.Writer)
	_, _ = zw.Write(body)
	_ = zw.Close()
}
