package plugin

import (
	"bytes"
	"compress/gzip"
	"strings"
	"testing"

	"github.com/WangYihang/Platypus/internal/link"
	"github.com/WangYihang/Platypus/internal/pluginbundle"
	v2pb "github.com/WangYihang/Platypus/pkg/proto/v2"
)

// What a compressed build holds is bounded like one that is not.
func TestReadInlineChunksUnpacks(t *testing.T) {
	pack := func(data []byte) []byte {
		var out bytes.Buffer
		w := gzip.NewWriter(&out)
		_, _ = w.Write(data)
		_ = w.Close()
		return out.Bytes()
	}
	good := bytes.Repeat([]byte("wasm"), 1000)
	for _, tc := range []struct {
		name string
		sent []byte
		size uint64
		want string
	}{
		{"whole", pack(good), 4000, ""},
		{"another size than declared", pack(good), 3999, "declared size=3999, got 4000"},
		{"cut short", pack(good)[:20], 4000, "unpack"},
		{"not compressed", good, 4000, "unpack"},
		{"holds too much", pack(make([]byte, pluginbundle.MaxWasmBytes+1)), 0, "size cap"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var wire bytes.Buffer
			for _, c := range []*v2pb.PluginInstallChunk{
				{Kind: v2pb.PluginInstallChunk_KIND_MANIFEST, Data: []byte("m"), Last: true},
				{Kind: v2pb.PluginInstallChunk_KIND_WASM, Data: tc.sent, Last: true},
				{Kind: v2pb.PluginInstallChunk_KIND_SIGNATURE, Data: []byte("s"), Last: true},
			} {
				if err := link.WriteFrame(&wire, c); err != nil {
					t.Fatal(err)
				}
			}
			_, wasm, _, err := readInlineChunks(&wire, tc.size, true)
			if tc.want == "" && (err != nil || !bytes.Equal(wasm, good)) {
				t.Errorf("%d bytes, %v", len(wasm), err)
			}
			if tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Errorf("err = %v, want %q", err, tc.want)
			}
		})
	}
}
