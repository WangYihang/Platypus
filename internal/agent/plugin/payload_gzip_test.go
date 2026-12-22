package plugin

import (
	"bytes"
	"testing"

	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

func TestCompressPayload(t *testing.T) {
	large, small := bytes.Repeat([]byte("word "), 2000), []byte("word")
	for _, tc := range []struct {
		name    string
		accept  bool
		payload []byte
		want    bool
	}{
		{"large", true, large, true},
		{"small", true, small, false},
		{"a server that does not ask", false, large, false},
	} {
		resp := &v2pb.PluginCallResponse{Payload: tc.payload}
		compressPayload(&v2pb.PluginCallRequest{AcceptGzip: tc.accept}, resp)
		if resp.GetPayloadGzip() != tc.want || (len(resp.GetPayload()) < len(tc.payload)) != tc.want {
			t.Errorf("%s: compressed %v, %d of %d bytes", tc.name, resp.GetPayloadGzip(), len(resp.GetPayload()), len(tc.payload))
		}
	}
}
