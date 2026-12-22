package api

import (
	"compress/gzip"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/WangYihang/Platypus/internal/apierror"
)

// inventoryGzipMin: smaller bodies are not worth compressing.
const inventoryGzipMin = 4 << 10

// writeInventoryJSON writes v as a 200 JSON response, gzip-compressed
// when the client accepts gzip and the body is large (#465). Env
// snapshots run to several MiB and compress about tenfold.
func writeInventoryJSON(c *gin.Context, v any) {
	body, err := json.Marshal(v)
	if err != nil {
		writeCode(c, apierror.CodeInternal, "encode response: %s", err)
		return
	}
	writeInventoryBody(c, "application/json; charset=utf-8", body)
}

// writeInventoryBody writes body as writeInventoryJSON does.
func writeInventoryBody(c *gin.Context, contentType string, body []byte) {
	c.Header("Vary", "Accept-Encoding")
	if len(body) < inventoryGzipMin || !acceptsGzip(c.GetHeader("Accept-Encoding")) {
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

// acceptsGzip reports whether an Accept-Encoding header allows gzip.
// A "gzip;q=0" entry refuses it.
func acceptsGzip(header string) bool {
	for _, part := range strings.Split(header, ",") {
		name, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		if !strings.EqualFold(strings.TrimSpace(name), "gzip") {
			continue
		}
		q := strings.ReplaceAll(strings.TrimSpace(params), " ", "")
		return q != "q=0" && q != "q=0.0" && q != "q=0.00" && q != "q=0.000"
	}
	return false
}
