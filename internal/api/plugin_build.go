package api

import (
	"bytes"
	"compress/gzip"
	"io/fs"
	"sync"
)

// systemBuild are the files of a system plugin. Nobody may change them.
type systemBuild struct {
	manifest, wasm, sig []byte
	// packed is wasm compressed with gzip, to about a third, or nil if that
	// is no smaller. It is made once, when the first host asks for it: a new
	// host gets some 10 MB of plugins, 16 s over a line of 5 Mbit/s.
	packed func() []byte
}

func newSystemBuild(manifest, wasm, sig []byte) *systemBuild {
	return &systemBuild{manifest: manifest, wasm: wasm, sig: sig, packed: sync.OnceValue(func() []byte {
		var out bytes.Buffer
		w := gzip.NewWriter(&out)
		_, err := w.Write(wasm)
		if err != nil || w.Close() != nil || out.Len() >= len(wasm) {
			return nil
		}
		return bytes.Clone(out.Bytes())
	})}
}

// files returns p's files, from the bundle when p does not have them.
func (p systemPluginInfo) files(bundle fs.FS) (manifest, wasm, sig []byte, err error) {
	if p.build != nil {
		return p.build.manifest, p.build.wasm, p.build.sig, nil
	}
	return readSystemBundle(bundle, p.ID, p.Version)
}
