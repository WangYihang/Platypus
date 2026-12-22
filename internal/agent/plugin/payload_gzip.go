package plugin

import (
	"bytes"
	"compress/gzip"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// gzipMinBytes: smaller payloads are not worth compressing.
const gzipMinBytes = 4 << 10

// compressPayload compresses a large payload for a caller that can read
// it. Collected data is JSON with the same words again and again, and an
// agent may be on a slow or paid link.
func compressPayload(req *v2pb.PluginCallRequest, resp *v2pb.PluginCallResponse) {
	if !req.GetAcceptGzip() || len(resp.GetPayload()) < gzipMinBytes {
		return
	}
	var buf bytes.Buffer
	// Neither the level nor writing to a buffer can fail.
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
	_, _ = zw.Write(resp.GetPayload())
	_ = zw.Close()
	resp.Payload, resp.PayloadGzip = buf.Bytes(), true
}
