package inventory

import (
	"bytes"
	"compress/gzip"
	"testing"

	"github.com/WangYihang/Platypus/internal/link"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

func packed(t *testing.T, b []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(b); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestPluginPayload(t *testing.T) {
	full := bytes.Repeat([]byte("a"), link.FrameMaxBytes)
	for _, tc := range []struct {
		name string
		resp *v2pb.PluginCallResponse
		want []byte // nil: an error
	}{
		{"not compressed, from an older agent", &v2pb.PluginCallResponse{Payload: []byte("{}")}, []byte("{}")},
		{"as large as it may be", &v2pb.PluginCallResponse{Payload: packed(t, full), PayloadGzip: true}, full},
		{"a small answer that unpacks to too much", &v2pb.PluginCallResponse{Payload: packed(t, append(full, 'a')), PayloadGzip: true}, nil},
		{"not gzip", &v2pb.PluginCallResponse{Payload: []byte("{}"), PayloadGzip: true}, nil},
		{"cut off", &v2pb.PluginCallResponse{Payload: packed(t, full)[:20], PayloadGzip: true}, nil},
	} {
		got, err := pluginPayload(tc.resp)
		if (err != nil) != (tc.want == nil) || !bytes.Equal(got, tc.want) {
			t.Errorf("%s: %d bytes, %v", tc.name, len(got), err)
		}
	}
}
