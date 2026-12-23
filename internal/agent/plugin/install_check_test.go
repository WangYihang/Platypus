package plugin

import (
	"context"
	"testing"
	"time"

	extism "github.com/extism/go-sdk"
	"github.com/tetratelabs/wazero"

	"github.com/WangYihang/Platypus/internal/pluginbundle"
)

// startsForever is a module whose start function never returns.
const startsForever = "\x00asm\x01\x00\x00\x00" + // header
	"\x01\x04\x01\x60\x00\x00" + // type () -> ()
	"\x03\x02\x01\x00" + // one function of it
	"\x08\x01\x00" + // which is the start function
	"\x0a\x09\x01\x07\x00\x03\x40\x0c\x00\x0b\x0b" // loop br 0 end

// What a module runs when an instance is made has the time of a call.
func TestInstantiate_Ends(t *testing.T) {
	for name, runtime := range map[string]wazero.RuntimeConfig{
		"compiler": wazero.NewRuntimeConfig(), "interpreter": wazero.NewRuntimeConfigInterpreter(),
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			l := &loaded{manifest: &pluginbundle.Manifest{Resources: pluginbundle.ManifestResources{MaxInvocationMS: 200}}, pctx: &pluginCtx{}}
			compiled, err := extism.NewCompiledPlugin(ctx, extism.Manifest{
				Wasm: []extism.Wasm{extism.WasmData{Data: []byte(startsForever)}}, Timeout: l.manifest.Resources.MaxInvocationMS,
			}, extism.PluginConfig{RuntimeConfig: runtime}, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = compiled.Close(ctx) }()
			ended := make(chan error, 1)
			go func() {
				_, err := l.instantiate(ctx, compiled)
				ended <- err
			}()
			select {
			case err := <-ended:
				if err == nil {
					t.Error("an instance was made")
				}
			case <-time.After(20 * time.Second):
				t.Fatal("still running")
			}
		})
	}
}
