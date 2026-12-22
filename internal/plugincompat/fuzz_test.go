package plugincompat

import (
	"testing"

	"github.com/WangYihang/Platypus/internal/plugincompat/wasmtest"
)

func FuzzParseImports(f *testing.F) {
	f.Add(wasmtest.Module())
	f.Add(wasmtest.Module(wasmtest.Funcs("extism:host/user", "host_log", "host_exec")...))
	f.Fuzz(func(t *testing.T, wasm []byte) {
		imports, err := ParseImports(wasm)
		if err != nil && imports != nil {
			t.Fatal("imports of a module that does not parse")
		}
		if len(imports) > len(wasm) {
			t.Fatalf("%d imports in %d bytes", len(imports), len(wasm))
		}
	})
}
