package inventory

import (
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"

	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// pluginPayload is what a plugin answered, unpacked. It may be as large
// as without compression: an agent must not fill the server's memory.
func pluginPayload(pc *v2pb.PluginCallResponse) ([]byte, error) {
	if !pc.GetPayloadGzip() {
		return pc.GetPayload(), nil
	}
	zr, err := gzip.NewReader(bytes.NewReader(pc.GetPayload()))
	if err != nil {
		return nil, fmt.Errorf("unpack plugin response: %w", err)
	}
	out, err := io.ReadAll(io.LimitReader(zr, link.FrameMaxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("unpack plugin response: %w", err)
	}
	if len(out) > link.FrameMaxBytes {
		return nil, errors.New("unpack plugin response: too large")
	}
	return out, nil
}
